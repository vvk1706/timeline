package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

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
	case bus.KindCohortsAll:
		total, rows, err = s.queryCohorts(ctx, "true", q.Offset, limit)
	case bus.KindEntities:
		total, rows, err = s.queryEntities(ctx, q.Offset, limit)
	case bus.KindLocations:
		total, rows, err = s.queryLocations(ctx, q.Offset, limit)
	case bus.KindConnCats:
		total, rows, err = s.queryConnCats(ctx, q.Offset, limit)
	case bus.KindUsage:
		var p bus.UsageParams
		if err := json.Unmarshal(q.Params, &p); err != nil || p.ID == 0 {
			return bus.QueryReply{}, invalid("usage query needs params {\"target\": ..., \"id\": n}")
		}
		u, err := usageOf(ctx, s.DB, p.Target, p.ID)
		if err != nil {
			return bus.QueryReply{}, err
		}
		b, _ := json.Marshal(u.view())
		return pageOf(q, 1, []json.RawMessage{b}, limit), nil
	case bus.KindConversation:
		var p bus.ConversationParams
		if err := json.Unmarshal(q.Params, &p); err != nil || p.ID == "" {
			return bus.QueryReply{}, invalid("conversation query needs params {\"id\": \"...\"}")
		}
		total, rows, err = s.queryConversation(ctx, p, q.Offset, limit)
	case bus.KindDialogs:
		total, rows, err = s.queryDialogs(ctx, q.Offset, limit)
	case bus.KindSettings:
		total, rows, err = s.querySettings(ctx)
	case bus.KindSnapshots:
		total, rows, err = s.querySnapshots(ctx, q.Offset, limit)
	case bus.KindConversations:
		total, rows, err = s.queryConversations(ctx, q.Offset, limit)
	case bus.KindMessages:
		total, rows, err = s.queryMessages(ctx, q.Offset, limit)
	case bus.KindAgentLogs:
		total, rows, err = s.queryAgentLogs(ctx, q.Offset, limit)
	case bus.KindAgentUsage:
		total, rows, err = s.queryAgentUsage(ctx)
	case bus.KindCandidates:
		total, rows, err = s.queryCohorts(ctx, "c.generated", q.Offset, limit)
	case bus.KindCohort:
		var p bus.IDParams
		if err := json.Unmarshal(q.Params, &p); err != nil || p.ID == 0 {
			return bus.QueryReply{}, invalid("cohort query needs params {\"id\": n}")
		}
		total, rows, err = s.queryCohorts(ctx, fmt.Sprintf("c.id = %d", p.ID), q.Offset, limit)
	case bus.KindConnectionsAll:
		total, rows, err = s.connectionRows(ctx, "true", nil, q.Offset, limit)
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
	rows, err := s.DB.Query(ctx, `SELECT slug, name, colour, glyph, COALESCE(description, ''), sort_order FROM category WHERE is_active
		ORDER BY sort_order, id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var c bus.CategoryView
		if err := rows.Scan(&c.Slug, &c.Name, &c.Colour, &c.Glyph, &c.Description, &c.SortOrder); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(c)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// querySettings returns every row of the setting table.
func (s *Store) querySettings(ctx context.Context) (int, []json.RawMessage, error) {
	rows, err := s.DB.Query(ctx, `SELECT key, value::text, updated_at, COALESCE(updated_by, '') FROM setting ORDER BY key`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.SettingView
		var val string
		if err := rows.Scan(&v.Key, &val, &v.UpdatedAt, &v.UpdatedBy); err != nil {
			return 0, nil, err
		}
		v.Value = json.RawMessage(val)
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return len(out), out, rows.Err()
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
	       c.status::text, c.confidence, c.generated, c.year_to, COALESCE(c.duplicate_of, 0), COALESCE(c.edited_by, ''), c.edited_at
	FROM cohort c
	JOIN category cat ON cat.id = c.category_id
	LEFT JOIN LATERAL (
	  SELECT l.name, l.geom FROM cohort_location cl JOIN location l ON l.id = cl.location_id
	  WHERE cl.cohort_id = c.id AND l.geom IS NOT NULL ORDER BY cl.ordinal, cl.id LIMIT 1
	) pl ON true`

// queryCohorts runs cohortSelect with a where clause made of constants and
// integers. A where of the form "c.id = n" is a single-cohort query.
func (s *Store) queryCohorts(ctx context.Context, where string, offset, limit int) (int, []json.RawMessage, error) {
	single := strings.HasPrefix(where, "c.id = ") || where == "c.generated"
	var views []bus.CohortView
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
			&v.Year, &v.Significance, &v.Source, &v.Status, &v.Confidence, &v.Generated,
			&v.YearTo, &v.DuplicateOf, &v.EditedBy, &v.EditedAt); err != nil {
			return 0, nil, err
		}
		views = append(views, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	for _, v := range views {
		if single { // the Edit form needs every link with its role, not only the first
			if err := s.cohortLinks(ctx, &v); err != nil {
				return 0, nil, err
			}
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, nil
}

// cohortLinks fills the entity and location links of one cohort view.
func (s *Store) cohortLinks(ctx context.Context, v *bus.CohortView) error {
	er, err := s.DB.Query(ctx, `SELECT entity_id, role FROM cohort_entity WHERE cohort_id = $1 ORDER BY ordinal, entity_id`, v.ID)
	if err != nil {
		return err
	}
	for er.Next() {
		var r bus.EntityRef
		if err := er.Scan(&r.ID, &r.Role); err != nil {
			er.Close()
			return err
		}
		v.Entities = append(v.Entities, r)
	}
	er.Close()
	if err := er.Err(); err != nil {
		return err
	}
	lr, err := s.DB.Query(ctx, `SELECT location_id, role FROM cohort_location WHERE cohort_id = $1 ORDER BY ordinal, id`, v.ID)
	if err != nil {
		return err
	}
	defer lr.Close()
	for lr.Next() {
		var r bus.LocationRef
		if err := lr.Scan(&r.ID, &r.Role); err != nil {
			return err
		}
		v.Locations = append(v.Locations, r)
	}
	return lr.Err()
}

func (s *Store) queryConnections(ctx context.Context, p bus.ConnectionsParams, offset, limit int) (int, []json.RawMessage, error) {
	return s.connectionRows(ctx, `(k.from_cohort_id = $1 OR k.to_cohort_id = $1) AND ($2 = false OR k.status = 'published')`,
		[]any{p.CohortID, p.PublishedOnly}, offset, limit)
}

// connectionRows lists the connections that match where (args are $1..), one page.
func (s *Store) connectionRows(ctx context.Context, where string, args []any, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM connection k WHERE `+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	n := len(args)
	rows, err := s.DB.Query(ctx, `
		SELECT k.id, k.from_cohort_id, k.to_cohort_id, fc.title, tc.title, k.direction::text, cc.slug, k.description, k.effect,
		       COALESCE(k.effect_reverse, ''), k.status::text, k.confidence, k.generated, COALESCE(k.duplicate_of, 0), COALESCE(k.edited_by, ''), k.edited_at
		FROM connection k JOIN connection_category cc ON cc.id = k.category_id
		JOIN cohort fc ON fc.id = k.from_cohort_id JOIN cohort tc ON tc.id = k.to_cohort_id
		WHERE `+where+fmt.Sprintf(` ORDER BY k.id OFFSET $%d LIMIT $%d`, n+1, n+2), append(args, offset, limit)...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.ConnectionView
		if err := rows.Scan(&v.ID, &v.FromCohortID, &v.ToCohortID, &v.FromTitle, &v.ToTitle, &v.Direction, &v.Category, &v.Description,
			&v.Effect, &v.EffectReverse, &v.Status, &v.Confidence, &v.Generated, &v.DuplicateOf, &v.EditedBy, &v.EditedAt); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryEntities lists the entity rows that were not merged away, with the
// number of cohorts that use each (the Edit tab).
func (s *Store) queryEntities(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM entity WHERE merged_into_id IS NULL`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT e.id, e.kind::text, e.name, COALESCE(e.description, ''), e.start_year, e.end_year, e.significance,
		       (SELECT count(DISTINCT cohort_id) FROM cohort_entity WHERE entity_id = e.id),
		       e.status::text, COALESCE(e.edited_by, ''), e.edited_at
		FROM entity e WHERE e.merged_into_id IS NULL ORDER BY lower(e.name), e.id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.EntityView
		if err := rows.Scan(&v.ID, &v.Kind, &v.Name, &v.Description, &v.StartYear, &v.EndYear, &v.Significance,
			&v.Cohorts, &v.Status, &v.EditedBy, &v.EditedAt); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryLocations lists the location rows that were not merged away, with the
// point and the number of cohorts that use each (the Edit tab).
func (s *Store) queryLocations(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM location WHERE merged_into_id IS NULL`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT l.id, l.kind::text, l.name, COALESCE(ST_X(ST_PointOnSurface(l.geom)), 0), COALESCE(ST_Y(ST_PointOnSurface(l.geom)), 0),
		       l.geom IS NOT NULL, l.precision, l.significance,
		       (SELECT count(DISTINCT cohort_id) FROM cohort_location WHERE location_id = l.id),
		       l.status::text, COALESCE(l.edited_by, ''), l.edited_at
		FROM location l WHERE l.merged_into_id IS NULL ORDER BY lower(l.name), l.id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.LocationView
		if err := rows.Scan(&v.ID, &v.Kind, &v.Name, &v.Lon, &v.Lat, &v.HasGeo, &v.Precision, &v.Significance,
			&v.Cohorts, &v.Status, &v.EditedBy, &v.EditedAt); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryConnCats lists the active connection categories.
func (s *Store) queryConnCats(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM connection_category WHERE is_active`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT slug, name, COALESCE(description, ''), colour, is_directed FROM connection_category WHERE is_active
		ORDER BY sort_order, id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.ConnectionCategoryView
		if err := rows.Scan(&v.Slug, &v.Name, &v.Description, &v.Colour, &v.IsDirected); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}
