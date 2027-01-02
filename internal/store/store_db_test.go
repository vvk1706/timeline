package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"chronomap/internal/bus"
)

// These tests run the real handlers against PostgreSQL + PostGIS. They need a
// database that has migrations/0001_init.sql applied plus the connection
// categories "cause" and "parallel", and are skipped unless TEST_DB_URL is set:
//
//	TEST_DB_URL=postgres://chronomap:...@host:5432/chronomap_test go test ./internal/store
//
// Every test works inside a transaction that is rolled back, so the database
// stays empty.

func testStore(t *testing.T) (*Store, pgx.Tx, context.Context) {
	t.Helper()
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(ctx) }) //nolint:errcheck
	return &Store{DB: pool, Log: nil, Name: "store-test"}, tx, ctx
}

func cmd(t *testing.T, typ string, payload any) bus.Envelope {
	t.Helper()
	env, err := bus.NewEnvelope("test", typ, payload)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// do applies a command and returns its result, failing the test on an error.
func do(t *testing.T, s *Store, tx pgx.Tx, ctx context.Context, typ string, payload any) bus.CommandResult {
	t.Helper()
	res, err := s.apply(ctx, tx, cmd(t, typ, payload))
	if err != nil {
		t.Fatalf("%s: %v", typ, err)
	}
	return res
}

// reject applies a command that must be refused and returns the error code.
func reject(t *testing.T, s *Store, tx pgx.Tx, ctx context.Context, typ string, payload any) string {
	t.Helper()
	// A database error aborts a transaction; production gives every command its
	// own, so the test does the same with a savepoint.
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Rollback(ctx) //nolint:errcheck
	_, err = s.apply(ctx, sp, cmd(t, typ, payload))
	err = classify(err) // as runCommand does: a constraint violation is the sender's error
	ce, ok := err.(*cmdError)
	if !ok {
		t.Fatalf("%s: want a rejection, got %v", typ, err)
	}
	return ce.code
}

func count(t *testing.T, tx pgx.Tx, ctx context.Context, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seed creates one entity, one location and returns their ids.
func seed(t *testing.T, s *Store, tx pgx.Tx, ctx context.Context) (ent, loc int64) {
	ent = do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Leonardo da Vinci", WikidataID: ptr("Q762")}).ID
	loc = do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Milan", Lon: ptr(9.19), Lat: ptr(45.46)}).ID
	return
}

func newCohort(ent, loc int64) bus.CohortUpsert {
	return bus.CohortUpsert{
		Title: "The Last Supper painted", Summary: "Leonardo paints the mural in Milan.", Category: "art",
		YearFrom: 1495, YearTo: 1498, Confidence: 0.9, Generated: true,
		Entities:  []bus.EntityRef{{ID: ent, Role: "author"}},
		Locations: []bus.LocationRef{{ID: loc}},
		Sources:   []bus.SourceRef{{URL: "https://en.wikipedia.org/wiki/Leonardo_da_Vinci", Quote: "painted in Milan"}},
	}
}

func TestDBEntityAndLocationAreMatchedNotDuplicated(t *testing.T) {
	s, tx, ctx := testStore(t)
	a := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Leonardo da Vinci", WikidataID: ptr("Q762")})
	if !a.Created || a.ID == 0 {
		t.Fatalf("%+v", a)
	}
	// same Wikidata id with another spelling -> same row, updated
	b := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Leonardo", WikidataID: ptr("Q762"), Significance: ptr(98)})
	if b.Created || b.ID != a.ID {
		t.Fatalf("by wikidata: %+v", b)
	}
	// no id at all -> found by kind and name ignoring case
	c := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "LEONARDO"})
	if c.Created || c.ID != a.ID {
		t.Fatalf("by name: %+v", c)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM entity WHERE name ILIKE 'leonardo%'`); n != 1 {
		t.Fatalf("%d rows", n)
	}
	// a different kind is a different entity
	if d := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "work", Name: "Leonardo"}); !d.Created {
		t.Fatal("kind must separate")
	}
	// names are replaced, nil leaves them
	do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{ID: a.ID, Kind: "person", Name: "Leonardo da Vinci",
		Names: []bus.NameVariant{{Name: "Leonardo di ser Piero", Lang: "it"}}})
	do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{ID: a.ID, Kind: "person", Name: "Leonardo da Vinci"})
	if n := count(t, tx, ctx, `SELECT count(*) FROM entity_name WHERE entity_id = $1`, a.ID); n != 1 {
		t.Fatalf("names %d", n)
	}
	// the change goes to the outbox in the same transaction
	if n := count(t, tx, ctx, `SELECT count(*) FROM outbox WHERE topic = 'dictionary.changed' AND key = $1`, idStr(a.ID)); n < 2 {
		t.Fatalf("outbox %d", n)
	}

	if code := reject(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: " "}); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{ID: 999999, Kind: "person", Name: "x"}); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}

	l1 := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Istanbul", Lon: ptr(28.97), Lat: ptr(41.01), GeonamesID: ptr(int64(745044))})
	l2 := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Constantinople", GeonamesID: ptr(int64(745044))})
	if l2.Created || l2.ID != l1.ID {
		t.Fatalf("by geonames: %+v", l2)
	}
	if code := reject(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "x", Lon: ptr(1.0)}); code != bus.ResultCodeInvalid {
		t.Fatal("lon without lat:", code)
	}
}

func TestDBCohortCreateMergeAndBuckets(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)

	c := newCohort(ent, loc)
	r := do(t, s, tx, ctx, bus.TypeCohortUpsert, c)
	if !r.Created {
		t.Fatalf("%+v", r)
	}
	var status string
	var dec int
	if err := tx.QueryRow(ctx, `SELECT status::text, decade_from FROM cohort WHERE id = $1`, r.ID).Scan(&status, &dec); err != nil {
		t.Fatal(err)
	}
	if status != bus.StatusNeedsReview || dec != 1490 { // generated bucket comes from time_bucket()
		t.Fatalf("status %s decade %d", status, dec)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1 AND decade = 1490`, r.ID); n != 1 {
		t.Fatalf("cohort_decade %d", n)
	}

	// the same statement from another source is merged: sources unioned, confidence max
	c2 := c
	c2.Confidence = 0.97
	c2.YearFrom, c2.YearTo = 1496, 1496
	c2.Sources = []bus.SourceRef{{URL: "https://www.wikidata.org/wiki/Q762"}}
	m := do(t, s, tx, ctx, bus.TypeCohortUpsert, c2)
	if !m.Duplicate || m.ID != r.ID {
		t.Fatalf("merge: %+v", m)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_source WHERE cohort_id = $1`, r.ID); n != 2 {
		t.Fatalf("sources %d", n)
	}
	var conf float32
	tx.QueryRow(ctx, `SELECT confidence FROM cohort WHERE id = $1`, r.ID).Scan(&conf) //nolint:errcheck
	if conf < 0.96 {
		t.Fatalf("confidence %v", conf)
	}

	// an update of the years rebuilds the buckets
	up := c
	up.ID = r.ID
	up.YearFrom, up.YearTo = 1495, 1511
	do(t, s, tx, ctx, bus.TypeCohortUpsert, up)
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1`, r.ID); n != 3 {
		t.Fatalf("buckets after update %d", n)
	}

	// an unknown category is stored as "other" and the proposal is kept in the tags
	u := newCohort(ent, loc)
	u.Title, u.Category = "Something else", "no-such-category"
	ur := do(t, s, tx, ctx, bus.TypeCohortUpsert, u)
	var slug string
	var tags []string
	tx.QueryRow(ctx, `SELECT cat.slug, c.tags FROM cohort c JOIN category cat ON cat.id = c.category_id WHERE c.id = $1`, ur.ID).Scan(&slug, &tags) //nolint:errcheck
	if slug != "other" || len(tags) != 1 || tags[0] != "proposed-category:no-such-category" {
		t.Fatalf("%s %v", slug, tags)
	}
}

