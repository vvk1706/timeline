package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

// Usage counts what still points at a row (v0.5). The delete commands refuse
// to remove a row that is in use, and the usage query lets the Edit tab show
// the same numbers before the person asks.
type usage struct {
	cohorts     int // cohorts that use an entity or a location
	connections int // connections that touch a cohort (or the cohorts of an entity or a location)
	children    int // child places, merged-away rows and entity homes that depend on a location or an entity
}

func (u usage) view() bus.UsageView {
	return bus.UsageView{Cohorts: u.cohorts, Connections: u.connections, Children: u.children}
}

// usageOf runs the counts for one row. target is a constant of this package.
func usageOf(ctx context.Context, q dbq, target string, id int64) (usage, error) {
	var u usage
	var sqls [3]string // cohorts, connections, children
	switch target {
	case "entity":
		sqls[0] = `SELECT count(DISTINCT cohort_id) FROM cohort_entity WHERE entity_id = $1`
		sqls[1] = `SELECT count(*) FROM connection k WHERE EXISTS (
			SELECT 1 FROM cohort_entity ce WHERE ce.entity_id = $1 AND ce.cohort_id IN (k.from_cohort_id, k.to_cohort_id))`
		sqls[2] = `SELECT count(*) FROM entity WHERE merged_into_id = $1`
	case "location":
		sqls[0] = `SELECT count(DISTINCT cohort_id) FROM cohort_location WHERE location_id = $1`
		sqls[1] = `SELECT count(*) FROM connection k WHERE EXISTS (
			SELECT 1 FROM cohort_location cl WHERE cl.location_id = $1 AND cl.cohort_id IN (k.from_cohort_id, k.to_cohort_id))`
		sqls[2] = `SELECT (SELECT count(*) FROM location WHERE parent_id = $1 OR merged_into_id = $1)
		                + (SELECT count(*) FROM entity WHERE home_location_id = $1)`
	case "cohort":
		sqls[1] = `SELECT count(*) FROM connection WHERE from_cohort_id = $1 OR to_cohort_id = $1`
	case "connection":
	default:
		return u, invalid("usage target %q must be entity, location, cohort or connection", target)
	}
	for i, dst := range []*int{&u.cohorts, &u.connections, &u.children} {
		if sqls[i] == "" {
			continue
		}
		if err := q.QueryRow(ctx, sqls[i], id).Scan(dst); err != nil {
			return u, err
		}
	}
	return u, nil
}

// requireRow fails with not_found unless the row exists. table is a constant.
func requireRow(ctx context.Context, tx pgx.Tx, table string, id int64) error {
	found, err := findID(ctx, tx, `SELECT id FROM `+table+` WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return err
	}
	if found == 0 {
		return notFound("%s %d does not exist", table, id)
	}
	return nil
}

// deleteArgs decodes and checks the payload that all four delete commands share.
func deleteArgs(env bus.Envelope) (bus.RowDelete, error) {
	var d bus.RowDelete
	if err := decode(env, &d); err != nil {
		return d, err
	}
	d.EditedBy = strings.TrimSpace(d.EditedBy)
	if d.ID == 0 {
		return d, invalid("a delete needs the id of the row")
	}
	if d.EditedBy == "" {
		return d, invalid("a delete needs edited_by: it is made by a person")
	}
	return d, nil
}

// entityDelete removes an entity that no cohort uses (v0.5, D7).
func (s *Store) entityDelete(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	d, err := deleteArgs(env)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if err := requireRow(ctx, tx, "entity", d.ID); err != nil {
		return bus.CommandResult{}, err
	}
	u, err := usageOf(ctx, tx, "entity", d.ID)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if u.cohorts > 0 || u.children > 0 {
		return bus.CommandResult{}, conflict("entity %d is used by %d cohorts and %d other rows; change or delete those first", d.ID, u.cohorts, u.children)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM entity WHERE id = $1`, d.ID); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: d.ID}, s.emit(ctx, tx, env, bus.TopicDictionaryChange, idStr(d.ID), bus.TypeDictionaryChange,
		bus.DictionaryChanged{Dictionary: "entity", ID: d.ID, Change: "deleted", EditedBy: d.EditedBy})
}

