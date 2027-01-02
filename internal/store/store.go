// Package store is the only code that talks to the database (spec G12). It
// consumes commands and query requests from Kafka, applies them to PostgreSQL
// and publishes replies directly and change events through the outbox.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"chronomap/internal/bus"
)

// consumerName is the second half of the processed_message key.
const consumerName = "store.commands"

// dbq is what both a pool and a transaction offer.
type dbq interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store applies commands and answers queries.
type Store struct {
	DB   *pgxpool.Pool
	Pub  bus.Publisher
	Log  *slog.Logger
	Name string // producer name in envelopes, e.g. "store"
}

// cmdError is a command that is wrong on its merits. It is answered to the
// sender and never retried.
type cmdError struct {
	code string
	msg  string
}

func (e *cmdError) Error() string { return e.msg }

func invalid(format string, a ...any) error {
	return &cmdError{bus.ResultCodeInvalid, fmt.Sprintf(format, a...)}
}
func notFound(format string, a ...any) error {
	return &cmdError{bus.ResultCodeNotFound, fmt.Sprintf(format, a...)}
}
func conflict(format string, a ...any) error {
	return &cmdError{bus.ResultCodeConflict, fmt.Sprintf(format, a...)}
}

// classify turns a deterministic database rejection (constraint or data
// exception) into a cmdError, so it is answered instead of retried. Anything
// else (connection lost, timeout) stays an ordinary error and is retried.
func classify(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch {
		case pe.Code == "23505":
			return conflict("%s", pe.Message+detail(pe))
		case len(pe.Code) >= 2 && (pe.Code[:2] == "23" || pe.Code[:2] == "22"):
			return invalid("%s", pe.Message+detail(pe))
		}
	}
	return err
}

func detail(pe *pgconn.PgError) string {
	if pe.Detail == "" {
		return ""
	}
	return " (" + pe.Detail + ")"
}

// HandleCommand is the bus.Handler of store.commands. In one transaction it
// checks processed_message, applies the change, writes the outbox rows and
// records the message id; a redelivered command has no second effect.
func (s *Store) HandleCommand(ctx context.Context, topic string, env bus.Envelope) error {
	res, err := s.runCommand(ctx, env)
	if err != nil {
		return err
	}
	if env.ReplyTo == "" {
		return nil
	}
	rep, err := env.Reply(s.Name, bus.TypeCommandResult, res)
	if err != nil {
		return err
	}
	return s.Pub.Publish(ctx, env.ReplyTo, rep.CorrelationID, rep)
}

func (s *Store) runCommand(ctx context.Context, env bus.Envelope) (bus.CommandResult, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return bus.CommandResult{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // after Commit it is a no-op

	tag, err := tx.Exec(ctx,
		`INSERT INTO processed_message (message_id, consumer) VALUES ($1::uuid, $2) ON CONFLICT DO NOTHING`,
		env.MessageID, consumerName)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if tag.RowsAffected() == 0 {
		return bus.CommandResult{OK: true, Duplicate: true}, nil
	}

	res, err := s.apply(ctx, tx, env)
	err = classify(err)
	var ce *cmdError
	if errors.As(err, &ce) {
		s.Log.Info("command rejected", "type", env.Type, "message_id", env.MessageID, "code", ce.code, "err", ce.msg)
		return bus.CommandResult{OK: false, Code: ce.code, Error: ce.msg}, nil
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return bus.CommandResult{}, err
	}
	res.OK = true
	return res, nil
}

// apply dispatches one command inside tx.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	switch env.Type {
	case bus.TypeCategoryEdit:
		return s.categoryEdit(ctx, tx, env)
	case bus.TypeEntityUpsert:
		return s.entityUpsert(ctx, tx, env)
	case bus.TypeLocationUpsert:
		return s.locationUpsert(ctx, tx, env)
	case bus.TypeCohortUpsert:
		return s.cohortUpsert(ctx, tx, env)
	case bus.TypeConnectionUpsert:
		return s.connectionUpsert(ctx, tx, env)
	case bus.TypeConnCategoryNew:
		return s.connCategoryNew(ctx, tx, env)
	case bus.TypeEntityDelete:
		return s.entityDelete(ctx, tx, env)
	case bus.TypeLocationDelete:
		return s.locationDelete(ctx, tx, env)
	case bus.TypeCohortDelete:
		return s.cohortDelete(ctx, tx, env)
	case bus.TypeConnectionDelete:
		return s.connectionDelete(ctx, tx, env)
	case bus.TypeConversationDone:
		return s.conversationComplete(ctx, tx, env)
	case bus.TypeSettingSet:
		return s.settingSet(ctx, tx, env)
	case bus.TypeSnapshotSave:
		return s.snapshotSave(ctx, tx, env)
	case bus.TypeReviewDecide:
		return s.reviewDecide(ctx, tx, env)
	case bus.TypeRawDocumentSave:
		return s.rawDocumentSave(ctx, tx, env)
	}
	return bus.CommandResult{}, invalid("unknown command type %q", env.Type)
}

// emit writes an event to the outbox in the caller's transaction. The relay
// publishes it later (spec: outbox relay).
func (s *Store) emit(ctx context.Context, q dbq, cause bus.Envelope, topic, key, typ string, payload any) error {
	e, err := bus.NewEnvelope(s.Name, typ, payload)
	if err != nil {
		return err
	}
	e.CausationID = cause.MessageID
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx,
		`INSERT INTO outbox (topic, key, message_id, payload) VALUES ($1, $2, $3::uuid, $4::text::jsonb)`,
		topic, key, e.MessageID, string(b))
	return err
}

// findID runs a query that returns one id and gives 0 when there is no row.
func findID(ctx context.Context, q dbq, sql string, args ...any) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, sql, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func idStr(id int64) string { return strconv.FormatInt(id, 10) }

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func decode(env bus.Envelope, v any) error {
	if err := env.Decode(v); err != nil {
		return invalid("%v", err)
	}
	return nil
}
