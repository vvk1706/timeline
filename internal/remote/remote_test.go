package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"

	"chronomap/internal/bus"
	"chronomap/internal/model"
)

// fakeBus plays the store: it answers queries and commands like the real one.
type fakeBus struct {
	mu       sync.Mutex
	req      *bus.Requester
	cohorts  []bus.CohortView
	cats     []bus.CategoryView
	cands    []bus.CohortView
	queries  int
	commands []bus.Envelope
	jobs     []bus.Envelope
	failNext bool
}

func (f *fakeBus) Publish(_ context.Context, topic, key string, env bus.Envelope) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch topic {
	case bus.TopicJobsManual:
		f.jobs = append(f.jobs, env)
		return nil
	case bus.TopicStoreCommands:
		f.commands = append(f.commands, env)
		var rep bus.Envelope
		res := bus.CommandResult{OK: true, Count: 2}
		if f.failNext {
			res = bus.CommandResult{OK: false, Code: bus.ResultCodeInvalid, Error: "rejected"}
		}
		rep, _ = env.Reply("store", bus.TypeCommandResult, res)
		go f.req.Deliver(rep)
	case bus.TopicQueryRequests:
		f.queries++
		var q bus.QueryRun
		_ = env.Decode(&q)
		var rows any
		switch q.Kind {
		case bus.KindCategories:
			rows = f.cats
		case bus.KindCohorts:
			rows = f.cohorts
		case bus.KindCandidates:
			rows = f.cands
		case bus.KindCohort:
			var p bus.IDParams
			_ = json.Unmarshal(q.Params, &p)
			var hit []bus.CohortView
			for _, c := range append(append([]bus.CohortView{}, f.cohorts...), f.cands...) {
				if c.ID == p.ID {
					hit = append(hit, c)
				}
			}
			rows = hit
		}
		items, _ := json.Marshal(rows)
		var arr []json.RawMessage
		_ = json.Unmarshal(items, &arr)
		rep, _ := env.Reply("store", bus.TypeQueryReply, bus.QueryReply{Kind: q.Kind, OK: true, Total: len(arr), Items: items})
		go f.req.Deliver(rep)
	}
	return nil
}

func newBackend() (*Backend, *fakeBus) {
	f := &fakeBus{
		cats:    []bus.CategoryView{{Slug: "art", Name: "Art", Colour: "#7e57c2", Glyph: "book"}, {Slug: "other", Name: "Other", Colour: "#7f7f7f", Glyph: "circle"}},
		cohorts: []bus.CohortView{{ID: 1, Title: "Last Supper", Category: "art", Entity: "Leonardo", Place: "Milan", Lon: 9.19, Lat: 45.46, Year: 1495, Significance: 80, Source: "Wikipedia", Status: "published"}},
		cands: []bus.CohortView{
			{ID: 7, Title: "Old", Category: "art", Status: "published", Confidence: 0.9, Generated: true},
			{ID: 8, Title: "New", Category: "art", Status: "needs_review", Confidence: 0.6, Generated: true},
			{ID: 9, Title: "No", Category: "art", Status: "rejected", Confidence: 0.2, Generated: true},
		},
	}
	f.req = bus.NewRequester(f, "web-test", bus.TopicQueryReplies)
	return New(f, f.req, slog.New(slog.NewTextHandler(io.Discard, nil))), f
}

func TestReadsAreMappedFromQueryReplies(t *testing.T) {
	b, _ := newBackend()
	cats := b.Categories()
	if len(cats) != 2 || cats[0].Slug != "art" || cats[0].Glyph != "book" {
		t.Fatalf("categories %+v", cats)
	}
	cs := b.Cohorts()
	if len(cs) != 1 || cs[0].Title != "Last Supper" || cs[0].Lon != 9.19 || cs[0].Year != 1495 || cs[0].Source != "Wikipedia" {
		t.Fatalf("cohorts %+v", cs)
	}
	if c, ok := b.Cohort(8); !ok || c.Title != "New" {
		t.Fatalf("cohort 8: %+v %v", c, ok)
	}
	if _, ok := b.Cohort(404); ok {
		t.Fatal("unknown id must not be found")
	}
}