func TestDBCohortValidation(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	for name, mod := range map[string]func(*bus.CohortUpsert){
		"year 0":          func(c *bus.CohortUpsert) { c.YearFrom = 0 },
		"from after to":   func(c *bus.CohortUpsert) { c.YearFrom, c.YearTo = 1500, 1400 },
		"prehistory":      func(c *bus.CohortUpsert) { c.YearFrom, c.YearTo = -400000, -399999 },
		"month on 5000bc": func(c *bus.CohortUpsert) { c.YearFrom, c.YearTo, c.MonthFrom = -5000, -5000, ptr(3) },
		"bad month":       func(c *bus.CohortUpsert) { c.MonthFrom = ptr(13) },
		"confidence":      func(c *bus.CohortUpsert) { c.Confidence = 1.5 },
		"empty summary":   func(c *bus.CohortUpsert) { c.Summary = "  " },
		"no source":       func(c *bus.CohortUpsert) { c.Sources = nil },
		"no entity":       func(c *bus.CohortUpsert) { c.Entities = nil },
		"no location":     func(c *bus.CohortUpsert) { c.Locations = nil },
		"bad calendar":    func(c *bus.CohortUpsert) { c.Calendar = "mayan" },
		"bad status":      func(c *bus.CohortUpsert) { c.Status = "weird" },
		"missing entity":  func(c *bus.CohortUpsert) { c.Entities = []bus.EntityRef{{ID: 424242}} },
	} {
		c := newCohort(ent, loc)
		mod(&c)
		if code := reject(t, s, tx, ctx, bus.TypeCohortUpsert, c); code != bus.ResultCodeInvalid {
			t.Errorf("%s: code %q", name, code)
		}
	}
	if code := reject(t, s, tx, ctx, bus.TypeCohortUpsert, bus.CohortUpsert{ID: 777777, Title: "x", Summary: "y", Category: "art", YearFrom: 1, YearTo: 1}); code != bus.ResultCodeNotFound {
		t.Errorf("update of a missing cohort: %q", code)
	}
}

