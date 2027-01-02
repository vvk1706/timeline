package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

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
	conns    []bus.ConnectionView
	snaps    []bus.SnapshotView
	queries  int
	commands []bus.Envelope
	jobs     []bus.Envelope
	chats    []bus.Envelope
	convRows []bus.ConversationMessageView
	failNext bool
	failChat bool
}

func (f *fakeBus) Publish(_ context.Context, topic, key string, env bus.Envelope) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch topic {
	case bus.TopicJobsManual:
		f.jobs = append(f.jobs, env)
		return nil
	case bus.TopicChatMessages:
		if f.failChat {
			return errors.New("kafka down")
		}
		f.chats = append(f.chats, env)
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
		case bus.KindConversation:
			rows = f.convRows
		case bus.KindSnapshots:
			rows = f.snaps
		case bus.KindConnectionsAll:
			rows = f.conns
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
			{ID: 10, Title: "Again", Category: "art", Status: "needs_review", Confidence: 0.9, Generated: true, DuplicateOf: 1},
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
	if len(got) != 4 || got[0].ID != 10 || got[3].ID != 7 { // newest first, like the mock
		t.Fatalf("%+v", got)
	}
	want := map[int]string{7: "approved", 8: "pending", 9: "rejected", 10: "pending"}
	for _, c := range got {
		if c.Status != want[c.ID] {
			t.Errorf("%d: %s", c.ID, c.Status)
		}
		if wantDup := map[int]int{10: 1}[c.ID]; c.DuplicateOf != wantDup {
			t.Errorf("%d repeats %d, want %d", c.ID, c.DuplicateOf, wantDup)
		}
	}
}

