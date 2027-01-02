package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

// connCategoryNew adds a connection category (v0.7). The slug must be new.
func (s *Store) connCategoryNew(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.ConnCategoryNew
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	c.Name = strings.TrimSpace(c.Name)
	if !slugRe.MatchString(c.Slug) {
		return bus.CommandResult{}, invalid("slug %q must be lower-case letters, digits, - or _", c.Slug)
	}
	if c.Name == "" {
		return bus.CommandResult{}, invalid("name must not be empty")
	}
	if c.Colour == "" {
		c.Colour = "#888888"
	}
	if !colourRe.MatchString(c.Colour) {
		return bus.CommandResult{}, invalid("colour %q must be #rrggbb", c.Colour)
	}
	id, err := findID(ctx, tx, `SELECT id FROM connection_category WHERE slug = $1`, c.Slug)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if id != 0 {
		return bus.CommandResult{}, conflict("connection category %q already exists", c.Slug)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO connection_category (slug, name, description, is_directed, colour, sort_order)
		VALUES ($1, $2, $3, $4, $5, COALESCE((SELECT max(sort_order) FROM connection_category), 0) + 1)
		RETURNING id`, c.Slug, c.Name, nilIfEmpty(c.Description), c.IsDirected, c.Colour).Scan(&id)
	return bus.CommandResult{ID: id, Created: true}, err
}

// connectionUpsert creates or updates a connection (data model, 5.2 rules 1-3).
func (s *Store) connectionUpsert(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.ConnectionUpsert
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	c.EditedBy = strings.TrimSpace(c.EditedBy)
	manual := c.EditedBy != ""
	if c.Direction == "" {
		c.Direction = bus.DirectionForward
	}
	if c.Direction != bus.DirectionForward && c.Direction != bus.DirectionBoth {
		return bus.CommandResult{}, invalid("direction %q must be forward or both", c.Direction)
	}
	if c.FromCohortID == c.ToCohortID {
		return bus.CommandResult{}, invalid("a connection never connects a cohort to itself")
	}
	if strings.TrimSpace(c.Description) == "" || strings.TrimSpace(c.Effect) == "" {
		return bus.CommandResult{}, invalid("a connection needs a description and an effect")
	}
	if c.EffectReverse != nil && c.Direction != bus.DirectionBoth {
		return bus.CommandResult{}, invalid("effect_reverse is for two-way connections only")
	}
	if c.Confidence < 0 || c.Confidence > 1 {
		return bus.CommandResult{}, invalid("confidence must be 0..1")
	}
	if c.Status != "" && !has(statuses, c.Status) {
		return bus.CommandResult{}, invalid("status %q is not valid", c.Status)
	}
	if c.Direction == bus.DirectionBoth && c.FromCohortID > c.ToCohortID {
		c.FromCohortID, c.ToCohortID = c.ToCohortID, c.FromCohortID // stored once, lower id first
	}

	catID, err := findID(ctx, tx, `
		SELECT COALESCE(merged_into_id, id) FROM connection_category WHERE slug = $1`, c.Category)
	if err != nil {
		return bus.CommandResult{}, err
	}
	if catID == 0 {
		return bus.CommandResult{}, invalid("connection category %q does not exist", c.Category)
	}

	// Rule 1: both ends exist. Status follows the ends: published only when both are.
	var fromSt, toSt string
	for _, e := range []struct {
		id  int64
		dst *string
	}{{c.FromCohortID, &fromSt}, {c.ToCohortID, &toSt}} {
		if err := tx.QueryRow(ctx, `SELECT status::text FROM cohort WHERE id = $1`, e.id).Scan(e.dst); err != nil {
			if err == pgx.ErrNoRows {
				return bus.CommandResult{}, notFound("cohort %d does not exist", e.id)
			}
			return bus.CommandResult{}, err
		}
	}
	if fromSt == bus.StatusRejected || toSt == bus.StatusRejected {
		return bus.CommandResult{}, conflict("a connection cannot point at a rejected cohort")
	}
	status := c.Status
	if status == "" && manual && c.ID != 0 {
		// a person who edits the text does not send the review state: keep it
		if err := tx.QueryRow(ctx, `SELECT status::text FROM connection WHERE id = $1`, c.ID).Scan(&status); err != nil && err != pgx.ErrNoRows {
			return bus.CommandResult{}, err
		}
	}
	if status == "" && manual {
		status = bus.StatusPublished // a person's link is shown at once (v0.5); downgraded below when an end is not published
	}
	if status == "" {
		status = bus.StatusNeedsReview
	}
	if status == bus.StatusPublished && (fromSt != bus.StatusPublished || toSt != bus.StatusPublished) {
		status = bus.StatusNeedsReview
	}

	id := c.ID
	var dupOf int64
	if id == 0 { // rule 3: same pair and category exists once
		id, err = findID(ctx, tx, `SELECT id FROM connection
			WHERE from_cohort_id = $1 AND to_cohort_id = $2 AND category_id = $3 AND duplicate_of IS NULL`, c.FromCohortID, c.ToCohortID, catID)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if id != 0 && manual {
			return bus.CommandResult{}, conflict("connection %d already links these cohorts in this category; edit it instead of creating a second one", id)
		}
		if !manual {
			// Check if any published connection already links these two cohorts (either direction, any category).
			pubID, err := findID(ctx, tx, `SELECT id FROM connection
				WHERE ((from_cohort_id = $1 AND to_cohort_id = $2) OR (from_cohort_id = $2 AND to_cohort_id = $1))
				  AND status = 'published' AND duplicate_of IS NULL
				ORDER BY id LIMIT 1 FOR UPDATE`, c.FromCohortID, c.ToCohortID)
			if err != nil {
				return bus.CommandResult{}, err
			}
			if pubID != 0 {
				waiting, err := findID(ctx, tx, `SELECT id FROM connection WHERE duplicate_of = $1 AND status <> 'rejected'
					ORDER BY id LIMIT 1 FOR UPDATE`, pubID)
				if err != nil {
					return bus.CommandResult{}, err
				}
				if waiting != 0 {
					id = waiting
				} else {
					dupOf, id = pubID, 0
				}
				status = bus.StatusNeedsReview
			}
		}
	} else {
		found, err := findID(ctx, tx, `SELECT id FROM connection WHERE id = $1`, id)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if found == 0 {
			return bus.CommandResult{}, notFound("connection %d does not exist", id)
		}
	}

	created := id == 0
	if created {
		var repeats *int64
		if dupOf != 0 {
			repeats = &dupOf
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO connection (from_cohort_id, to_cohort_id, direction, category_id, description, effect, effect_reverse,
			                        status, confidence, generated, duplicate_of)
			VALUES ($1, $2, $3::connection_direction, $4, $5, $6, $7, $8::text::cohort_status, $9, $10, $11)
			RETURNING id`, c.FromCohortID, c.ToCohortID, c.Direction, catID, c.Description, c.Effect, c.EffectReverse,
			status, c.Confidence, c.Generated, repeats).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE connection SET from_cohort_id = $2, to_cohort_id = $3, direction = $4::connection_direction,
			       category_id = $5, description = $6, effect = $7, effect_reverse = $8,
			       status = $9::text::cohort_status, confidence = GREATEST(confidence, $10),
			       generated = CASE WHEN $12::boolean THEN generated ELSE $11 END
			WHERE id = $1`, id, c.FromCohortID, c.ToCohortID, c.Direction, catID, c.Description, c.Effect, c.EffectReverse,
			status, c.Confidence, c.Generated, manual)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	for _, src := range c.Sources {
		if strings.TrimSpace(src.URL) == "" {
			return bus.CommandResult{}, invalid("a source needs a url")
		}
		sid, err := findID(ctx, tx, `SELECT id FROM source WHERE url = $1 ORDER BY id LIMIT 1`, src.URL)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if sid == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO source (url, title, publisher, license, retrieved_at)
				VALUES ($1, $2, $3, $4, now()) RETURNING id`, src.URL, nilIfEmpty(src.Title), nilIfEmpty(src.Publisher),
				nilIfEmpty(src.License)).Scan(&sid); err != nil {
				return bus.CommandResult{}, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO connection_source (connection_id, source_id, quote) VALUES ($1, $2, $3)
			ON CONFLICT (connection_id, source_id) DO UPDATE SET quote = COALESCE(EXCLUDED.quote, connection_source.quote)`,
			id, sid, nilIfEmpty(src.Quote)); err != nil {
			return bus.CommandResult{}, err
		}
	}
	if err := stamp(ctx, tx, "connection", id, c.EditedBy); err != nil {
		return bus.CommandResult{}, err
	}
	change := "updated"
	if created {
		change = "created"
	}
	err = s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(id), bus.TypeConnectionChange,
		bus.ConnectionChanged{ConnectionID: id, FromCohortID: c.FromCohortID, ToCohortID: c.ToCohortID, Status: status, Change: change, EditedBy: c.EditedBy})
	return bus.CommandResult{ID: id, Created: created, DuplicateOf: dupOf}, err
}

// reviewDecide approves or rejects a cohort or a connection, or a batch of
// agent proposals (store, command handlers).
func (s *Store) reviewDecide(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var r bus.ReviewDecide
	if err := decode(env, &r); err != nil {
		return bus.CommandResult{}, err
	}
	if r.Decision == bus.DecisionReplace || r.Decision == bus.DecisionMerge {
		switch r.Target {
		case bus.TargetCohort:
			return s.resolveDuplicate(ctx, tx, env, r.ID, r.Decision == bus.DecisionReplace)
		case bus.TargetConnection:
			return s.resolveDuplicateConnection(ctx, tx, env, r.ID, r.Decision == bus.DecisionReplace)
		default:
			return bus.CommandResult{}, invalid("%s applies to a cohort or connection only", r.Decision)
		}
	}
	if r.Decision != bus.DecisionApprove && r.Decision != bus.DecisionReject {
		return bus.CommandResult{}, invalid("decision %q must be approve, reject, replace or merge", r.Decision)
	}
	approve := r.Decision == bus.DecisionApprove

	switch r.Target {
	case bus.TargetCohort:
		changed, err := s.decideCohort(ctx, tx, env, r.ID, approve)
		if err != nil {
			return bus.CommandResult{}, err
		}
		return bus.CommandResult{ID: r.ID, Count: changed}, nil

	case bus.TargetCohortsAbove:
		if r.MinConfidence == nil || *r.MinConfidence < 0 || *r.MinConfidence > 1 {
			return bus.CommandResult{}, invalid("min_confidence must be 0..1")
		}
		rows, err := tx.Query(ctx, `SELECT id FROM cohort WHERE status = 'needs_review' AND generated AND duplicate_of IS NULL AND confidence >= $1
			ORDER BY id FOR UPDATE`, *r.MinConfidence)
		if err != nil {
			return bus.CommandResult{}, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return bus.CommandResult{}, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return bus.CommandResult{}, err
		}
		for _, id := range ids {
			if _, err := s.decideCohort(ctx, tx, env, id, approve); err != nil {
				return bus.CommandResult{}, err
			}
		}
		return bus.CommandResult{IDs: ids, Count: len(ids)}, nil

	case bus.TargetConnection:
		var from, to, repeats int64
		var status string
		err := tx.QueryRow(ctx, `SELECT from_cohort_id, to_cohort_id, status::text, COALESCE(duplicate_of, 0) FROM connection WHERE id = $1 FOR UPDATE`, r.ID).
			Scan(&from, &to, &status, &repeats)
		if err == pgx.ErrNoRows {
			return bus.CommandResult{}, notFound("connection %d does not exist", r.ID)
		}
		if err != nil {
			return bus.CommandResult{}, err
		}
		next := bus.StatusRejected
		if approve {
			if repeats != 0 {
				return bus.CommandResult{}, conflict("connection %d repeats connection %d; replace or merge it, or reject or delete it", r.ID, repeats)
			}
			var open int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM cohort WHERE id IN ($1, $2) AND status <> 'published'`, from, to).Scan(&open); err != nil {
				return bus.CommandResult{}, err
			}
			if open > 0 {
				return bus.CommandResult{}, conflict("a connection is published only when both cohorts are published")
			}
			next = bus.StatusPublished
		}
		if _, err := tx.Exec(ctx, `UPDATE connection SET status = $2::text::cohort_status WHERE id = $1`, r.ID, next); err != nil {
			return bus.CommandResult{}, err
		}
		return bus.CommandResult{ID: r.ID, Count: 1}, s.emit(ctx, tx, env, bus.TopicCohortPublished, "c"+idStr(r.ID), bus.TypeConnectionChange,
			bus.ConnectionChanged{ConnectionID: r.ID, FromCohortID: from, ToCohortID: to, Status: next, Change: "reviewed"})
	}
	return bus.CommandResult{}, invalid("review target %q must be cohort, connection or cohorts_above", r.Target)
}