func TestDBConnectionRules(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	mk := func(title string, year int, st string) int64 {
		c := newCohort(ent, loc)
		c.Title, c.YearFrom, c.YearTo, c.Status = title, year, year, st
		return do(t, s, tx, ctx, bus.TypeCohortUpsert, c).ID
	}
	a := mk("A", 1400, bus.StatusPublished)
	b := mk("B", 1500, bus.StatusPublished)
	d := mk("D", 1600, bus.StatusNeedsReview)

	conn := bus.ConnectionUpsert{FromCohortID: a, ToCohortID: b, Category: "cause", Description: "why", Effect: "what changed", Status: bus.StatusPublished}
	r := do(t, s, tx, ctx, bus.TypeConnectionUpsert, conn)
	if !r.Created {
		t.Fatal("create")
	}
	// rule 3: the same pair and category exists once
	if again := do(t, s, tx, ctx, bus.TypeConnectionUpsert, conn); again.Created || again.ID != r.ID {
		t.Fatalf("again: %+v", again)
	}
	// a different category is a different connection
	conn2 := conn
	conn2.Category = "parallel"
	if other := do(t, s, tx, ctx, bus.TypeConnectionUpsert, conn2); !other.Created {
		t.Fatal("other category")
	}
	// rule 2: never to itself
	self := conn
	self.ToCohortID = a
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, self); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
	// rule 1: both ends exist
	missing := conn
	missing.ToCohortID = 909090
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, missing); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}
	// a two-way link is stored once, lower id first, even if sent reversed
	both := bus.ConnectionUpsert{FromCohortID: b, ToCohortID: a, Direction: bus.DirectionBoth, Category: "parallel",
		Description: "side by side", Effect: "x", EffectReverse: ptr("y")}
	bothRes := do(t, s, tx, ctx, bus.TypeConnectionUpsert, both)
	var from, to int64
	tx.QueryRow(ctx, `SELECT from_cohort_id, to_cohort_id FROM connection WHERE id = $1`, bothRes.ID).Scan(&from, &to) //nolint:errcheck
	if from != a || to != b {
		t.Fatalf("two-way stored as %d -> %d", from, to)
	}
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: a, ToCohortID: b, Category: "cause",
		Description: "d", Effect: "e", EffectReverse: ptr("no")}); code != bus.ResultCodeInvalid {
		t.Fatal("effect_reverse on a one-way link:", code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: a, ToCohortID: b, Category: "nope", Description: "d", Effect: "e"}); code != bus.ResultCodeInvalid {
		t.Fatal("unknown category:", code)
	}

	// published only when both ends are published: a link to a pending cohort stays in review
	toPending := conn
	toPending.ToCohortID = d
	pr := do(t, s, tx, ctx, bus.TypeConnectionUpsert, toPending)
	var st string
	tx.QueryRow(ctx, `SELECT status::text FROM connection WHERE id = $1`, pr.ID).Scan(&st) //nolint:errcheck
	if st != bus.StatusNeedsReview {
		t.Fatalf("status %s", st)
	}
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: pr.ID, Decision: bus.DecisionApprove}); code != bus.ResultCodeConflict {
		t.Fatal("approve with a pending end:", code)
	}
	// once the cohort is approved the connection can be too
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: d, Decision: bus.DecisionApprove})
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: pr.ID, Decision: bus.DecisionApprove})

	// rejecting a cohort rejects its connections (rule 6)
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: b, Decision: bus.DecisionReject})
	if n := count(t, tx, ctx, `SELECT count(*) FROM connection WHERE (from_cohort_id = $1 OR to_cohort_id = $1) AND status <> 'rejected'`, b); n != 0 {
		t.Fatalf("%d connections still live", n)
	}
	// and nothing new may point at it
	if code := reject(t, s, tx, ctx, bus.TypeConnectionUpsert, conn2); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
}

