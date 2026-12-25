package store

import (
	"testing"
	"time"

	"chronomap/internal/bus"
)

// Manual edits (v0.5): tagging, create-versus-merge, field clearing, deletes.
// Same rules as store_db_test.go: they need TEST_DB_URL and roll back.

const alice = "alice"

func TestDBManualEntityIsTaggedAndNeverMerged(t *testing.T) {
	s, tx, ctx := testStore(t)
	a := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Ada", StartYear: ptr(1815), EndYear: ptr(1852), EditedBy: alice})
	if !a.Created {
		t.Fatalf("%+v", a)
	}
	var by *string
	var at *time.Time
	tx.QueryRow(ctx, `SELECT edited_by, edited_at FROM entity WHERE id = $1`, a.ID).Scan(&by, &at) //nolint:errcheck
	if by == nil || *by != alice || at == nil || time.Since(*at) > time.Minute {
		t.Fatalf("not tagged: %v %v", by, at)
	}
	// a person who asks for a second "Ada" is told it exists; an agent would be matched to it
	if code := reject(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "ada", EditedBy: "bob"}); code != bus.ResultCodeConflict {
		t.Fatalf("duplicate by hand: %q", code)
	}
	if again := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "ada"}); again.Created || again.ID != a.ID {
		t.Fatalf("agent match: %+v", again)
	}
	// the agent write does not remove the tag
	tx.QueryRow(ctx, `SELECT edited_by FROM entity WHERE id = $1`, a.ID).Scan(&by) //nolint:errcheck
	if by == nil || *by != alice {
		t.Fatal("agent write cleared the tag")
	}
	// an edit by id by another person re-tags and may clear the life span
	do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{ID: a.ID, Kind: "person", Name: "Ada Lovelace", EditedBy: "bob"})
	var name string
	var start *int
	tx.QueryRow(ctx, `SELECT name, edited_by, start_year FROM entity WHERE id = $1`, a.ID).Scan(&name, &by, &start) //nolint:errcheck
	if name != "Ada Lovelace" || *by != "bob" || start != nil {
		t.Fatalf("%s %v %v", name, *by, start)
	}
	// a row that nobody edited has no tag
	e := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Agent made"})
	tx.QueryRow(ctx, `SELECT edited_by, edited_at FROM entity WHERE id = $1`, e.ID).Scan(&by, &at) //nolint:errcheck
	if by != nil || at != nil {
		t.Fatalf("untouched row tagged: %v %v", by, at)
	}
}

func TestDBManualLocationIsTaggedAndNeverMerged(t *testing.T) {
	s, tx, ctx := testStore(t)
	l := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Lyon", Lon: ptr(4.83), Lat: ptr(45.76), EditedBy: alice})
	var by *string
	tx.QueryRow(ctx, `SELECT edited_by FROM location WHERE id = $1`, l.ID).Scan(&by) //nolint:errcheck
	if !l.Created || by == nil || *by != alice {
		t.Fatalf("%+v %v", l, by)
	}
	if code := reject(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "LYON", EditedBy: alice}); code != bus.ResultCodeConflict {
		t.Fatalf("duplicate by hand: %q", code)
	}
	// moving the point by id
	do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{ID: l.ID, Kind: "city", Name: "Lyon", Lon: ptr(4.9), Lat: ptr(45.8), EditedBy: alice})
	var lon float64
	tx.QueryRow(ctx, `SELECT ST_X(geom) FROM location WHERE id = $1`, l.ID).Scan(&lon) //nolint:errcheck
	if lon != 4.9 {
		t.Fatal(lon)
	}
}

