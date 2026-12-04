package store

import (
	"context"
	"encoding/json"
	"fmt"

	"chronomap/internal/bus"
)

// pageBudget keeps a reply under the 1 MB Kafka limit (event-driven design, 5).
const pageBudget = 900 << 10

// defaultLimit is the page size cap (event-driven design, 5).
const defaultLimit = 5000

// HandleQuery is the bus.Handler of query.requests: it runs the compiled query
// and publishes a paged reply on the topic named in reply_to. A query that
// cannot be answered is answered with ok=false, not retried; only a database
// failure returns an error.
func (s *Store) HandleQuery(ctx context.Context, topic string, env bus.Envelope) error {
	if env.ReplyTo == "" {
		return nil // nobody is waiting
	}
	var q bus.QueryRun
	rep := bus.QueryReply{Kind: q.Kind}
	if err := env.Decode(&q); err != nil {
		rep = bus.QueryReply{OK: false, Code: bus.ResultCodeInvalid, Error: err.Error()}
	} else {
		var err error
		rep, err = s.runQuery(ctx, q)
		if err != nil {
			if ce, ok := err.(*cmdError); ok {
				rep = bus.QueryReply{Kind: q.Kind, OK: false, Code: ce.code, Error: ce.msg}
			} else {
				return err
			}
		}
	}
	out, err := env.Reply(s.Name, bus.TypeQueryReply, rep)
	if err != nil {
		return err
	}
	return s.Pub.Publish(ctx, env.ReplyTo, out.CorrelationID, out)
}

// runQuery compiles a query kind to SQL with bound parameters (G12: the web
// container never sends SQL).
func (s *Store) runQuery(ctx context.Context, q bus.QueryRun) (bus.QueryReply, error) {
	limit := q.Limit
	if limit <= 0 || limit > defaultLimit {
		limit = defaultLimit
	}
	if q.Offset < 0 {
		return bus.QueryReply{}, invalid("offset must not be negative")
	}

	var total int
	var rows []json.RawMessage
	var err error
	switch q.Kind {
	case bus.KindPing:
		return pageOf(q, 1, []json.RawMessage{json.RawMessage(`"pong"`)}, limit), nil
	case bus.KindCategories:
		total, rows, err = s.queryCategories(ctx, q.Offset, limit)
	case bus.KindCohorts:
		total, rows, err = s.queryCohorts(ctx, "c.status = 'published'", q.Offset, limit)
	case bus.KindCandidates:
		total, rows, err = s.queryCohorts(ctx, "c.generated", q.Offset, limit)
	case bus.KindCohort:
		var p bus.IDParams
		if err := json.Unmarshal(q.Params, &p); err != nil || p.ID == 0 {
			return bus.QueryReply{}, invalid("cohort query needs params {\"id\": n}")
		}
		total, rows, err = s.queryCohorts(ctx, fmt.Sprintf("c.id = %d", p.ID), q.Offset, limit)
	case bus.KindConnections:
		var p bus.ConnectionsParams
		if err := json.Unmarshal(q.Params, &p); err != nil || p.CohortID == 0 {
			return bus.QueryReply{}, invalid("connections query needs params {\"cohort_id\": n}")
		}
		total, rows, err = s.queryConnections(ctx, p, q.Offset, limit)
	default:
		return bus.QueryReply{}, invalid("unknown query kind %q", q.Kind)
	}
	if err != nil {
		return bus.QueryReply{}, err
	}
	return pageOf(q, total, rows, limit), nil
}

// pageOf builds the reply for rows starting at q.Offset, cutting the page when
// it would exceed the message budget. Rows are the page itself, not the whole
// result.
func pageOf(q bus.QueryRun, total int, rows []json.RawMessage, limit int) bus.QueryReply {
	size, n := 0, 0
	for _, r := range rows {
		if n > 0 && size+len(r)+1 > pageBudget {
			break
		}
		size += len(r) + 1
		n++
	}
	items, _ := json.Marshal(rows[:n])
	rep := bus.QueryReply{Kind: q.Kind, OK: true, Offset: q.Offset, Total: total, Items: items}
	if next := q.Offset + n; next < total && n > 0 {
		rep.Next = next
	}
	return rep
}

func (s *Store) queryCategories(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM category WHERE is_active`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT slug, name, colour, glyph FROM category WHERE is_active
		ORDER BY sort_order, id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var c bus.CategoryView
		if err := rows.Scan(&c.Slug, &c.Name, &c.Colour, &c.Glyph); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(c)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// cohortSelect shows a cohort the way the map needs it: its first entity, its
// first place with a point, the first year and the first source. The where
// clause is built from constants and integers only, never from user text.
const cohortSelect = `
	SELECT c.id, c.title, c.summary, cat.slug,
	       COALESCE((SELECT e.name FROM cohort_entity ce JOIN entity e ON e.id = ce.entity_id
	                 WHERE ce.cohort_id = c.id ORDER BY ce.ordinal, ce.entity_id LIMIT 1), ''),
	       COALESCE(pl.name, ''), COALESCE(ST_X(ST_PointOnSurface(pl.geom)), 0), COALESCE(ST_Y(ST_PointOnSurface(pl.geom)), 0),
	       c.year_from, c.significance,
	       COALESCE((SELECT COALESCE(s.title, s.url) FROM cohort_source cs JOIN source s ON s.id = cs.source_id
	                 WHERE cs.cohort_id = c.id ORDER BY s.id LIMIT 1), ''),
	       c.status::text, c.confidence, c.generated
	FROM cohort c
	JOIN category cat ON cat.id = c.category_id
	LEFT JOIN LATERAL (
	  SELECT l.name, l.geom FROM cohort_location cl JOIN location l ON l.id = cl.location_id
	  WHERE cl.cohort_id = c.id AND l.geom IS NOT NULL ORDER BY cl.ordinal, cl.id LIMIT 1
	) pl ON true`

func (s *Store) queryCohorts(ctx context.Context, where string, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM cohort c WHERE `+where).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, cohortSelect+` WHERE `+where+` ORDER BY c.id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.CohortView
		if err := rows.Scan(&v.ID, &v.Title, &v.Summary, &v.Category, &v.Entity, &v.Place, &v.Lon, &v.Lat,
			&v.Year, &v.Significance, &v.Source, &v.Status, &v.Confidence, &v.Generated); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

func (s *Store) queryConnections(ctx context.Context, p bus.ConnectionsParams, offset, limit int) (int, []json.RawMessage, error) {
	const where = `(k.from_cohort_id = $1 OR k.to_cohort_id = $1) AND ($2 = false OR k.status = 'published')`
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM connection k WHERE `+where, p.CohortID, p.PublishedOnly).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT k.id, k.from_cohort_id, k.to_cohort_id, k.direction::text, cc.slug, k.description, k.effect,
		       COALESCE(k.effect_reverse, ''), k.status::text, k.confidence, k.generated
		FROM connection k JOIN connection_category cc ON cc.id = k.category_id
		WHERE `+where+` ORDER BY k.id OFFSET $3 LIMIT $4`, p.CohortID, p.PublishedOnly, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.ConnectionView
		if err := rows.Scan(&v.ID, &v.FromCohortID, &v.ToCohortID, &v.Direction, &v.Category, &v.Description,
			&v.Effect, &v.EffectReverse, &v.Status, &v.Confidence, &v.Generated); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}