func TestDBReviewBatch(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	for i, conf := range []float64{0.6, 0.85, 0.95} {
		c := newCohort(ent, loc)
		c.Title, c.Confidence, c.YearFrom, c.YearTo = string(rune('A'+i)), conf, 1000+i*100, 1000+i*100
		c.Status = bus.StatusNeedsReview
		do(t, s, tx, ctx, bus.TypeCohortUpsert, c)
	}
	res := do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohortsAbove, Decision: bus.DecisionApprove, MinConfidence: ptr(0.8)})
	if res.Count != 2 || len(res.IDs) != 2 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort WHERE status = 'needs_review'`); n != 1 {
		t.Fatalf("%d left", n)
	}
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohortsAbove, Decision: bus.DecisionApprove}); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: "nothing", Decision: bus.DecisionApprove}); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
}

func TestDBCategoryEdit(t *testing.T) {
	s, tx, ctx := testStore(t)
	do(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionCreate, Slug: "literature", Name: ptr("Literature"), Colour: ptr("#aa5500"), Glyph: ptr("book")})
	if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionCreate, Slug: "literature", Name: ptr("Again")}); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
	do(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionUpdate, Slug: "literature", Colour: ptr("#00aa55")})
	var name, colour string
	tx.QueryRow(ctx, `SELECT name, colour FROM category WHERE slug = 'literature'`).Scan(&name, &colour) //nolint:errcheck
	if name != "Literature" || colour != "#00aa55" {                                                     // a nil field is left unchanged
		t.Fatalf("%s %s", name, colour)
	}
	for _, bad := range []bus.CategoryEdit{
		{Action: bus.ActionCreate, Slug: "Bad Slug", Name: ptr("x")},
		{Action: bus.ActionUpdate, Slug: "literature", Colour: ptr("red")},
		{Action: bus.ActionUpdate, Slug: "literature", Glyph: ptr("hexagon")},
		{Action: bus.ActionArchive, Slug: "other"},
		{Action: bus.ActionMerge, Slug: "other", MergeInto: "art"},
		{Action: bus.ActionMerge, Slug: "literature", MergeInto: "literature"},
		{Action: "explode", Slug: "literature"},
	} {
		if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bad); code != bus.ResultCodeInvalid {
			t.Errorf("%+v: %q", bad, code)
		}
	}
	if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionUpdate, Slug: "ghost"}); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}

	// merge moves the cohorts, archives the source, and the old slug still resolves
	ent, loc := seed(t, s, tx, ctx)
	c := newCohort(ent, loc)
	c.Category = "literature"
	cid := do(t, s, tx, ctx, bus.TypeCohortUpsert, c).ID
	m := do(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionMerge, Slug: "literature", MergeInto: "art"})
	if m.Count != 1 {
		t.Fatalf("%+v", m)
	}
	var slug string
	tx.QueryRow(ctx, `SELECT cat.slug FROM cohort c JOIN category cat ON cat.id = c.category_id WHERE c.id = $1`, cid).Scan(&slug) //nolint:errcheck
	if slug != "art" {
		t.Fatal(slug)
	}
	c2 := newCohort(ent, loc)
	c2.Title, c2.Category = "Via the old slug", "literature"
	c2id := do(t, s, tx, ctx, bus.TypeCohortUpsert, c2).ID
	tx.QueryRow(ctx, `SELECT cat.slug FROM cohort c JOIN category cat ON cat.id = c.category_id WHERE c.id = $1`, c2id).Scan(&slug) //nolint:errcheck
	if slug != "art" {
		t.Fatalf("old slug redirected to %q", slug)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM category WHERE slug = 'literature' AND is_active`); n != 0 {
		t.Fatal("not archived")
	}
}

