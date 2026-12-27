package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

// TimeBucket mirrors the SQL function time_bucket(y) (data model, 6.1): 10 years
// from 3000 BCE on, then 100, 1000 and 10000 years going back.
func TimeBucket(y int) int {
	w := bucketWidth(y)
	q := y / w
	if y%w != 0 && y < 0 {
		q-- // floor, not truncation
	}
	return q * w
}

func bucketWidth(y int) int {
	switch {
	case y >= -3000:
		return 10
	case y >= -10000:
		return 100
	case y >= -100000:
		return 1000
	default:
		return 10000
	}
}

// Buckets lists every time bucket between the years from and to, so a cohort
// that spans 100,000 years costs about 100 rows, not 100,000 (data model, 6.2).
func Buckets(from, to int) []int {
	var out []int
	for b := TimeBucket(from); b <= to; b += bucketWidth(b) {
		out = append(out, b)
	}
	return out
}

var (
	calendars  = []string{"gregorian", "julian"}
	precisions = []string{"day", "month", "year", "decade", "century", "millennium", "approximate"}
	statuses   = []string{bus.StatusDraft, bus.StatusPublished, bus.StatusRejected, bus.StatusNeedsReview}
)

func checkMonthDay(label string, m, d *int) error {
	if m != nil && (*m < 1 || *m > 12) {
		return invalid("month_%s %d is not 1..12", label, *m)
	}
	if d != nil && (*d < 1 || *d > 31) {
		return invalid("day_%s %d is not 1..31", label, *d)
	}
	return nil
}

// publishPolicy is the status of a new cohort when the sender did not set one
// (agents, publishing policy): below 0.5 rejected; otherwise needs_review,
// published only when the sender allows automatic publishing, the confidence
// is at least 0.8 and there are two sources.
func publishPolicy(c bus.CohortUpsert) string {
	switch {
	case c.Confidence < 0.5:
		return bus.StatusRejected
	case c.AutoPublish && c.Confidence >= 0.8 && len(c.Sources) >= 2:
		return bus.StatusPublished
	default:
		return bus.StatusNeedsReview
	}
}

// categoryID resolves a slug, following the redirect of a merged category.
// An unknown slug falls back to "other" and is reported so it can be kept in
// the tags (data model, 7).
func categoryID(ctx context.Context, tx pgx.Tx, slug string) (id int64, unknown bool, err error) {
	err = tx.QueryRow(ctx, `
		WITH RECURSIVE r AS (
		  SELECT id, merged_into_id, 0 AS depth FROM category WHERE slug = $1
		  UNION ALL
		  SELECT c.id, c.merged_into_id, r.depth + 1 FROM category c JOIN r ON c.id = r.merged_into_id WHERE r.depth < 10
		)
		SELECT id FROM r WHERE merged_into_id IS NULL ORDER BY depth DESC LIMIT 1`, slug).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if err != pgx.ErrNoRows {
		return 0, false, err
	}
	id, err = findID(ctx, tx, `SELECT id FROM category WHERE slug = 'other'`)
	if err == nil && id == 0 {
		err = fmt.Errorf(`category "other" is missing: run the migrations`)
	}
	return id, true, err
}