func TestCandidatesStatusMappingAndOrder(t *testing.T) {
	b, _ := newBackend()
	got := b.Candidates()
	if len(got) != 3 || got[0].ID != 9 || got[2].ID != 7 { // newest first, like the mock
		t.Fatalf("%+v", got)
	}
	want := map[int]string{7: "approved", 8: "pending", 9: "rejected"}
	for _, c := range got {
		if c.Status != want[c.ID] {
			t.Errorf("%d: %s", c.ID, c.Status)
		}
	}
}

func TestReadsAreCachedUntilAnEventInvalidatesThem(t *testing.T) {
	b, f := newBackend()
	b.Cohorts()
	b.Cohorts()
	b.Categories()
	b.Categories()
	if f.queries != 2 {
		t.Fatalf("%d queries for 2 distinct reads", f.queries)
	}
	b.invalidateCohorts() // what a cohort.published event does
	b.Cohorts()
	b.Categories() // categories are not affected
	if f.queries != 3 {
		t.Fatalf("%d queries after invalidation", f.queries)
	}
}

func TestFailedFetchKeepsTheLastGoodValue(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var c cache[[]int]
	if got := c.get(0, log, "x", func() ([]int, error) { return []int{1}, nil }); len(got) != 1 {
		t.Fatalf("first fetch: %v", got)
	}
	// the store goes away: the page must still render the old data
	got := c.get(0, log, "x", func() ([]int, error) { return nil, errors.New("timeout") })
	if len(got) != 1 {
		t.Fatalf("value lost: %v", got)
	}
}

func TestReviewSendsCommandsAndInvalidates(t *testing.T) {
	b, f := newBackend()
	b.Cohorts()
	b.Review(8, true)
	b.Review(9, false)
	n := b.ApproveAbove(0.8)
	if n != 2 {
		t.Fatalf("approved %d", n)
	}
	if len(f.commands) != 3 {
		t.Fatalf("%d commands", len(f.commands))
	}
	var r bus.ReviewDecide
	_ = f.commands[0].Decode(&r)
	if f.commands[0].Type != bus.TypeReviewDecide || r.Target != bus.TargetCohort || r.ID != 8 || r.Decision != bus.DecisionApprove {
		t.Fatalf("%+v %+v", f.commands[0], r)
	}
	_ = f.commands[1].Decode(&r)
	if r.Decision != bus.DecisionReject {
		t.Fatalf("%+v", r)
	}
	_ = f.commands[2].Decode(&r)
	if r.Target != bus.TargetCohortsAbove || r.MinConfidence == nil || *r.MinConfidence != 0.8 {
		t.Fatalf("%+v", r)
	}
	before := f.queries
	b.Cohorts() // a decision clears the cache, so the next read asks again
	if f.queries != before+1 {
		t.Fatal("cache not cleared by a decision")
	}
}

func TestRejectedReviewCountsZero(t *testing.T) {
	b, f := newBackend()
	f.failNext = true
	if n := b.ApproveAbove(0.5); n != 0 {
		t.Fatalf("%d", n)
	}
}

func TestSayPublishesAJobAndAnswersHonestly(t *testing.T) {
	b, f := newBackend()
	b.Say("   ")
	if len(f.jobs) != 0 || len(b.Chat()) != 1 {
		t.Fatal("blank text must do nothing")
	}
	b.Say("Silk Road trade")
	if len(f.jobs) != 1 {
		t.Fatalf("%d jobs", len(f.jobs))
	}
	j := f.jobs[0]
	var jr bus.JobRequested
	_ = j.Decode(&jr)
	if j.Type != bus.TypeJobRequested || j.JobID == "" || jr.Origin != "manual" || jr.Type != "research_topic" ||
		string(jr.Params) != `{"topic":"Silk Road trade"}` {
		t.Fatalf("%+v %+v", j, jr)
	}
	chat := b.Chat()
	if len(chat) != 3 || chat[1].From != "user" || chat[2].From != "agent" {
		t.Fatalf("%+v", chat)
	}
	// no agent exists yet: the dialog must not pretend that results arrived
	if chat[2].Job != 0 {
		t.Fatalf("%+v", chat[2])
	}
}