func TestResolveDuplicateSendsReplaceOrMerge(t *testing.T) {
	b, f := newBackend()
	if err := b.ResolveDuplicate(10, true); err != nil {
		t.Fatal(err)
	}
	if err := b.ResolveDuplicate(10, false); err != nil {
		t.Fatal(err)
	}
	var r bus.ReviewDecide
	_ = f.commands[0].Decode(&r)
	if f.commands[0].Type != bus.TypeReviewDecide || r.Target != bus.TargetCohort || r.ID != 10 || r.Decision != bus.DecisionReplace {
		t.Fatalf("%+v", r)
	}
	_ = f.commands[1].Decode(&r)
	if r.Decision != bus.DecisionMerge {
		t.Fatalf("%+v", r)
	}
	f.failNext = true
	if err := b.ResolveDuplicate(10, true); err == nil {
		t.Fatal("a refusal must come back as an error")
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

const testConv = "11111111-2222-4333-8444-555555555555"

func TestSayPublishesAChatMessageForTheConcierge(t *testing.T) {
	b, f := newBackend()
	b.Say(testConv, "alice", "   ")
	if len(f.chats) != 0 || len(b.Chat(testConv)) != 1 {
		t.Fatal("blank text must do nothing")
	}
	b.Say(testConv, "alice", "Silk Road trade")
	if len(f.chats) != 1 || len(f.jobs) != 0 {
		t.Fatalf("%d chat messages, %d jobs: web must not create jobs", len(f.chats), len(f.jobs))
	}
	var m bus.ChatMessage
	_ = f.chats[0].Decode(&m)
	if f.chats[0].Type != bus.TypeChatMessage || m.ConversationID != testConv || m.SenderKind != bus.SenderUser ||
		m.Sender != "alice" || m.Kind != bus.ChatMessageKind || m.Content != "Silk Road trade" {
		t.Fatalf("%+v %+v", f.chats[0], m)
	}
	// Until the store reports the message, the person still sees it.
	chat := b.Chat(testConv)
	if len(chat) != 2 || chat[1].From != "user" || chat[1].Text != "Silk Road trade" {
		t.Fatalf("%+v", chat)
	}
	// Another browser's conversation does not see it.
	if len(b.Chat("22222222-2222-4333-8444-555555555555")) != 1 {
		t.Fatal("conversations must be separate")
	}
}

func TestChatShowsTheStoredConversation(t *testing.T) {
	b, f := newBackend()
	b.Say(testConv, "alice", "hello")
	id := f.chats[0].MessageID
	at := time.Now().UTC()
	f.convRows = []bus.ConversationMessageView{
		{MessageID: id, At: at, SenderKind: bus.SenderUser, Sender: "alice", Kind: bus.ChatMessageKind, Content: "hello"},
		{MessageID: bus.NewUUID(), At: at, SenderKind: bus.SenderAgent, Sender: "concierge", Kind: bus.ChatLLMCall, Content: "answering", Model: "m", PromptTokens: 10, CompletionTokens: 5, LatencyMS: 300},
		{MessageID: bus.NewUUID(), At: at, SenderKind: bus.SenderAgent, Sender: "concierge", Recipient: "researcher", Kind: bus.ChatHandoff, Content: "Research x", JobID: "j"},
		{MessageID: bus.NewUUID(), At: at, SenderKind: bus.SenderAgent, Sender: "concierge", Kind: bus.ChatMessageKind, Content: "Hi!"},
	}
	chat := b.Chat(testConv)
	if len(chat) != 5 { // greeting + 4 stored; the pending copy is not shown twice
		t.Fatalf("%d: %+v", len(chat), chat)
	}
	call, hand, say := chat[2], chat[3], chat[4]
	if call.Kind != "llm_call" || call.Agent != "concierge" || call.Model != "m" || call.Tokens != 15 || call.LatencyMS != 300 {
		t.Fatalf("%+v", call)
	}
	if hand.Kind != "handoff" || hand.To != "researcher" || hand.JobID != "j" || say.Agent != "concierge" || say.Text != "Hi!" {
		t.Fatalf("%+v %+v", hand, say)
	}
	if again := b.Chat(testConv); len(again) != 5 {
		t.Fatalf("a stored message must stay shown once: %d", len(again))
	}
}

func TestSayReportsAMessageThatCouldNotBeSent(t *testing.T) {
	b, f := newBackend()
	f.failChat = true
	b.Say(testConv, "alice", "hello")
	chat := b.Chat(testConv)
	if len(chat) != 2 || chat[1].Kind != "error" || chat[1].Text == "" {
		t.Fatalf("%+v", chat)
	}
	for _, m := range chat {
		if m.From == "user" {
			t.Fatal("an unsent message must not be shown as sent")
		}
	}
	if len(b.Chat(testConv)) != 1 {
		t.Fatal("the note is shown once")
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

func TestCompleteDialogSendsTheCommandAndDropsPendingMessages(t *testing.T) {
	b, f := newBackend()
	b.Say(testConv, "alice", "hello")
	if err := b.CompleteDialog(testConv, "alice"); err != nil {
		t.Fatal(err)
	}
	var c bus.ConversationComplete
	_ = f.commands[0].Decode(&c)
	if f.commands[0].Type != bus.TypeConversationDone || c.ConversationID != testConv || c.CompletedBy != "alice" {
		t.Fatalf("%+v %+v", f.commands[0], c)
	}
	if len(b.Chat(testConv)) != 1 {
		t.Fatal("pending messages of the completed dialog must not stay")
	}
	f.failNext = true
	if err := b.CompleteDialog(testConv, "alice"); err == nil {
		t.Fatal("a refused completion must be an error")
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

func TestConnectionCandidatesAreReadReviewedAndSearched(t *testing.T) {
	b, f := newBackend()
	f.conns = []bus.ConnectionView{
		{ID: 3, FromCohortID: 1, ToCohortID: 2, Category: "cause", Direction: "forward", Status: "needs_review", Confidence: 0.7, Generated: true},
		{ID: 4, FromCohortID: 2, ToCohortID: 1, Category: "response", Status: "published"},
	}
	all := b.AllConnections()
	if len(all) != 2 || all[0].Status != "needs_review" || !all[0].Generated || all[0].Confidence != 0.7 || all[0].From != 1 {
		t.Fatalf("%+v", all)
	}

	if err := b.ReviewConnection(3, true); err != nil {
		t.Fatal(err)
	}
	if err := b.ReviewConnection(3, false); err != nil {
		t.Fatal(err)
	}
	var r bus.ReviewDecide
	_ = f.commands[0].Decode(&r)
	if r.Target != bus.TargetConnection || r.ID != 3 || r.Decision != bus.DecisionApprove {
		t.Fatalf("%+v", r)
	}
	_ = f.commands[1].Decode(&r)
	if r.Decision != bus.DecisionReject {
		t.Fatalf("%+v", r)
	}
	before := f.queries
	b.AllConnections()
	if f.queries != before+1 {
		t.Fatal("a decision must clear the connections cache")
	}
	f.failNext = true
	if err := b.ReviewConnection(3, true); err == nil {
		t.Fatal("a refusal of the store must reach the page")
	}
	f.failNext = false

	if err := b.FindConnections(testConv, "alice", []int{1, 2}, false); err != nil {
		t.Fatal(err)
	}
	if len(f.jobs) != 1 || len(f.chats) != 1 {
		t.Fatalf("%d jobs %d chats", len(f.jobs), len(f.chats))
	}
	var jr bus.JobRequested
	_ = f.jobs[0].Decode(&jr)
	var p bus.ConnectionParams
	_ = json.Unmarshal(jr.Params, &p)
	if jr.Type != bus.JobBuildConnections || p.All || len(p.CohortIDs) != 2 || p.CohortIDs[1] != 2 || p.ConversationID != testConv || p.RequestedBy != "alice" {
		t.Fatalf("%+v %+v", jr, p)
	}
	var m bus.ChatMessage
	_ = f.chats[0].Decode(&m)
	if m.Kind != bus.ChatHandoff || m.ConversationID != testConv {
		t.Fatalf("%+v", m)
	}
	if err := b.FindConnections(testConv, "alice", nil, true); err != nil {
		t.Fatal(err)
	}
	_ = f.jobs[1].Decode(&jr)
	_ = json.Unmarshal(jr.Params, &p)
	if !p.All {
		t.Fatalf("%+v", p)
	}

	if err := b.SaveConnCategory("alice", model.ConnCategory{Slug: "trade", Name: "Trade", Colour: "#112233", Directed: true}); err != nil {
		t.Fatal(err)
	}
	last := f.commands[len(f.commands)-1]
	var cn bus.ConnCategoryNew
	_ = last.Decode(&cn)
	if last.Type != bus.TypeConnCategoryNew || cn.Slug != "trade" || !cn.IsDirected || cn.Colour != "#112233" {
		t.Fatalf("%+v %+v", last, cn)
	}
}

func TestSnapshotsAreSavedAndRead(t *testing.T) {
	b, f := newBackend()
	f.snaps = []bus.SnapshotView{{ID: 2, Name: "B", Filters: map[string][]string{"f": {"1"}, "cat": {"war"}}, CreatedBy: "alice"}}
	q := model.ParseQuery(map[string][]string{"f": {"1"}, "cat": {"art"}, "from": {"-10"}, "cs": {"x"}})
	if _, err := b.SaveSnapshot("alice", "  My view ", "why", q); err != nil {
		t.Fatal(err)
	}
	var c bus.SnapshotSave
	last := f.commands[len(f.commands)-1]
	if last.Type != bus.TypeSnapshotSave {
		t.Fatalf("%s", last.Type)
	}
	_ = last.Decode(&c)
	if c.CreatedBy != "alice" || c.Description != "why" || c.Filters["cat"][0] != "art" || c.Filters["from"][0] != "-10" || len(c.Filters["cs"]) != 0 {
		t.Fatalf("%+v", c)
	}
	got := b.Snapshots()
	if len(got) != 1 || got[0].ID != 2 || got[0].Filters.Get("cat") != "war" || got[0].CreatedBy != "alice" {
		t.Fatalf("%+v", got)
	}
	before := f.queries
	b.Snapshots()
	if f.queries != before {
		t.Fatal("the list is cached")
	}
	if _, err := b.SaveSnapshot("alice", "n", "", q); err != nil {
		t.Fatal(err)
	}
	b.Snapshots()
	if f.queries != before+1 {
		t.Fatal("a save must clear the snapshot cache")
	}
	f.failNext = true
	if _, err := b.SaveSnapshot("alice", "n", "", q); err == nil {
		t.Fatal("a refusal of the store must reach the page")
	}
}