// cohortUpsert creates, merges or updates a cohort (data model, 3).
func (s *Store) cohortUpsert(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.CohortUpsert
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	c.Title = strings.TrimSpace(c.Title)
	c.EditedBy = strings.TrimSpace(c.EditedBy)
	manual := c.EditedBy != ""
	if c.Title == "" || strings.TrimSpace(c.Summary) == "" {
		return bus.CommandResult{}, invalid("a cohort needs a title and a summary")
	}
	if c.YearFrom == 0 || c.YearTo == 0 || c.YearFrom < -300000 || c.YearFrom > c.YearTo {
		return bus.CommandResult{}, invalid("years %d..%d are not valid (signed, no year 0, from <= to, not before -300000)", c.YearFrom, c.YearTo)
	}
	if err := checkMonthDay("from", c.MonthFrom, c.DayFrom); err != nil {
		return bus.CommandResult{}, err
	}
	if err := checkMonthDay("to", c.MonthTo, c.DayTo); err != nil {
		return bus.CommandResult{}, err
	}
	if c.YearFrom < -3000 && (c.MonthFrom != nil || c.DayFrom != nil) {
		return bus.CommandResult{}, invalid("no month or day before 3000 BCE")
	}
	if c.Confidence < 0 || c.Confidence > 1 {
		return bus.CommandResult{}, invalid("confidence must be 0..1")
	}
	if c.Significance != nil && (*c.Significance < 0 || *c.Significance > 100) {
		return bus.CommandResult{}, invalid("significance must be 0..100")
	}
	if c.Calendar != "" && !has(calendars, c.Calendar) {
		return bus.CommandResult{}, invalid("calendar %q must be gregorian or julian", c.Calendar)
	}
	for _, p := range []string{c.PrecisionFrom, c.PrecisionTo} {
		if p != "" && !has(precisions, p) {
			return bus.CommandResult{}, invalid("precision %q is not valid", p)
		}
	}
	if c.Status != "" && !has(statuses, c.Status) {
		return bus.CommandResult{}, invalid("status %q is not valid", c.Status)
	}
	for _, e := range c.Entities {
		if e.ID == 0 {
			return bus.CommandResult{}, invalid("an entity reference needs an id")
		}
	}
	for _, l := range c.Locations {
		if l.ID == 0 {
			return bus.CommandResult{}, invalid("a location reference needs an id")
		}
	}
	for _, src := range c.Sources {
		if strings.TrimSpace(src.URL) == "" {
			return bus.CommandResult{}, invalid("a source needs a url")
		}
	}

	catID, unknownCat, err := categoryID(ctx, tx, c.Category)
	if err != nil {
		return bus.CommandResult{}, err
	}
	tags := c.Tags
	if unknownCat && c.Category != "" {
		tags = append(append([]string(nil), tags...), "proposed-category:"+c.Category)
	}
	if tags == nil {
		tags = []string{}
	}

	id := c.ID
	var dupOf int64 // the published cohort that a new candidate repeats (v0.7)
	if id != 0 {
		found, err := findID(ctx, tx, `SELECT id FROM cohort WHERE id = $1 FOR UPDATE`, id)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if found == 0 {
			return bus.CommandResult{}, notFound("cohort %d does not exist", id)
		}
	} else {
		// Near-duplicate: same title ignoring case, start year within 1 (data model, 11).
		// A candidate that already repeats a cohort (duplicate_of) is not a match.
		id, err = findID(ctx, tx, `SELECT id FROM cohort
			WHERE lower(title) = lower($1) AND year_from BETWEEN $2 - 1 AND $2 + 1 AND status <> 'rejected'
			  AND duplicate_of IS NULL
			ORDER BY id LIMIT 1 FOR UPDATE`, c.Title, c.YearFrom)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if id != 0 && manual {
			return bus.CommandResult{}, conflict("cohort %d already has this title and year; edit it instead of creating a second one", id)
		}
		if id != 0 {
			var found string
			if err := tx.QueryRow(ctx, `SELECT status::text FROM cohort WHERE id = $1`, id).Scan(&found); err != nil {
				return bus.CommandResult{}, err
			}
			if found != bus.StatusPublished {
				return s.mergeCohort(ctx, tx, env, id, c)
			}
			// A cohort on the map is never changed by an agent. The proposal becomes a
			// candidate of its own, marked as a repeat, and a person decides: replace,
			// merge, reject or delete. A second proposal of the same fact joins the
			// candidate that already waits.
			waiting, err := findID(ctx, tx, `SELECT id FROM cohort WHERE duplicate_of = $1 AND status <> 'rejected'
				ORDER BY id LIMIT 1 FOR UPDATE`, id)
			if err != nil {
				return bus.CommandResult{}, err
			}
			if waiting != 0 {
				return s.mergeCohort(ctx, tx, env, waiting, c)
			}
			dupOf, id = id, 0
		}
		if len(c.Entities) == 0 || len(c.Locations) == 0 || len(c.Sources) == 0 {
			return bus.CommandResult{}, invalid("a new cohort needs at least one entity, one location and one source")
		}
	}

	status := c.Status
	created := c.ID == 0
	if created {
		if status == "" && manual {
			status = bus.StatusPublished // a person's entry goes on the map at once (v0.5)
		}
		if status == "" {
			status = publishPolicy(c)
		}
		var repeats *int64
		if dupOf != 0 {
			repeats = &dupOf
			if status == bus.StatusPublished {
				status = bus.StatusNeedsReview // a repeat is never published without a person
			}
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO cohort (title, summary, category_id, tags, year_from, year_to, month_from, day_from, month_to, day_to,
			                    calendar, calendar_inferred, precision_from, precision_to, display_date,
			                    significance, confidence, status, generated, duplicate_of)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, COALESCE($11, 'gregorian'), $12,
			        COALESCE($13::text::precision_t, 'year'), COALESCE($14::text::precision_t, 'year'), $15,
			        COALESCE($16, 0), $17, $18::text::cohort_status, $19, $20)
			RETURNING id`, c.Title, c.Summary, catID, tags, c.YearFrom, c.YearTo, c.MonthFrom, c.DayFrom, c.MonthTo, c.DayTo,
			nilIfEmpty(c.Calendar), c.CalendarInferred, nilIfEmpty(c.PrecisionFrom), nilIfEmpty(c.PrecisionTo),
			nilIfEmpty(c.DisplayDate), c.Significance, c.Confidence, status, c.Generated, repeats).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE cohort SET title = $2, summary = $3, category_id = $4,
			       tags = CASE WHEN $21::boolean AND cardinality($5::text[]) = 0 THEN tags ELSE $5 END,
			       year_from = $6, year_to = $7,
			       month_from = CASE WHEN $21::boolean THEN COALESCE($8, month_from) ELSE $8 END,
			       day_from = CASE WHEN $21::boolean THEN COALESCE($9, day_from) ELSE $9 END,
			       month_to = CASE WHEN $21::boolean THEN COALESCE($10, month_to) ELSE $10 END,
			       day_to = CASE WHEN $21::boolean THEN COALESCE($11, day_to) ELSE $11 END,
			       calendar = COALESCE($12, calendar),
			       calendar_inferred = CASE WHEN $21::boolean THEN calendar_inferred ELSE $13 END,
			       precision_from = COALESCE($14::text::precision_t, precision_from),
			       precision_to = COALESCE($15::text::precision_t, precision_to),
			       display_date = CASE WHEN $21::boolean AND $16::text IS NULL AND (year_from <> $6 OR year_to <> $7)
			                           THEN NULL ELSE COALESCE($16, display_date) END,
			       significance = COALESCE($17, significance),
			       confidence = CASE WHEN $21::boolean THEN confidence ELSE $18 END,
			       status = COALESCE($19::text::cohort_status, status),
			       generated = CASE WHEN $21::boolean THEN generated ELSE $20 END
			WHERE id = $1`, id, c.Title, c.Summary, catID, tags, c.YearFrom, c.YearTo, c.MonthFrom, c.DayFrom, c.MonthTo, c.DayTo,
			nilIfEmpty(c.Calendar), c.CalendarInferred, nilIfEmpty(c.PrecisionFrom), nilIfEmpty(c.PrecisionTo),
			nilIfEmpty(c.DisplayDate), c.Significance, c.Confidence, nilIfEmpty(status), c.Generated, manual)
	}
	if err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.linkCohort(ctx, tx, id, c); err != nil {
		return bus.CommandResult{}, err
	}
	if err := stamp(ctx, tx, "cohort", id, c.EditedBy); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.afterCohortChange(ctx, tx, env, id, map[bool]string{true: "created", false: "updated"}[created], c.EditedBy); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: id, Created: created, DuplicateOf: dupOf}, nil
}