func TestManualEditsCarryTheEditorAndInvalidate(t *testing.T) {
	b, f := newBackend()
	b.Cohorts()
	sig := 7
	if _, err := b.SaveCohort("alice", model.Cohort{Title: "T", Summary: "S", Category: "art", Year: -44, Significance: sig,
		Source: "https://e.org", Entities: []model.Ref{{ID: 3}}, Locations: []model.Ref{{ID: 4, Role: "where"}}}); err != nil {
		t.Fatal(err)
	}
	var c bus.CohortUpsert
	_ = f.commands[0].Decode(&c)
	if f.commands[0].Type != bus.TypeCohortUpsert || c.EditedBy != "alice" || c.YearFrom != -44 || c.YearTo != -44 ||
		len(c.Entities) != 1 || c.Entities[0].ID != 3 || len(c.Sources) != 1 || c.Generated || c.ID != 0 {
		t.Fatalf("%+v", c)
	}
	if _, err := b.SaveEntity("alice", model.Entity{ID: 5, Kind: "person", Name: "N"}); err != nil {
		t.Fatal(err)
	}
	var e bus.EntityUpsert
	_ = f.commands[1].Decode(&e)
	if e.ID != 5 || e.EditedBy != "alice" || e.Description == nil {
		t.Fatalf("%+v", e)
	}
	lon, lat := 1.5, 2.5
	if _, err := b.SaveLocation("alice", model.Location{Kind: "city", Name: "L", Lon: lon, Lat: lat, HasGeo: true}); err != nil {
		t.Fatal(err)
	}
	var l bus.LocationUpsert
	_ = f.commands[2].Decode(&l)
	if l.EditedBy != "alice" || l.Lon == nil || *l.Lon != lon || *l.Lat != lat {
		t.Fatalf("%+v", l)
	}
	if _, err := b.SaveConnection("alice", model.Connection{From: 1, To: 2, Direction: "forward", Category: "cause", Description: "d", Effect: "e", EffectReverse: "x"}); err != nil {
		t.Fatal(err)
	}
	var k bus.ConnectionUpsert
	_ = f.commands[3].Decode(&k)
	if k.EditedBy != "alice" || k.FromCohortID != 1 || k.ToCohortID != 2 || k.EffectReverse != nil {
		t.Fatalf("effect_reverse must be sent for two-way links only: %+v", k)
	}
	before := f.queries
	b.Cohorts() // a save clears the caches, so the next read asks again
	if f.queries != before+1 {
		t.Fatal("cache not cleared by a manual edit")
	}
}

func TestManualDeleteSendsRowDeleteAndReturnsTheStoresWords(t *testing.T) {
	b, f := newBackend()
	if err := b.Delete("alice", "cohort", 9, true); err != nil {
		t.Fatal(err)
	}
	var d bus.RowDelete
	_ = f.commands[0].Decode(&d)
	if f.commands[0].Type != bus.TypeCohortDelete || d.ID != 9 || d.EditedBy != "alice" || !d.WithConnections {
		t.Fatalf("%+v %+v", f.commands[0], d)
	}
	for target, typ := range map[string]string{"entity": bus.TypeEntityDelete, "location": bus.TypeLocationDelete, "connection": bus.TypeConnectionDelete} {
		if err := b.Delete("alice", target, 1, false); err != nil {
			t.Fatal(err)
		}
		if got := f.commands[len(f.commands)-1].Type; got != typ {
			t.Errorf("%s -> %s", target, got)
		}
	}
	if err := b.Delete("alice", "bogus", 1, false); err == nil {
		t.Fatal("unknown kind must fail")
	}
	f.failNext = true
	err := b.Delete("alice", "entity", 1, false)
	if err == nil || err.Error() != "rejected" {
		t.Fatalf("the store's own text must come back: %v", err)
	}
}