func TestDBRawDocument(t *testing.T) {
	s, tx, ctx := testStore(t)
	body := "cleaned text"
	id := "5a9fe2ffde0dd1e15ac1ed5fc2f21b5ed8f0c4d7e2b2a2f4b69f35cde6a0e5b1"
	if code := reject(t, s, tx, ctx, bus.TypeRawDocumentSave, bus.RawDocumentSave{ID: id, URL: "https://x", Body: body}); code != bus.ResultCodeInvalid {
		t.Fatalf("wrong hash: %q", code)
	}
	ok := bus.RawDocumentSave{ID: sha(body), URL: "https://x", Body: body}
	if r := do(t, s, tx, ctx, bus.TypeRawDocumentSave, ok); !r.Created {
		t.Fatal("first save")
	}
	if r := do(t, s, tx, ctx, bus.TypeRawDocumentSave, ok); r.Created {
		t.Fatal("second save must have no effect")
	}
}

func TestDBQueries(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	pub := newCohort(ent, loc)
	pub.Status = bus.StatusPublished
	pid := do(t, s, tx, ctx, bus.TypeCohortUpsert, pub).ID
	cand := newCohort(ent, loc)
	cand.Title = "A proposal"
	cid := do(t, s, tx, ctx, bus.TypeCohortUpsert, cand).ID
	do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: pid, ToCohortID: cid, Category: "cause", Description: "d", Effect: "e"})

	// the pool does not see uncommitted rows, so run the query kind's SQL on the transaction
	var title, place string
	var lon float64
	var status string
	if err := tx.QueryRow(ctx, cohortSelect+` WHERE c.id = $1`, pid).Scan(new(int64), &title, new(string), new(string), new(string), &place, &lon, new(float64),
		new(int), new(int), new(string), &status, new(float64), new(bool), new(int), new(int64), new(string), new(*time.Time)); err != nil {
		t.Fatal(err)
	}
	if place != "Milan" || lon < 9.18 || lon > 9.2 || status != bus.StatusPublished {
		t.Fatalf("%s %s %v %s", title, place, lon, status)
	}
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestDBCategoryDelete(t *testing.T) {
	s, tx, ctx := testStore(t)
	do(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionCreate, Slug: "doomed", Name: ptr("Doomed")})
	do(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionDelete, Slug: "doomed"})
	var n int
	tx.QueryRow(ctx, `SELECT count(*) FROM category WHERE slug = 'doomed'`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Fatal("category not deleted")
	}
	if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionDelete, Slug: "doomed"}); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionDelete, Slug: "other"}); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
	// a category that a cohort uses is refused
	ent, loc := seed(t, s, tx, ctx)
	c := newCohort(ent, loc)
	do(t, s, tx, ctx, bus.TypeCohortUpsert, c)
	if code := reject(t, s, tx, ctx, bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionDelete, Slug: c.Category}); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
}

func TestDBSettingSet(t *testing.T) {
	s, tx, ctx := testStore(t)
	off, on := json.RawMessage(`false`), json.RawMessage(`true`)
	do(t, s, tx, ctx, bus.TypeSettingSet, bus.SettingSet{Key: bus.SettingEditEnabled, Value: off, EditedBy: "command-center"})
	do(t, s, tx, ctx, bus.TypeSettingSet, bus.SettingSet{Key: bus.SettingEditEnabled, Value: on, EditedBy: "command-center"})
	do(t, s, tx, ctx, bus.TypeSettingSet, bus.SettingSet{Key: bus.SettingEditEnabled, Value: off, EditedBy: "command-center"})
	var v, by string
	tx.QueryRow(ctx, `SELECT value::text, updated_by FROM setting WHERE key = $1`, bus.SettingEditEnabled).Scan(&v, &by) //nolint:errcheck
	if v != "false" || by != "command-center" {
		t.Fatalf("%s %s", v, by)
	}
	for _, bad := range []bus.SettingSet{
		{Key: "no.such.key", Value: on},
		{Key: bus.SettingEditEnabled, Value: json.RawMessage(`"yes"`)},
	} {
		if code := reject(t, s, tx, ctx, bus.TypeSettingSet, bad); code != bus.ResultCodeInvalid {
			t.Errorf("%+v: %q", bad, code)
		}
	}
}

