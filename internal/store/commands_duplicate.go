package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

// resolveDuplicate settles a candidate that repeats a cohort already in the
// database (cohort.duplicate_of, v0.7). Replace copies the candidate's content
// and links onto the existing cohort; merge only adds the candidate's links and
// sources to it. Either way the existing cohort keeps its id, status and
// connections, and the candidate row is removed. The result carries the id of
// the existing cohort.
func (s *Store) resolveDuplicate(ctx context.Context, tx pgx.Tx, env bus.Envelope, candID int64, replace bool) (bus.CommandResult, error) {
	var target int64
	var status string
	err := tx.QueryRow(ctx, `SELECT COALESCE(duplicate_of, 0), status::text FROM cohort WHERE id = $1 FOR UPDATE`, candID).Scan(&target, &status)
	if err == pgx.ErrNoRows {
		return bus.CommandResult{}, notFound("cohort %d does not exist", candID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if target == 0 {
		return bus.CommandResult{}, conflict("cohort %d does not repeat another cohort; accept or reject it instead", candID)
	}
	if status == bus.StatusRejected {
		return bus.CommandResult{}, conflict("cohort %d was already rejected", candID)
	}
	if found, err := findID(ctx, tx, `SELECT id FROM cohort WHERE id = $1 FOR UPDATE`, target); err != nil {
		return bus.CommandResult{}, err
	} else if found == 0 {
		return bus.CommandResult{}, notFound("cohort %d does not exist", target)
	}

	if replace {
		_, err = tx.Exec(ctx, `
			UPDATE cohort t SET title = c.title, summary = c.summary, category_id = c.category_id,
			       year_from = c.year_from, year_to = c.year_to, month_from = c.month_from, day_from = c.day_from,
			       month_to = c.month_to, day_to = c.day_to, calendar = c.calendar, calendar_inferred = c.calendar_inferred,
			       precision_from = c.precision_from, precision_to = c.precision_to, display_date = c.display_date,
			       confidence = GREATEST(t.confidence, c.confidence)
			FROM cohort c WHERE t.id = $1 AND c.id = $2`, target, candID)
	} else {
		_, err = tx.Exec(ctx, `UPDATE cohort SET confidence = GREATEST(confidence, (SELECT confidence FROM cohort WHERE id = $2))
			WHERE id = $1`, target, candID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if err := copyLinks(ctx, tx, candID, target, replace); err != nil {
		return bus.CommandResult{}, err
	}
	// the candidate goes; its own proposed connections (if any) go with it
	if _, err := tx.Exec(ctx, `DELETE FROM connection WHERE from_cohort_id = $1 OR to_cohort_id = $1`, candID); err != nil {
		return bus.CommandResult{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cohort WHERE id = $1`, candID); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.emit(ctx, tx, env, bus.TopicCohortPublished, idStr(candID), bus.TypeCohortPublished,
		bus.CohortPublished{CohortID: candID, Status: "deleted", Change: "deleted"}); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.afterCohortChange(ctx, tx, env, target, "updated", ""); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: target, Count: 1}, nil
}

// copyLinks copies the entity, place and source links of cohort from onto cohort
// to. With replace the links of to are dropped first (the cohort_decade rows
// that point at its places go with them; the caller rebuilds the buckets).
func copyLinks(ctx context.Context, tx pgx.Tx, from, to int64, replace bool) error {
	if replace {
		for _, q := range []string{
			`DELETE FROM cohort_entity WHERE cohort_id = $1`,
			`DELETE FROM cohort_decade WHERE cohort_id = $1`,
			`DELETE FROM cohort_location WHERE cohort_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, to); err != nil {
				return err
			}
		}
	}
	for _, q := range []string{
		`INSERT INTO cohort_entity (cohort_id, entity_id, role, ordinal)
		 SELECT $2, entity_id, role, ordinal FROM cohort_entity WHERE cohort_id = $1 ON CONFLICT DO NOTHING`,
		`INSERT INTO cohort_location (cohort_id, location_id, role, ordinal, geom_override)
		 SELECT $2, l.location_id, l.role, l.ordinal, l.geom_override FROM cohort_location l WHERE l.cohort_id = $1
		   AND NOT EXISTS (SELECT 1 FROM cohort_location x WHERE x.cohort_id = $2 AND x.location_id = l.location_id AND x.role = l.role)`,
		`INSERT INTO cohort_source (cohort_id, source_id, quote, extraction_run_id)
		 SELECT $2, source_id, quote, extraction_run_id FROM cohort_source WHERE cohort_id = $1 ON CONFLICT DO NOTHING`,
	} {
		if _, err := tx.Exec(ctx, q, from, to); err != nil {
			return err
		}
	}
	return nil
}

// resolveDuplicateConnection settles a connection candidate that repeats a
// published connection already in the database (connection.duplicate_of, v0.7).
func (s *Store) resolveDuplicateConnection(ctx context.Context, tx pgx.Tx, env bus.Envelope, candID int64, replace bool) (bus.CommandResult, error) {
	var target int64
	var status string
	err := tx.QueryRow(ctx, `SELECT COALESCE(duplicate_of, 0), status::text FROM connection WHERE id = $1 FOR UPDATE`, candID).Scan(&target, &status)
	if err == pgx.ErrNoRows {
		return bus.CommandResult{}, notFound("connection %d does not exist", candID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if target == 0 {
		return bus.CommandResult{}, conflict("connection %d does not repeat another connection; accept or reject it instead", candID)
	}
	if status == bus.StatusRejected {
		return bus.CommandResult{}, conflict("connection %d was already rejected", candID)
	}
	var fromID, toID int64
	err = tx.QueryRow(ctx, `SELECT from_cohort_id, to_cohort_id FROM connection WHERE id = $1 FOR UPDATE`, target).Scan(&fromID, &toID)
	if err == pgx.ErrNoRows {
		return bus.CommandResult{}, notFound("connection %d does not exist", target)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if replace {
		err = tx.QueryRow(ctx, `
			UPDATE connection t SET from_cohort_id = c.from_cohort_id, to_cohort_id = c.to_cohort_id,
			       direction = c.direction, category_id = c.category_id,
			       description = c.description, effect = c.effect, effect_reverse = c.effect_reverse,
			       confidence = GREATEST(t.confidence, c.confidence)
			FROM connection c WHERE t.id = $1 AND c.id = $2
			RETURNING t.from_cohort_id, t.to_cohort_id`, target, candID).Scan(&fromID, &toID)
	} else {
		_, err = tx.Exec(ctx, `UPDATE connection SET confidence = GREATEST(confidence, (SELECT confidence FROM connection WHERE id = $2))
			WHERE id = $1`, target, candID)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO connection_source (connection_id, source_id, quote, extraction_run_id)
		SELECT $2, source_id, quote, extraction_run_id FROM connection_source WHERE connection_id = $1 ON CONFLICT DO NOTHING`, candID, target); err != nil {
		return bus.CommandResult{}, err
	}
	var cFrom, cTo int64
	if err := tx.QueryRow(ctx, `DELETE FROM connection WHERE id = $1 RETURNING from_cohort_id, to_cohort_id`, candID).Scan(&cFrom, &cTo); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(candID), bus.TypeConnectionChange,
		bus.ConnectionChanged{ConnectionID: candID, FromCohortID: cFrom, ToCohortID: cTo, Status: "deleted", Change: "deleted"}); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(target), bus.TypeConnectionChange,
		bus.ConnectionChanged{ConnectionID: target, FromCohortID: fromID, ToCohortID: toID, Status: bus.StatusPublished, Change: "updated"}); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: target, Count: 1}, nil
}