// decideCohort sets the status of one cohort and returns 1 when it changed. A
// rejected cohort takes its connections with it: a published connection never
// points at a rejected cohort (data model, 5.2 rule 6).
func (s *Store) decideCohort(ctx context.Context, tx pgx.Tx, env bus.Envelope, id int64, approve bool) (int, error) {
	var status string
	var repeats int64
	err := tx.QueryRow(ctx, `SELECT status::text, COALESCE(duplicate_of, 0) FROM cohort WHERE id = $1 FOR UPDATE`, id).Scan(&status, &repeats)
	if err == pgx.ErrNoRows {
		return 0, notFound("cohort %d does not exist", id)
	}
	if err != nil {
		return 0, err
	}
	next := bus.StatusRejected
	if approve {
		if repeats != 0 {
			return 0, conflict("cohort %d repeats cohort %d; replace or merge it, or reject or delete it", id, repeats)
		}
		next = bus.StatusPublished
	}
	if status == next {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE cohort SET status = $2::text::cohort_status WHERE id = $1`, id, next); err != nil {
		return 0, err
	}
	if !approve {
		if _, err := tx.Exec(ctx, `UPDATE connection SET status = 'rejected'
			WHERE (from_cohort_id = $1 OR to_cohort_id = $1) AND status <> 'rejected'`, id); err != nil {
			return 0, err
		}
	}
	return 1, s.emit(ctx, tx, env, bus.TopicCohortPublished, idStr(id), bus.TypeCohortPublished,
		bus.CohortPublished{CohortID: id, Status: next, Change: "reviewed"})
}