func TestDBManualCohortIsPublishedTaggedAndKeepsAgentFields(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)

	// an agent proposal: tags, generated, confidence 0.9
	prop := newCohort(ent, loc)
	prop.Category = "no-such-category" // kept as a tag
	pid := do(t, s, tx, ctx, bus.TypeCohortUpsert, prop).ID

	// a person edits it: text and place change, the agent's bookkeeping stays
	edit := prop
	edit.ID, edit.Summary, edit.EditedBy, edit.Confidence, edit.Generated, edit.Category = pid, "Corrected by hand.", alice, 1, false, "art"
	do(t, s, tx, ctx, bus.TypeCohortUpsert, edit)
	var summary string
	var gen bool
	var conf float64
	var tags []string
	var status string
	var by *string
	tx.QueryRow(ctx, `SELECT summary, generated, confidence, tags, status::text, edited_by FROM cohort WHERE id = $1`, pid).
		Scan(&summary, &gen, &conf, &tags, &status, &by) //nolint:errcheck
	if summary != "Corrected by hand." || !gen || conf < 0.89 || conf > 0.91 || len(tags) != 1 || by == nil || *by != alice {
		t.Fatalf("%s gen=%v conf=%v tags=%v by=%v", summary, gen, conf, tags, by)
	}
	if status != bus.StatusNeedsReview {
		t.Fatalf("an edit must not change the review state: %s", status)
	}

	// a new cohort typed by a person is published and tagged at once
	mine := newCohort(ent, loc)
	mine.Title, mine.YearFrom, mine.YearTo, mine.EditedBy, mine.Confidence, mine.Generated = "By hand", 1700, 1700, alice, 1, false
	res := do(t, s, tx, ctx, bus.TypeCohortUpsert, mine)
	tx.QueryRow(ctx, `SELECT status::text, generated, edited_by FROM cohort WHERE id = $1`, res.ID).Scan(&status, &gen, &by) //nolint:errcheck
	if !res.Created || status != bus.StatusPublished || gen || by == nil || *by != alice {
		t.Fatalf("%+v %s %v %v", res, status, gen, by)
	}
	// the same title and year typed again is refused, not merged
	if code := reject(t, s, tx, ctx, bus.TypeCohortUpsert, mine); code != bus.ResultCodeConflict {
		t.Fatalf("duplicate by hand: %q", code)
	}
	// month and day can be removed by changing the year; years can move
	mine.ID, mine.YearFrom, mine.YearTo = res.ID, 1701, 1702
	do(t, s, tx, ctx, bus.TypeCohortUpsert, mine)
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1 AND decade = 1700`, res.ID); n == 0 {
		t.Fatal("buckets were not rebuilt")
	}
}

func TestDBManualConnectionIsTaggedPublishedAndNeverMerged(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	mk := func(title string, year int, st string) int64 {
		c := newCohort(ent, loc)
		c.Title, c.YearFrom, c.YearTo, c.Status = title, year, year, st
		return do(t, s, tx, ctx, bus.TypeCohortUpsert, c).ID
	}
	a, b, d := mk("A", 1400, bus.StatusPublished), mk("B", 1500, bus.StatusPublished), mk("D", 1600, bus.StatusNeedsReview)

	conn := bus.ConnectionUpsert{FromCohortID: a, ToCohortID: b, Category: "cause", Description: "why", Effect: "what", EditedBy: alice}
	r := do(t, s, tx, ctx, bus.TypeConnectionUpsert, conn)
	var st string
	var by *string
	var gen bool
	tx.QueryRow(ctx, `SELECT status::text, edited_by, generated FROM connection WHERE id = $1`, r.ID).Scan(&st, &by, &gen) //nolint:errcheck
	if !r.Created || st != bus.StatusPublished || by == nil || *by != alice || gen {
		t.Fatalf("%+v %s %v", r, st, by)
	}
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, conn); code != bus.ResultCodeConflict {
		t.Fatalf("duplicate by hand: %q", code)
	}
	// to a cohort that is not published yet the link waits for review
	toPending := conn
	toPending.ToCohortID = d
	pr := do(t, s, tx, ctx, bus.TypeConnectionUpsert, toPending)
	tx.QueryRow(ctx, `SELECT status::text FROM connection WHERE id = $1`, pr.ID).Scan(&st) //nolint:errcheck
	if st != bus.StatusNeedsReview {
		t.Fatalf("status %s", st)
	}
	// editing the text by id keeps the review state of an agent link
	ag := do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: b, ToCohortID: a, Direction: bus.DirectionBoth,
		Category: "parallel", Description: "x", Effect: "y", Generated: true, Confidence: 0.7})
	do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{ID: ag.ID, FromCohortID: a, ToCohortID: b, Direction: bus.DirectionBoth,
		Category: "parallel", Description: "better words", Effect: "y", EditedBy: alice})
	var desc string
	tx.QueryRow(ctx, `SELECT status::text, generated, description FROM connection WHERE id = $1`, ag.ID).Scan(&st, &gen, &desc) //nolint:errcheck
	if st != bus.StatusNeedsReview || !gen || desc != "better words" {
		t.Fatalf("%s %v %s", st, gen, desc)
	}
}

func TestDBDeleteChecksWhatStillPointsAtTheRow(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	c1, c2 := newCohort(ent, loc), newCohort(ent, loc)
	c1.Title, c1.Status = "One", bus.StatusPublished
	c2.Title, c2.YearFrom, c2.YearTo, c2.Status = "Two", 1600, 1600, bus.StatusPublished
	id1, id2 := do(t, s, tx, ctx, bus.TypeCohortUpsert, c1).ID, do(t, s, tx, ctx, bus.TypeCohortUpsert, c2).ID
	cn := do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: id1, ToCohortID: id2, Category: "cause", Description: "d", Effect: "e"}).ID
	del := func(_ string, id int64, with bool) bus.RowDelete {
		return bus.RowDelete{ID: id, EditedBy: alice, WithConnections: with}
	}

	// usage numbers, as the Edit tab shows them before the person asks
	if u, err := usageOf(ctx, tx, "entity", ent); err != nil || u.cohorts != 2 || u.connections != 1 {
		t.Fatalf("entity usage %+v %v", u, err)
	}
	if u, err := usageOf(ctx, tx, "cohort", id1); err != nil || u.connections != 1 {
		t.Fatalf("cohort usage %+v %v", u, err)
	}
	if _, err := usageOf(ctx, tx, "planet", 1); err == nil {
		t.Fatal("unknown target accepted")
	}

	// an entity and a location that cohorts use cannot go
	if code := reject(t, s, tx, ctx, bus.TypeEntityDelete, del("", ent, false)); code != bus.ResultCodeConflict {
		t.Fatalf("used entity: %q", code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeLocationDelete, del("", loc, false)); code != bus.ResultCodeConflict {
		t.Fatalf("used location: %q", code)
	}
	// a place with a child place cannot go either
	child := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "site", Name: "Duomo", ParentID: &loc}).ID
	spare := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Spare"}).ID
	if code := reject(t, s, tx, ctx, bus.TypeLocationDelete, del("", loc, false)); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
	// a cohort with a connection cannot go unless the person confirms
	if code := reject(t, s, tx, ctx, bus.TypeCohortDelete, del("", id1, false)); code != bus.ResultCodeConflict {
		t.Fatalf("cohort with connection: %q", code)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort WHERE id = $1`, id1); n != 1 {
		t.Fatal("refused delete removed the row")
	}
	// the person must be named, and the row must exist
	if code := reject(t, s, tx, ctx, bus.TypeConnectionDelete, bus.RowDelete{ID: cn}); code != bus.ResultCodeInvalid {
		t.Fatalf("anonymous delete: %q", code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeConnectionDelete, del("", 909090, false)); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeEntityDelete, del("", 909090, false)); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}

	// free rows go
	do(t, s, tx, ctx, bus.TypeLocationDelete, del("", spare, false))
	do(t, s, tx, ctx, bus.TypeLocationDelete, del("", child, false))
	do(t, s, tx, ctx, bus.TypeConnectionDelete, del("", cn, false))
	if n := count(t, tx, ctx, `SELECT count(*) FROM connection WHERE id = $1`, cn); n != 0 {
		t.Fatal("connection not deleted")
	}
	// cohort delete takes its links with it; entity and location are free afterwards
	cn2 := do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: id1, ToCohortID: id2, Category: "parallel", Description: "d", Effect: "e"}).ID
	res := do(t, s, tx, ctx, bus.TypeCohortDelete, del("", id1, true))
	if res.Count != 1 {
		t.Fatalf("%+v", res)
	}
	for _, q := range []string{`SELECT count(*) FROM cohort WHERE id = $1`, `SELECT count(*) FROM cohort_entity WHERE cohort_id = $1`,
		`SELECT count(*) FROM cohort_location WHERE cohort_id = $1`, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1`} {
		if n := count(t, tx, ctx, q, id1); n != 0 {
			t.Errorf("%s: %d left", q, n)
		}
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM connection WHERE id = $1`, cn2); n != 0 {
		t.Fatal("connection of the deleted cohort left")
	}
	do(t, s, tx, ctx, bus.TypeCohortDelete, del("", id2, false)) // no connections left: no confirmation needed
	do(t, s, tx, ctx, bus.TypeEntityDelete, del("", ent, false))
	do(t, s, tx, ctx, bus.TypeLocationDelete, del("", loc, false))

	// the deletes were announced through the outbox, with the person
	if n := count(t, tx, ctx, `SELECT count(*) FROM outbox WHERE payload->'payload'->>'change' = 'deleted' AND payload->'payload'->>'edited_by' = $1`, alice); n < 7 {
		t.Fatalf("%d delete events", n)
	}
}