// mergeCohort folds a near-duplicate into an existing cohort: sources are
// unioned, links are added, and the higher confidence wins.
func (s *Store) mergeCohort(ctx context.Context, tx pgx.Tx, env bus.Envelope, id int64, c bus.CohortUpsert) (bus.CommandResult, error) {
	if _, err := tx.Exec(ctx, `UPDATE cohort SET confidence = GREATEST(confidence, $2) WHERE id = $1`, id, c.Confidence); err != nil {
		return bus.CommandResult{}, err
	}
	add := c
	if err := s.linkCohortAdd(ctx, tx, id, add); err != nil {
		return bus.CommandResult{}, err
	}
	if err := s.afterCohortChange(ctx, tx, env, id, "updated", ""); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{ID: id, Duplicate: true}, nil
}

// linkCohort replaces the entity, location and source links that the command
// carries (nil leaves them unchanged).
func (s *Store) linkCohort(ctx context.Context, tx pgx.Tx, id int64, c bus.CohortUpsert) error {
	if c.Entities != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM cohort_entity WHERE cohort_id = $1`, id); err != nil {
			return err
		}
	}
	if c.Locations != nil {
		// cohort_decade rows reference cohort_location, so they go first
		if _, err := tx.Exec(ctx, `DELETE FROM cohort_decade WHERE cohort_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cohort_location WHERE cohort_id = $1`, id); err != nil {
			return err
		}
	}
	return s.linkCohortAdd(ctx, tx, id, c)
}

func (s *Store) linkCohortAdd(ctx context.Context, tx pgx.Tx, id int64, c bus.CohortUpsert) error {
	for i, e := range c.Entities {
		role := e.Role
		if role == "" {
			role = "actor"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cohort_entity (cohort_id, entity_id, role, ordinal)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id, e.ID, role, i); err != nil {
			return err
		}
	}
	for i, l := range c.Locations {
		role := l.Role
		if role == "" {
			role = "where"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cohort_location (cohort_id, location_id, role, ordinal)
			SELECT $1, $2, $3, $4
			WHERE NOT EXISTS (SELECT 1 FROM cohort_location WHERE cohort_id = $1 AND location_id = $2 AND role = $3)`,
			id, l.ID, role, i); err != nil {
			return err
		}
	}
	for _, src := range c.Sources {
		sid, err := findID(ctx, tx, `SELECT id FROM source WHERE url = $1 ORDER BY id LIMIT 1`, src.URL)
		if err != nil {
			return err
		}
		if sid == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO source (url, title, publisher, license, retrieved_at, raw_document_id)
				VALUES ($1, $2, $3, $4, now(), $5) RETURNING id`, src.URL, nilIfEmpty(src.Title), nilIfEmpty(src.Publisher),
				nilIfEmpty(src.License), nilIfEmpty(src.RawDocumentID)).Scan(&sid)
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cohort_source (cohort_id, source_id, quote) VALUES ($1, $2, $3)
			ON CONFLICT (cohort_id, source_id) DO UPDATE SET quote = COALESCE(EXCLUDED.quote, cohort_source.quote)`,
			id, sid, nilIfEmpty(src.Quote)); err != nil {
			return err
		}
	}
	return nil
}

// afterCohortChange rebuilds the time buckets and announces the change.
func (s *Store) afterCohortChange(ctx context.Context, tx pgx.Tx, env bus.Envelope, id int64, change, by string) error {
	var from, to int
	var status string
	if err := tx.QueryRow(ctx, `SELECT year_from, year_to, status::text FROM cohort WHERE id = $1`, id).Scan(&from, &to, &status); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cohort_decade WHERE cohort_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cohort_decade (decade, cohort_id, cohort_location_id)
		SELECT b, cl.cohort_id, cl.id FROM cohort_location cl, unnest($2::int[]) AS b WHERE cl.cohort_id = $1`,
		id, Buckets(from, to)); err != nil {
		return err
	}
	return s.emit(ctx, tx, env, bus.TopicCohortPublished, idStr(id), bus.TypeCohortPublished,
		bus.CohortPublished{CohortID: id, Status: status, Change: change, EditedBy: by})
}