// locationDelete removes a location that no cohort, child place or entity home uses.
func (s *Store) locationDelete(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	d, err := deleteArgs(env)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if err := requireRow(ctx, tx, "location", d.ID); err != nil {
		return bus.CommandResult{}, err
	}
	u, err := usageOf(ctx, tx, "location", d.ID)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if u.cohorts > 0 || u.children > 0 {
		return bus.CommandResult{}, conflict("location %d is used by %d cohorts and %d other rows; change or delete those first", d.ID, u.cohorts, u.children)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM location WHERE id = $1`, d.ID); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: d.ID}, s.emit(ctx, tx, env, bus.TopicDictionaryChange, idStr(d.ID), bus.TypeDictionaryChange,
		bus.DictionaryChanged{Dictionary: "location", ID: d.ID, Change: "deleted", EditedBy: d.EditedBy})
}

// cohortDelete removes a cohort. A cohort that has connections is refused,
// unless the person asked to take them along (with_connections); each removed
// connection is announced like a connection delete.
func (s *Store) cohortDelete(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	d, err := deleteArgs(env)
	if err != nil {
		return bus.CommandResult{}, err
	}
	var generated bool
	var status string
	err = tx.QueryRow(ctx, `SELECT generated, status::text FROM cohort WHERE id = $1 FOR UPDATE`, d.ID).Scan(&generated, &status)
	if err == pgx.ErrNoRows {
		return bus.CommandResult{}, notFound("cohort %d does not exist", d.ID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	var entIDs, locIDs []int64
	if generated && status != bus.StatusPublished {
		if entIDs, err = linkedIDs(ctx, tx, `SELECT DISTINCT entity_id FROM cohort_entity WHERE cohort_id = $1`, d.ID); err != nil {
			return bus.CommandResult{}, err
		}
		if locIDs, err = linkedIDs(ctx, tx, `SELECT DISTINCT location_id FROM cohort_location WHERE cohort_id = $1`, d.ID); err != nil {
			return bus.CommandResult{}, err
		}
	}
	u, err := usageOf(ctx, tx, "cohort", d.ID)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if u.connections > 0 && !d.WithConnections {
		return bus.CommandResult{}, conflict("cohort %d has %d connections; delete them first or confirm deleting them with the cohort", d.ID, u.connections)
	}
	removed := 0
	if u.connections > 0 {
		rows, err := tx.Query(ctx, `DELETE FROM connection WHERE from_cohort_id = $1 OR to_cohort_id = $1
			RETURNING id, from_cohort_id, to_cohort_id, status::text`, d.ID)
		if err != nil {
			return bus.CommandResult{}, err
		}
		var gone []bus.ConnectionChanged
		for rows.Next() {
			c := bus.ConnectionChanged{Change: "deleted", EditedBy: d.EditedBy}
			if err := rows.Scan(&c.ConnectionID, &c.FromCohortID, &c.ToCohortID, &c.Status); err != nil {
				rows.Close()
				return bus.CommandResult{}, err
			}
			gone = append(gone, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return bus.CommandResult{}, err
		}
		for _, c := range gone {
			if err := s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(c.ConnectionID), bus.TypeConnectionChange, c); err != nil {
				return bus.CommandResult{}, err
			}
		}
		removed = len(gone)
	}
	// cohort_entity, cohort_location, cohort_decade and cohort_source go with it (ON DELETE CASCADE)
	if _, err := tx.Exec(ctx, `DELETE FROM cohort WHERE id = $1`, d.ID); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.cleanupCandidateDict(ctx, tx, env, d.EditedBy, "entity", entIDs); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.cleanupCandidateDict(ctx, tx, env, d.EditedBy, "location", locIDs); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: d.ID, Count: removed}, s.emit(ctx, tx, env, bus.TopicCohortPublished, idStr(d.ID), bus.TypeCohortPublished,
		bus.CohortPublished{CohortID: d.ID, Status: "deleted", Change: "deleted", EditedBy: d.EditedBy})
}

func linkedIDs(ctx context.Context, tx pgx.Tx, query string, cohortID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, query, cohortID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// cleanupCandidateDict deletes newly auto-created dictionary rows (status = 'auto',
// never manually edited) that were only used by the deleted candidate cohort.
func (s *Store) cleanupCandidateDict(ctx context.Context, tx pgx.Tx, env bus.Envelope, editedBy, table string, ids []int64) error {
	for _, id := range ids {
		var status, by string
		err := tx.QueryRow(ctx, `SELECT status::text, COALESCE(edited_by, '') FROM `+table+` WHERE id = $1 FOR UPDATE`, id).Scan(&status, &by)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if status != "auto" || by != "" {
			continue
		}
		u, err := usageOf(ctx, tx, table, id)
		if err != nil {
			return err
		}
		if u.cohorts > 0 || u.children > 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE id = $1`, id); err != nil {
			return err
		}
		if err := s.emit(ctx, tx, env, bus.TopicDictionaryChange, idStr(id), bus.TypeDictionaryChange,
			bus.DictionaryChanged{Dictionary: table, ID: id, Change: "deleted", EditedBy: editedBy}); err != nil {
			return err
		}
	}
	return nil
}

// connectionDelete removes one connection.
func (s *Store) connectionDelete(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	d, err := deleteArgs(env)
	if err != nil {
		return bus.CommandResult{}, err
	}
	c := bus.ConnectionChanged{ConnectionID: d.ID, Change: "deleted", EditedBy: d.EditedBy}
	err = tx.QueryRow(ctx, `DELETE FROM connection WHERE id = $1 RETURNING from_cohort_id, to_cohort_id, status::text`, d.ID).
		Scan(&c.FromCohortID, &c.ToCohortID, &c.Status)
	if err == pgx.ErrNoRows {
		return bus.CommandResult{}, notFound("connection %d does not exist", d.ID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: d.ID}, s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(d.ID), bus.TypeConnectionChange, c)
}
