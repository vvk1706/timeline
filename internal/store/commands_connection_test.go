package store

import (
	"testing"

	"chronomap/internal/bus"
)

// Connection candidates and categories (v0.7): need TEST_DB_URL and roll back.

func TestDBConnectionCategoryNew(t *testing.T) {
	s, tx, ctx := testStore(t)
	r := do(t, s, tx, ctx, bus.TypeConnCategoryNew, bus.ConnCategoryNew{Slug: "trade-route", Name: "Trade route", Description: "Goods moved along it.", Colour: "#112233", IsDirected: true})
	if !r.Created || r.ID == 0 {
		t.Fatalf("%+v", r)
	}
	var desc, colour string
	if err := tx.QueryRow(ctx, `SELECT description, colour FROM connection_category WHERE id = $1`, r.ID).Scan(&desc, &colour); err != nil || desc != "Goods moved along it." || colour != "#112233" {
		t.Fatalf("%v %q %q", err, desc, colour)
	}
	if code := reject(t, s, tx, ctx, bus.TypeConnCategoryNew, bus.ConnCategoryNew{Slug: "trade-route", Name: "Again"}); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
	for _, bad := range []bus.ConnCategoryNew{{Slug: "Bad Slug", Name: "x"}, {Slug: "ok", Name: " "}, {Slug: "ok2", Name: "x", Colour: "red"}} {
		if code := reject(t, s, tx, ctx, bus.TypeConnCategoryNew, bad); code != bus.ResultCodeInvalid {
			t.Fatalf("%+v: %s", bad, code)
		}
	}
}

func TestDBAgentConnectionWaitsForReviewAndIsDecidedByAPerson(t *testing.T) {
	s, tx, ctx := testStore(t)
	ent, loc := seed(t, s, tx, ctx)
	a, b := newCohort(ent, loc), newCohort(ent, loc)
	a.Status, b.Status = bus.StatusPublished, bus.StatusPublished
	b.Title = "The second cohort"
	aid := do(t, s, tx, ctx, bus.TypeCohortUpsert, a).ID
	bid := do(t, s, tx, ctx, bus.TypeCohortUpsert, b).ID

	prop := bus.ConnectionUpsert{FromCohortID: aid, ToCohortID: bid, Direction: bus.DirectionForward, Category: "cause",
		Description: "d", Effect: "e", Status: bus.StatusNeedsReview, Confidence: 0.7, Generated: true}
	r := do(t, s, tx, ctx, bus.TypeConnectionUpsert, prop)
	var st string
	var gen bool
	var conf float64
	tx.QueryRow(ctx, `SELECT status::text, generated, confidence FROM connection WHERE id = $1`, r.ID).Scan(&st, &gen, &conf) //nolint:errcheck
	if st != bus.StatusNeedsReview || !gen || conf < 0.699 || conf > 0.701 {
		t.Fatalf("an agent never publishes: %s %v %v", st, gen, conf)
	}
	if again := do(t, s, tx, ctx, bus.TypeConnectionUpsert, prop); again.ID != r.ID || again.Created {
		t.Fatalf("the same pair and category is one connection: %+v", again)
	}

	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: r.ID, Decision: bus.DecisionApprove})
	tx.QueryRow(ctx, `SELECT status::text FROM connection WHERE id = $1`, r.ID).Scan(&st) //nolint:errcheck
	if st != bus.StatusPublished {
		t.Fatal(st)
	}
	do(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: r.ID, Decision: bus.DecisionReject})
	tx.QueryRow(ctx, `SELECT status::text FROM connection WHERE id = $1`, r.ID).Scan(&st) //nolint:errcheck
	if st != bus.StatusRejected {
		t.Fatal(st)
	}

	// an unpublished end blocks Accept
	c := newCohort(ent, loc)
	c.Title = "Still a candidate"
	cid := do(t, s, tx, ctx, bus.TypeCohortUpsert, c).ID
	prop.ToCohortID = cid
	pending := do(t, s, tx, ctx, bus.TypeConnectionUpsert, prop)
	if code := reject(t, s, tx, ctx, bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: pending.ID, Decision: bus.DecisionApprove}); code != bus.ResultCodeConflict {
		t.Fatal(code)
	}
}