func TestDBCandidateDeleteCleansUpOnlyNewUnusedDictionaryRows(t *testing.T) {
	s, tx, ctx := testStore(t)
	existingEnt, existingLoc := seed(t, s, tx, ctx)
	// Publish a cohort using the existing entity & location so they are in use
	pub := newCohort(existingEnt, existingLoc)
	pub.Status = bus.StatusPublished
	pub.EditedBy = "alice"
	do(t, s, tx, ctx, bus.TypeCohortUpsert, pub)

	// Create auto entity & location for a candidate cohort
	newEnt := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Candidate Only Person", Status: "auto"}).ID
	newLoc := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Candidate Only Place", Status: "auto"}).ID

	cand := bus.CohortUpsert{
		Title: "Temp Candidate", Summary: "s", Category: "politics", YearFrom: 1500, Confidence: 0.7, Generated: true,
		Entities: []bus.EntityRef{{ID: existingEnt}, {ID: newEnt}},
		Locations: []bus.LocationRef{{ID: existingLoc}, {ID: newLoc}},
		Sources: []bus.SourceRef{{Title: "src"}},
	}
	candID := do(t, s, tx, ctx, bus.TypeCohortUpsert, cand).ID
	do(t, s, tx, ctx, bus.TypeCohortDelete, bus.RowDelete{ID: candID, EditedBy: "alice", WithConnections: true})

	var n int
	tx.QueryRow(ctx, `SELECT count(*) FROM entity WHERE id = $1`, newEnt).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Errorf("new unused auto entity %d should be deleted", newEnt)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM location WHERE id = $1`, newLoc).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Errorf("new unused auto location %d should be deleted", newLoc)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM entity WHERE id = $1`, existingEnt).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Errorf("existing entity %d must be kept", existingEnt)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM location WHERE id = $1`, existingLoc).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Errorf("existing location %d must be kept", existingLoc)
	}
}

func TestDBSnapshotSaveAndQuery(t *testing.T) {
	s, tx, ctx := testStore(t)
	res := do(t, s, tx, ctx, bus.TypeSnapshotSave, bus.SnapshotSave{Name: " Rome ", Description: " d ",
		Filters: map[string][]string{"f": {"1"}, "cat": {"war", "trade"}, "from": {"-500"}}, CreatedBy: "alice"})
	if res.ID == 0 {
		t.Fatal("no id")
	}
	var name, desc, by, cats string
	tx.QueryRow(ctx, `SELECT name, description, created_by, filters->'cat'->>1 FROM snapshot WHERE id = $1`, res.ID).Scan(&name, &desc, &by, &cats) //nolint:errcheck
	if name != "Rome" || desc != "d" || by != "alice" || cats != "trade" {
		t.Fatalf("%q %q %q %q", name, desc, by, cats)
	}
	// an empty name becomes the timestamp of the save
	res = do(t, s, tx, ctx, bus.TypeSnapshotSave, bus.SnapshotSave{Filters: map[string][]string{}})
	tx.QueryRow(ctx, `SELECT name FROM snapshot WHERE id = $1`, res.ID).Scan(&name) //nolint:errcheck
	if len(name) != len("2006-01-02 15:04:05") {
		t.Fatalf("default name %q", name)
	}
	for _, bad := range []bus.SnapshotSave{
		{Name: "x", Filters: map[string][]string{"sel": {"3"}}},
		{Name: strings.Repeat("x", 201), Filters: map[string][]string{}},
	} {
		if code := reject(t, s, tx, ctx, bus.TypeSnapshotSave, bad); code != bus.ResultCodeInvalid {
			t.Errorf("%+v: %q", bad, code)
		}
	}
	// the query reads through the pool, so it sees committed rows only: write one, read it, remove it
	var id int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO snapshot (name, filters) VALUES ('query test', '{"cat": ["war"]}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec(ctx, `DELETE FROM snapshot WHERE id = $1`, id) }) //nolint:errcheck
	total, rows, err := s.querySnapshots(ctx, 0, 10)
	if err != nil || total < 1 || len(rows) < 1 {
		t.Fatalf("%d %d %v", total, len(rows), err)
	}
	var v bus.SnapshotView
	if err := json.Unmarshal(rows[0], &v); err != nil || v.ID != id || v.Name != "query test" || v.Filters["cat"][0] != "war" {
		t.Fatalf("%+v %v", v, err)
	}
}
