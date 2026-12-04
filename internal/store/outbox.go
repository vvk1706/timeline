package store

import (
	"context"
	"encoding/json"
	"time"

	"chronomap/internal/bus"
)

// outboxBatch is how many rows the relay publishes per poll.
const outboxBatch = 100

// defaultType names the event type of an outbox row whose payload is not yet an
// envelope (rows written by hand, such as the mock data).
var defaultType = map[string]string{
	bus.TopicCohortPublished:  bus.TypeCohortPublished,
	bus.TopicDictionaryChange: bus.TypeDictionaryChange,
}

// RelayOnce publishes the unsent outbox rows in id order and marks them sent.
// It returns how many rows it sent. A crash after publishing and before the
// mark duplicates an event but never loses one (spec: outbox relay).
func (s *Store) RelayOnce(ctx context.Context) (int, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// SKIP LOCKED lets a second store instance take other rows instead of waiting.
	rows, err := tx.Query(ctx, `SELECT id, topic, COALESCE(key, ''), message_id::text, payload::text
		FROM outbox WHERE sent_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, outboxBatch)
	if err != nil {
		return 0, err
	}
	type row struct {
		id                         int64
		topic, key, msgID, payload string
	}
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.topic, &r.key, &r.msgID, &r.payload); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	sent := 0
	for _, r := range batch {
		env, perr := bus.ParseEnvelope([]byte(r.payload))
		if perr != nil {
			env = bus.Envelope{
				MessageID: r.msgID, Type: defaultType[r.topic], SchemaVersion: 1,
				CreatedAt: time.Now().UTC(), Producer: s.Name, Payload: json.RawMessage(r.payload),
			}
			if env.Type == "" {
				env.Type = r.topic
			}
		}
		if err := s.Pub.Publish(ctx, r.topic, r.key, env); err != nil {
			break // keep order: later rows wait for this one
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox SET sent_at = now() WHERE id = $1`, r.id); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, tx.Commit(ctx)
}

// RunRelay polls the outbox every interval until ctx ends.
func (s *Store) RunRelay(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		for {
			n, err := s.RelayOnce(ctx)
			if err != nil && ctx.Err() == nil {
				s.Log.Error("outbox relay", "err", err)
			}
			if err != nil || n < outboxBatch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Prune deletes processed_message rows older than retention and sent outbox
// rows older than the same time (spec: PROCESSED_RETENTION).
func (s *Store) Prune(ctx context.Context, retention time.Duration) error {
	if _, err := s.DB.Exec(ctx, `DELETE FROM processed_message WHERE processed_at < now() - $1::interval`, retention.String()); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `DELETE FROM outbox WHERE sent_at IS NOT NULL AND sent_at < now() - $1::interval`, retention.String())
	return err
}

// RunPrune prunes once an hour until ctx ends.
func (s *Store) RunPrune(ctx context.Context, retention time.Duration) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := s.Prune(ctx, retention); err != nil && ctx.Err() == nil {
			s.Log.Error("prune", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
