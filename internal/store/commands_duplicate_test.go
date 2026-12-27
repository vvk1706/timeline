package store

import (
	"testing"

	"chronomap/internal/bus"
)

// Duplicate candidates (v0.7): same rules as store_db_test.go, they need TEST_DB_URL and roll back.

func TestDBProposalThatRepeatsAPublishedCohortBecomesACandidateOfItsOwn(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	pub := newCohort(ent, loc)
	pub.Status, pub.Summary = bus.StatusPublished, "The old text."
	pid := do(t, s, tx, ctx, bus.TypeCohortUpsert, pub).ID

	prop := newCohort(ent, loc)
	prop.Summary = "The new, fuller text."
	prop.Sources = []bus.SourceRef{{URL: "https://example.org/other"}}
	r := do(t, s, tx, ctx, bus.TypeCohortUpsert, prop)
	if !r.Created || r.Duplicate || r.DuplicateOf != pid || r.ID == pid {
		t.Fatalf("a repeat must be a new candidate pointing at the cohort: %+v", r)
	}
	var st, text string
	var dup int64
	tx.QueryRow(ctx, `SELECT status::text, COALESCE(duplicate_of, 0) FROM cohort WHERE id = $1`, r.ID).Scan(&st, &dup) //nolint:errcheck
	if st != bus.StatusNeedsReview || dup != pid {
		t.Fatalf("candidate: %s repeats %d", st, dup)
	}
	tx.QueryRow(ctx, `SELECT summary FROM cohort WHERE id = $1`, pid).Scan(&text) //nolint:errcheck
	if text != "The old text." {
		t.Fatalf("an agent must not change a published cohort: %q", text)
	}

	// the same fact proposed again joins the candidate that waits instead of making a third row
	again := do(t, s, tx, ctx, bus.TypeCohortUpsert, prop)
	if !again.Duplicate || again.ID != r.ID {
		t.Fatalf("second proposal: %+v", again)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort WHERE lower(title) = lower($1)`, prop.Title); n != 2 {
		t.Fatalf("%d rows", n)
	}

	// a person's own create is still refused, as before
	manual := newCohort(ent, loc)
	manual.EditedBy = "alice"
	if code := reject(t, s, tx, ctx, bus.TypeCohortUpsert, manual); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
	// a proposal that repeats a cohort that is still a candidate is merged into it, as before
	other := newCohort(ent, loc)
	other.Title = "Still waiting"
	first := do(t, s, tx, ctx, bus.TypeCohortUpsert, other)
	if m := do(t, s, tx, ctx, bus.TypeCohortUpsert, other); !m.Duplicate || m.ID != first.ID || m.DuplicateOf != 0 {
		t.Fatalf("%+v", m)
	}
}

func TestDBRepeatingCandidateIsNotAcceptedButCanBeRejected(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	pub := newCohort(ent, loc)
	pub.Status = bus.StatusPublished
	pid := do(t, s, tx, ctx, bus.TypeCohortUpsert, pub).ID
	cid := do(t, s, tx, ctx, bus.TypeCohortUpsert, newCohort(ent, loc)).ID

	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionApprove}); code != bus.ResultCodeConflict {
		t.Fatal("accepting a repeat:", code)
	}
	// the batch leaves it alone
	if res := do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohortsAbove, Decision: bus.DecisionApprove, MinConfidence: ptr(0.0)}); res.Count != 0 {
		t.Fatalf("batch %+v", res)
	}
	// a cohort that repeats nothing cannot be replaced or merged
	for _, d := range []string{bus.DecisionReplace, bus.DecisionMerge} {
		if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: pid, Decision: d}); code != bus.ResultCodeConflict {
			t.Fatal(d, code)
		}
	}
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: 1, Decision: bus.DecisionMerge}); code != bus.ResultCodeInvalid {
		t.Fatal(code)
	}
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: 987654, Decision: bus.DecisionMerge}); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}
	// reject works, and the published cohort stays
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionReject})
	var st string
	tx.QueryRow(ctx, `SELECT status::text FROM cohort WHERE id = $1`, pid).Scan(&st) //nolint:errcheck
	if st != bus.StatusPublished {
		t.Fatal(st)
	}
}

func TestDBReplaceAndMergeSettleARepeatingCandidate(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	ent2 := do(t, s, tx, ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: "person", Name: "Pupil of Leonardo"}).ID
	loc2 := do(t, s, tx, ctx, bus.TypeLocationUpsert, bus.LocationUpsert{Kind: "city", Name: "Florence", Lon: ptr(11.25), Lat: ptr(43.77)}).ID
	neighbour := newCohort(ent, loc)
	neighbour.Title, neighbour.YearFrom, neighbour.YearTo, neighbour.Status = "Neighbour", 1300, 1300, bus.StatusPublished
	nid := do(t, s, tx, ctx, bus.TypeCohortUpsert, neighbour).ID

	// a published cohort, its connection, and a fuller proposal with other links
	mk := func(title string) (pid, cid int64) {
		pub := newCohort(ent, loc)
		pub.Title, pub.Status, pub.Summary = title, bus.StatusPublished, "Old text of "+title
		pid = do(t, s, tx, ctx, bus.TypeCohortUpsert, pub).ID
		do(t, s, tx, ctx, bus.TypeConnectionUpsert, bus.ConnectionUpsert{FromCohortID: nid, ToCohortID: pid, Category: "cause", Description: "d", Effect: "e"})
		prop := newCohort(ent2, loc2)
		prop.Title, prop.Summary, prop.YearFrom, prop.YearTo, prop.Confidence = title, "New text of "+title, 1496, 1499, 0.97
		prop.Sources = []bus.SourceRef{{URL: "https://example.org/" + title}}
		r := do(t, s, tx, ctx, bus.TypeCohortUpsert, prop)
		if r.DuplicateOf != pid {
			t.Fatalf("%+v", r)
		}
		return pid, r.ID
	}

	// merge: links and sources are added, the text, years and connection stay, the candidate is gone
	pid, cid := mk("Merged one")
	res := do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionMerge})
	if res.ID != pid {
		t.Fatalf("%+v", res)
	}
	var text string
	var from, to int
	var conf float32
	tx.QueryRow(ctx, `SELECT summary, year_from, year_to, confidence FROM cohort WHERE id = $1`, pid).Scan(&text, &from, &to, &conf) //nolint:errcheck
	if text != "Old text of Merged one" || from != 1495 || to != 1498 || conf < 0.96 {
		t.Fatalf("merge: %q %d-%d %v", text, from, to, conf)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_entity WHERE cohort_id = $1`, pid); n != 2 {
		t.Fatalf("entities %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_location WHERE cohort_id = $1`, pid); n != 2 {
		t.Fatalf("locations %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_source WHERE cohort_id = $1`, pid); n != 2 {
		t.Fatalf("sources %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort WHERE id = $1`, cid); n != 0 {
		t.Fatal("the candidate must be removed")
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM connection WHERE to_cohort_id = $1`, pid); n != 1 {
		t.Fatalf("connections %d", n)
	}
	// every place of the merged cohort has its time buckets
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1 AND decade = 1490`, pid); n != 2 {
		t.Fatalf("buckets %d", n)
	}

	// replace: the text, years and links are the candidate's; id, status and connection stay
	pid, cid = mk("Replaced one")
	res = do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionReplace})
	if res.ID != pid {
		t.Fatalf("%+v", res)
	}
	var st string
	tx.QueryRow(ctx, `SELECT summary, year_from, year_to, status::text FROM cohort WHERE id = $1`, pid).Scan(&text, &from, &to, &st) //nolint:errcheck
	if text != "New text of Replaced one" || from != 1496 || to != 1499 || st != bus.StatusPublished {
		t.Fatalf("replace: %q %d-%d %s", text, from, to, st)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_entity WHERE cohort_id = $1 AND entity_id = $2`, pid, ent2); n != 1 {
		t.Fatal("the candidate's entity is missing")
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_entity WHERE cohort_id = $1 AND entity_id = $2`, pid, ent); n != 0 {
		t.Fatal("the old entity must be replaced")
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_location WHERE cohort_id = $1`, pid); n != 1 {
		t.Fatalf("locations %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM connection WHERE to_cohort_id = $1`, pid); n != 1 {
		t.Fatalf("connections %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort_decade WHERE cohort_id = $1 AND decade = 1490`, pid); n != 1 {
		t.Fatalf("buckets %d", n)
	}
	if n := count(t, tx, ctx, `SELECT count(*) FROM outbox WHERE topic = 'cohort.published' AND payload->'payload'->>'status' = 'deleted'`); n < 2 {
		t.Fatalf("the removal of the candidate must be announced: %d", n)
	}
	// settling it again finds nothing
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionReplace}); code != bus.ResultCodeNotFound {
		t.Fatal(code)
	}
}

func TestDBDeletingTheExistingCohortMakesTheCandidateOrdinary(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	pub := newCohort(ent, loc)
	pub.Status = bus.StatusPublished
	pid := do(t, s, tx, ctx, bus.TypeCohortUpsert, pub).ID
	cid := do(t, s, tx, ctx, bus.TypeCohortUpsert, newCohort(ent, loc)).ID
	do(t, s, tx, ctx, bus.TypeCohortDelete, bus.RowDelete{ID: pid, EditedBy: "alice"})
	if n := count(t, tx, ctx, `SELECT count(*) FROM cohort WHERE id = $1 AND duplicate_of IS NULL`, cid); n != 1 {
		t.Fatal("the candidate must stay, no longer marked")
	}
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: cid, Decision: bus.DecisionApprove})
}
