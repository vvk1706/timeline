package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/llm"
)

// fakeLLM answers from a queue and records what it was asked.
type fakeLLM struct {
	mu    sync.Mutex
	texts []string
	err   error
	reqs  []llm.Request
}

func (f *fakeLLM) Model() string { return "fake-model" }
func (f *fakeLLM) Generate(_ context.Context, r llm.Request) (llm.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	if f.err != nil {
		return llm.Response{}, f.err
	}
	t := f.texts[0]
	if len(f.texts) > 1 {
		f.texts = f.texts[1:]
	}
	return llm.Response{Text: t, Model: "fake-model", PromptTokens: 11, CompletionTokens: 7, Latency: 250 * time.Millisecond}, nil
}

// rig is a fake bus: it records every publication and plays the store.
type rig struct {
	mu       sync.Mutex
	pubs     []pub
	req      *bus.Requester
	ents     []bus.EntityView
	locs     []bus.LocationView
	cats     []bus.CategoryView
	history  []bus.ConversationMessageView
	cohorts  []bus.CohortView
	connCats []bus.ConnectionCategoryView
	conns    []bus.ConnectionView
	commands []pub
	nextID   int64
	refuse   string // command type the store refuses as invalid
	down     bool   // the store does not answer: commands fail
	dupTitle string // a cohort.upsert with this title joins a candidate that already waits (Duplicate)
	repTitle string // a cohort.upsert with this title repeats cohort 7 in the database (DuplicateOf)
}

type pub struct {
	topic, key string
	env        bus.Envelope
}

func (r *rig) Publish(_ context.Context, topic, key string, env bus.Envelope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pubs = append(r.pubs, pub{topic, key, env})
	switch topic {
	case bus.TopicStoreCommands:
		r.commands = append(r.commands, pub{topic, key, env})
		if r.down {
			return errors.New("store unreachable")
		}
		res := bus.CommandResult{OK: true, Created: true}
		if env.Type == r.refuse {
			res = bus.CommandResult{OK: false, Code: bus.ResultCodeInvalid, Error: "refused"}
		} else {
			r.nextID++
			res.ID = r.nextID + 100
			if env.Type == bus.TypeCohortUpsert {
				var cu bus.CohortUpsert
				_ = env.Decode(&cu)
				if r.dupTitle != "" && cu.Title == r.dupTitle {
					res.Created, res.Duplicate = false, true
				}
				if r.repTitle != "" && cu.Title == r.repTitle {
					res.DuplicateOf = 7
				}
			}
		}
		rep, _ := env.Reply("store", bus.TypeCommandResult, res)
		go r.req.Deliver(rep)
	case bus.TopicQueryRequests:
		var q bus.QueryRun
		_ = env.Decode(&q)
		var rows any
		switch q.Kind {
		case bus.KindEntities:
			rows = r.ents
		case bus.KindLocations:
			rows = r.locs
		case bus.KindCategories:
			rows = r.cats
		case bus.KindConversation:
			rows = r.history
		case bus.KindCohorts:
			rows = r.cohorts
		case bus.KindConnCats:
			rows = r.connCats
		case bus.KindConnectionsAll:
			rows = r.conns
		}
		items, _ := json.Marshal(rows)
		rep, _ := env.Reply("store", bus.TypeQueryReply, bus.QueryReply{Kind: q.Kind, OK: true, Items: items})
		go r.req.Deliver(rep)
	}
	return nil
}

func (r *rig) on(topic string) []pub {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []pub
	for _, p := range r.pubs {
		if p.topic == topic {
			out = append(out, p)
		}
	}
	return out
}

func (r *rig) chat(t *testing.T) []bus.ChatMessage {
	t.Helper()
	var out []bus.ChatMessage
	for _, p := range r.on(bus.TopicChatMessages) {
		var m bus.ChatMessage
		if err := p.env.Decode(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func newRig(l llm.Client) (*rig, *Env) {
	r := &rig{}
	r.req = bus.NewRequester(r, "agents-test", bus.TopicQueryReplies)
	e := &Env{Pub: r, Req: r.req, LLM: l, Instance: "test", StoreTimeout: time.Second,
		Log: NewLog(nil, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))}
	return r, e
}

func userMsg(t *testing.T, conv, text string) bus.Envelope {
	t.Helper()
	env, err := bus.NewEnvelope("web", bus.TypeChatMessage, bus.ChatMessage{
		ConversationID: conv, SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatMessageKind, Content: text})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

const conv = "11111111-2222-4333-8444-555555555555"

func TestConciergeRepliesAndLogsTheLLMCall(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"action":"reply","reply":"Rome fell in 476 CE."}`}}
	r, e := newRig(l)
	in := userMsg(t, conv, "When did Rome fall?")
	if err := (&concierge{e}).handle(context.Background(), bus.TopicChatMessages, in); err != nil {
		t.Fatal(err)
	}
	msgs := r.chat(t)
	if len(msgs) != 2 || msgs[0].Kind != bus.ChatLLMCall || msgs[1].Kind != bus.ChatMessageKind || msgs[1].Content != "Rome fell in 476 CE." {
		t.Fatalf("%+v", msgs)
	}
	if m := msgs[0]; m.Model != "fake-model" || m.PromptTokens != 11 || m.CompletionTokens != 7 || m.LatencyMS != 250 || m.Sender != Concierge || m.SenderKind != bus.SenderAgent {
		t.Fatalf("llm call %+v", m)
	}
	if len(r.on(bus.TopicJobsManual)) != 0 {
		t.Fatal("a question must not start a job")
	}
	// The user's text is only ever in Messages, never in the system prompt.
	if strings.Contains(l.reqs[0].System, "Rome") || l.reqs[0].Messages[len(l.reqs[0].Messages)-1].Text != "When did Rome fall?" {
		t.Fatalf("%+v", l.reqs[0])
	}
}

func TestConciergeHandsResearchToTheResearcher(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"action":"research","reply":"On it.","topic":"Silk Road trade"}`}}
	r, e := newRig(l)
	in := userMsg(t, conv, "please research the Silk Road")
	if err := (&concierge{e}).handle(context.Background(), bus.TopicChatMessages, in); err != nil {
		t.Fatal(err)
	}
	jobs := r.on(bus.TopicJobsManual)
	if len(jobs) != 1 {
		t.Fatalf("jobs %d", len(jobs))
	}
	var jr bus.JobRequested
	_ = jobs[0].env.Decode(&jr)
	var p bus.ResearchParams
	_ = json.Unmarshal(jr.Params, &p)
	if jr.Type != bus.JobResearchTopic || p.Topic != "Silk Road trade" || p.Message != "please research the Silk Road" || p.ConversationID != conv || p.RequestedBy != "me" || jobs[0].env.JobID == "" {
		t.Fatalf("%+v %+v", jr, p)
	}
	var handoff *bus.ChatMessage
	for _, m := range r.chat(t) {
		if m.Kind == bus.ChatHandoff {
			m := m
			handoff = &m
		}
	}
	if handoff == nil || handoff.Recipient != Researcher || handoff.JobID != jobs[0].env.JobID {
		t.Fatalf("handoff %+v", handoff)
	}
	// The same user message again gives the same job id and the same chat ids.
	r2, e2 := newRig(&fakeLLM{texts: []string{`{"action":"research","reply":"On it.","topic":"Silk Road trade"}`}})
	_ = (&concierge{e2}).handle(context.Background(), bus.TopicChatMessages, in)
	if r2.on(bus.TopicJobsManual)[0].env.MessageID != jobs[0].env.MessageID {
		t.Fatal("job id must derive from the message")
	}
	if r2.on(bus.TopicChatMessages)[0].env.MessageID != r.on(bus.TopicChatMessages)[0].env.MessageID {
		t.Fatal("reply ids must derive from the message")
	}
}

func TestConciergeHandsConnectionsToTheConnector(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"action":"connect","reply":"Looking for connections."}`}}
	r, e := newRig(l)
	in := userMsg(t, conv, "please find connections between events")
	if err := (&concierge{e}).handle(context.Background(), bus.TopicChatMessages, in); err != nil {
		t.Fatal(err)
	}
	jobs := r.on(bus.TopicJobsManual)
	if len(jobs) != 1 {
		t.Fatalf("jobs %d", len(jobs))
	}
	var jr bus.JobRequested
	_ = jobs[0].env.Decode(&jr)
	var p bus.ConnectionParams
	_ = json.Unmarshal(jr.Params, &p)
	if jr.Type != bus.JobBuildConnections || !p.All || p.ConversationID != conv || p.RequestedBy != "me" || jobs[0].env.JobID == "" {
		t.Fatalf("%+v %+v", jr, p)
	}
	var handoff *bus.ChatMessage
	for _, m := range r.chat(t) {
		if m.Kind == bus.ChatHandoff {
			m := m
			handoff = &m
		}
	}
	if handoff == nil || handoff.Recipient != Connector || handoff.JobID != jobs[0].env.JobID {
		t.Fatalf("handoff %+v", handoff)
	}
}

func TestConciergeIgnoresOtherMessages(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"action":"reply","reply":"x"}`}}
	r, e := newRig(l)
	c := &concierge{e}
	agent, _ := bus.NewEnvelope("researcher", bus.TypeChatMessage, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderAgent, Sender: Researcher, Kind: bus.ChatMessageKind, Content: "hi"})
	handoff, _ := bus.NewEnvelope("web", bus.TypeChatMessage, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatHandoff, Content: "x"})
	empty := userMsg(t, conv, "   ")
	old := userMsg(t, conv, "old question")
	old.CreatedAt = time.Now().Add(-time.Hour)
	for _, in := range []bus.Envelope{agent, handoff, empty, old} {
		if err := c.handle(context.Background(), bus.TopicChatMessages, in); err != nil {
			t.Fatal(err)
		}
	}
	if len(l.reqs) != 0 || len(r.pubs) != 0 {
		t.Fatalf("llm calls %d, publications %d", len(l.reqs), len(r.pubs))
	}
}

func TestConciergeTellsThePersonWhenTheLLMIsNotConfigured(t *testing.T) {
	r, e := newRig(&fakeLLM{err: llm.ErrNotConfigured})
	if err := (&concierge{e}).handle(context.Background(), bus.TopicChatMessages, userMsg(t, conv, "hello")); err != nil {
		t.Fatal(err)
	}
	msgs := r.chat(t)
	if len(msgs) != 1 || msgs[0].Kind != bus.ChatError || !strings.Contains(msgs[0].Content, "no LLM API key") {
		t.Fatalf("%+v", msgs)
	}
}

func TestConciergeUsesEarlierTurnsAsContext(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"action":"reply","reply":"ok"}`}}
	r, e := newRig(l)
	in := userMsg(t, conv, "and then?")
	r.history = []bus.ConversationMessageView{
		{MessageID: bus.NewUUID(), SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatMessageKind, Content: "Tell me about Cleopatra"},
		{MessageID: bus.NewUUID(), SenderKind: bus.SenderAgent, Sender: Concierge, Kind: bus.ChatLLMCall, Content: "answering"},
		{MessageID: bus.NewUUID(), SenderKind: bus.SenderAgent, Sender: Concierge, Kind: bus.ChatMessageKind, Content: "She was the last pharaoh."},
		{MessageID: in.MessageID, SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatMessageKind, Content: "and then?"},
		{MessageID: bus.NewUUID(), SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatMessageKind, Content: "a later message"},
	}
	if err := (&concierge{e}).handle(context.Background(), bus.TopicChatMessages, in); err != nil {
		t.Fatal(err)
	}
	got := l.reqs[0].Messages
	if len(got) != 3 || got[0].Role != "user" || got[1].Role != "model" || !strings.Contains(got[1].Text, "pharaoh") || got[2].Text != "and then?" {
		t.Fatalf("%+v", got)
	}
}

// longSummary is a summary of n words.
func longSummary(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }

var researchAnswer = `{"candidates":[
 {"title":"Fall of Constantinople","summary":"` + longSummary(100) + `","category":"war","entity_name":"Ottoman Empire","entity_kind":"empire","place_name":"Constantinople","place_kind":"city","lat":41.0,"lon":28.98,"year_from":1453,"year_to":1453,"month_from":5,"day_from":29,"confidence":0.95,"source_title":"Fall of Constantinople"},
 {"title":"No place","summary":"` + longSummary(120) + `","category":"war","entity_name":"Someone","place_name":"","year_from":1000,"year_to":1000,"confidence":0.9},
 {"title":"Backwards","summary":"` + longSummary(120) + `","category":"war","entity_name":"A","place_name":"B","year_from":1000,"year_to":900,"confidence":0.9},
 {"title":"Too short","summary":"` + longSummary(99) + `","category":"war","entity_name":"A","place_name":"B","year_from":1000,"year_to":1000,"confidence":0.9},
 {"title":"Old day","summary":"` + longSummary(150) + `","category":"war","entity_name":"A","place_name":"B","year_from":-4000,"year_to":-4000,"month_from":3,"day_from":4,"confidence":0.6,"entity_kind":"bogus"}
]}`

func jobEnv(t *testing.T, p bus.ResearchParams) bus.Envelope {
	t.Helper()
	params, _ := json.Marshal(p)
	env, err := bus.NewEnvelope("concierge", bus.TypeJobRequested, bus.JobRequested{Type: bus.JobResearchTopic, Params: params, Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	env.JobID = env.MessageID
	return env
}

func TestResearcherPublishesNamesNotIds(t *testing.T) {
	l := &fakeLLM{texts: []string{researchAnswer}}
	r, e := newRig(l)
	r.cats = []bus.CategoryView{{Slug: "war"}, {Slug: "other"}}
	in := jobEnv(t, bus.ResearchParams{Topic: "Ottoman conquest", Message: "Исследуй завоевание", ConversationID: conv, RequestedBy: "me"})
	if err := (&researcher{e}).handle(context.Background(), bus.TopicJobsManual, in); err != nil {
		t.Fatal(err)
	}
	cs := r.on(bus.TopicCohortCandidates)
	if len(cs) != 1 || cs[0].key != in.JobID {
		t.Fatalf("%d candidate messages", len(cs))
	}
	var got bus.CohortCandidates
	_ = cs[0].env.Decode(&got)
	if got.JobID != in.JobID || got.ConversationID != conv || got.Model != "fake-model" || len(got.Candidates) != 2 {
		t.Fatalf("%+v", got)
	}
	c0, c1 := got.Candidates[0], got.Candidates[1]
	if c0.Entity.Name != "Ottoman Empire" || c0.Place.Name != "Constantinople" || c0.Place.Lat == nil || c0.YearFrom != 1453 {
		t.Fatalf("%+v", c0)
	}
	if c1.MonthFrom != nil || c1.DayFrom != nil || c1.Entity.Kind != "other" {
		t.Fatalf("month and day before 3000 BCE must go, unknown kind becomes other: %+v", c1)
	}
	if !strings.Contains(l.reqs[0].System, "war, other") || strings.Contains(l.reqs[0].System, "Ottoman conquest") || !strings.Contains(l.reqs[0].Messages[0].Text, "Ottoman conquest") {
		t.Fatalf("prompt layout: %+v", l.reqs[0])
	}
	// the language of the person is in the request, and the 100-word rule is in the prompt
	if !strings.Contains(l.reqs[0].Messages[0].Text, "Исследуй завоевание") || !strings.Contains(l.reqs[0].System, "language of the person's message") ||
		!strings.Contains(l.reqs[0].System, "at least 120 words") {
		t.Fatalf("language or length missing from the prompt: %+v", l.reqs[0])
	}
	var kinds []string
	for _, m := range r.chat(t) {
		kinds = append(kinds, m.Kind)
	}
	if strings.Join(kinds, ",") != "llm_call,handoff" {
		t.Fatalf("kinds %v", kinds)
	}
	if n := len(r.on(bus.TopicJobEvents)); n != 1 {
		t.Fatalf("job events %d", n)
	}
}

func TestResearcherFailuresReachThePerson(t *testing.T) {
	for name, tc := range map[string]struct {
		l    *fakeLLM
		want string
	}{
		"no key":    {&fakeLLM{err: llm.ErrNotConfigured}, "no LLM API key"},
		"not json":  {&fakeLLM{texts: []string{"sorry"}}, "could not read"},
		"nothing":   {&fakeLLM{texts: []string{`{"candidates":[]}`}}, "no facts"},
		"all bad":   {&fakeLLM{texts: []string{`{"candidates":[{"title":"x"}]}`}}, "no facts"},
		"provider":  {&fakeLLM{err: errors.New("gemini: HTTP 500")}, "did not answer"},
		"over cap":  {&fakeLLM{err: llm.ErrBudget}, "budget"},
		"bad topic": {&fakeLLM{}, "empty"},
	} {
		t.Run(name, func(t *testing.T) {
			r, e := newRig(tc.l)
			p := bus.ResearchParams{Topic: "x", ConversationID: conv}
			if name == "bad topic" {
				p.Topic = " "
			}
			if err := (&researcher{e}).handle(context.Background(), bus.TopicJobsManual, jobEnv(t, p)); err != nil {
				t.Fatal(err)
			}
			if len(r.on(bus.TopicCohortCandidates)) != 0 {
				t.Fatal("no candidates expected")
			}
			var errMsg string
			for _, m := range r.chat(t) {
				if m.Kind == bus.ChatError {
					errMsg = m.Content
				}
			}
			if !strings.Contains(errMsg, tc.want) {
				t.Fatalf("error message %q, want %q", errMsg, tc.want)
			}
			ev := r.on(bus.TopicJobEvents)
			var last bus.JobEvent
			_ = ev[len(ev)-1].env.Decode(&last)
			if last.Status != "failed" {
				t.Fatalf("job must finish as failed: %+v", last)
			}
		})
	}
}

func TestResearcherSkipsOtherJobTypes(t *testing.T) {
	l := &fakeLLM{}
	r, e := newRig(l)
	env, _ := bus.NewEnvelope("x", bus.TypeJobRequested, bus.JobRequested{Type: "fetch_doc", Origin: "manual"})
	if err := (&researcher{e}).handle(context.Background(), bus.TopicJobsManual, env); err != nil || len(r.pubs) != 0 || len(l.reqs) != 0 {
		t.Fatalf("%v %d", err, len(r.pubs))
	}
}

func candidates(t *testing.T) bus.Envelope {
	t.Helper()
	lat, lon := 41.0, 28.98
	env, err := bus.NewEnvelope("researcher", bus.TypeCohortCandidates, bus.CohortCandidates{
		JobID: bus.NewUUID(), ConversationID: conv, Topic: "Ottomans", Model: "fake-model",
		Candidates: []bus.CandidateCohort{
			{Title: "Fall of Constantinople", Summary: "s", Category: "war", Entity: bus.CandidateEntity{Name: "Ottoman Empire", Kind: "empire"},
				Place: bus.CandidatePlace{Name: "Constantinople", Kind: "city", Lat: &lat, Lon: &lon}, YearFrom: 1453, YearTo: 1453, Confidence: 0.9, SourceTitle: "Fall of Constantinople"},
			{Title: "Doubtful", Summary: "s", Category: "war", Entity: bus.CandidateEntity{Name: "ottoman empire"},
				Place: bus.CandidatePlace{Name: "Edirne"}, YearFrom: 1400, YearTo: 1400, Confidence: 0.3},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestResolverFindsOrCreatesRowsAndProposesCohorts(t *testing.T) {
	r, e := newRig(&fakeLLM{})
	r.ents = []bus.EntityView{{ID: 5, Name: "Ottoman Empire"}}
	r.locs = []bus.LocationView{{ID: 6, Name: "Rome"}}
	in := candidates(t)
	if err := (&resolver{e}).handle(context.Background(), bus.TopicCohortCandidates, in); err != nil {
		t.Fatal(err)
	}
	var types []string
	var cohorts []bus.CohortUpsert
	for _, c := range r.commands {
		types = append(types, c.env.Type)
		if c.env.Type == bus.TypeCohortUpsert {
			var cu bus.CohortUpsert
			_ = c.env.Decode(&cu)
			cohorts = append(cohorts, cu)
		}
	}
	// Ottoman Empire exists (case-insensitive) and is reused for both; two places are created.
	want := "location.upsert.v1,cohort.upsert.v1,location.upsert.v1,cohort.upsert.v1"
	if got := strings.Join(types, ","); got != want {
		t.Fatalf("commands %s", got)
	}
	if len(cohorts) != 2 || cohorts[0].Entities[0].ID != 5 || cohorts[1].Entities[0].ID != 5 || cohorts[0].Locations[0].ID == 0 {
		t.Fatalf("%+v", cohorts)
	}
	c := cohorts[0]
	if !c.Generated || c.AutoPublish || c.Status != "" || len(c.Sources) != 1 || !strings.Contains(c.Sources[0].URL, "Fall+of+Constantinople") {
		t.Fatalf("a proposal must wait for review: %+v", c)
	}
	var loc bus.LocationUpsert
	_ = r.commands[0].env.Decode(&loc)
	if loc.Name != "Constantinople" || loc.Lat == nil || loc.Precision != "approximate" {
		t.Fatalf("%+v", loc)
	}
	msgs := r.chat(t)
	if len(msgs) != 1 || msgs[0].Sender != Resolver || !strings.Contains(msgs[0].Content, "1 wait for your review") || !strings.Contains(msgs[0].Content, "1 were set aside") {
		t.Fatalf("%+v", msgs)
	}
	ev := r.on(bus.TopicJobEvents)
	var last bus.JobEvent
	_ = ev[len(ev)-1].env.Decode(&last)
	if last.Status != "done" {
		t.Fatalf("%+v", last)
	}
}

func TestResolverDoesNotCountProposalsThatJoinAWaitingCandidate(t *testing.T) {
	r, e := newRig(&fakeLLM{})
	r.dupTitle = "Fall of Constantinople"
	if err := (&resolver{e}).handle(context.Background(), bus.TopicCohortCandidates, candidates(t)); err != nil {
		t.Fatal(err)
	}
	msgs := r.chat(t)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "0 wait for your review") || !strings.Contains(msgs[0].Content, "1 were already waiting for review") || !strings.Contains(msgs[0].Content, "Fall of Constantinople") {
		t.Fatalf("%+v", msgs)
	}

	r, e = newRig(&fakeLLM{})
	r.dupTitle = "Fall of Constantinople"
	in := candidates(t)
	var c bus.CohortCandidates
	_ = in.Decode(&c)
	c.Candidates = c.Candidates[:1]
	in, _ = bus.NewEnvelope("researcher", bus.TypeCohortCandidates, c)
	if err := (&resolver{e}).handle(context.Background(), bus.TopicCohortCandidates, in); err != nil {
		t.Fatal(err)
	}
	msgs = r.chat(t)
	if len(msgs) != 1 || !strings.HasPrefix(msgs[0].Content, "Nothing new to review") {
		t.Fatalf("%+v", msgs)
	}
}

func TestResolverTellsWhichProposalsRepeatACohortInTheDatabase(t *testing.T) {
	r, e := newRig(&fakeLLM{})
	r.repTitle = "Fall of Constantinople"
	if err := (&resolver{e}).handle(context.Background(), bus.TopicCohortCandidates, candidates(t)); err != nil {
		t.Fatal(err)
	}
	msgs := r.chat(t)
	// a repeat still waits for review, as a candidate with its own choices
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "1 wait for your review") || !strings.Contains(msgs[0].Content, "1 of them already exist in the database") {
		t.Fatalf("%+v", msgs)
	}
}

func TestResolverSkipsRefusedProposalsAndRetriesWhenStoreIsDown(t *testing.T) {
	r, e := newRig(&fakeLLM{})
	r.refuse = bus.TypeCohortUpsert
	if err := (&resolver{e}).handle(context.Background(), bus.TopicCohortCandidates, candidates(t)); err != nil {
		t.Fatalf("a refusal is not a retry: %v", err)
	}
	msgs := r.chat(t)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "None of the 2") {
		t.Fatalf("%+v", msgs)
	}
	ev := r.on(bus.TopicJobEvents)
	var last bus.JobEvent
	_ = ev[len(ev)-1].env.Decode(&last)
	if last.Status != "failed" {
		t.Fatalf("%+v", last)
	}

	r2, e2 := newRig(&fakeLLM{})
	r2.down = true
	if err := (&resolver{e2}).handle(context.Background(), bus.TopicCohortCandidates, candidates(t)); err == nil {
		t.Fatal("an unreachable store must return an error so the message is retried")
	}
}

func TestRosterAndLog(t *testing.T) {
	_, e := newRig(&fakeLLM{})
	all, err := Roster(e, nil)
	if err != nil || len(all) != 4 {
		t.Fatalf("%v %d", err, len(all))
	}
	one, err := Roster(e, []string{" Researcher ", "researcher"})
	if err != nil || len(one) != 1 || one[0].Topic != bus.TopicJobsManual || !one[0].Retry {
		t.Fatalf("%v %+v", err, one)
	}
	if _, err := Roster(e, []string{"nobody"}); err == nil {
		t.Fatal("unknown agent must fail")
	}
	if all[0].Name != Concierge || all[0].Retry {
		t.Fatalf("the concierge shares chat.messages with the store and has no retry tiers: %+v", all[0])
	}

	r := &rig{}
	l := NewLog(r, "inst", slog.New(slog.NewTextHandler(io.Discard, nil)))
	l.Warn(Researcher, "llm.error", "boom", Fields{Conversation: conv, Job: "j", Data: map[string]int{"n": 1}})
	l.Close()
	lines := r.on(bus.TopicAgentLog)
	if len(lines) != 1 || lines[0].key != Researcher {
		t.Fatalf("%d", len(lines))
	}
	var al bus.AgentLog
	_ = lines[0].env.Decode(&al)
	if al.Level != bus.LogWarn || al.Agent != Researcher || al.Instance != "inst" || al.Event != "llm.error" || al.ConversationID != conv || al.JobID != "j" || !strings.Contains(string(al.Data), `"n":1`) {
		t.Fatalf("%+v", al)
	}
}

func TestResearcherGivesTheModelThePersonsOwnWords(t *testing.T) {
	for msg, want := range map[string]string{"Исследуй Ледовое побоище": "answer in this language): Исследуй Ледовое побоище", "  ": "answer in this language): Ottoman conquest", "": "answer in this language): Ottoman conquest"} {
		l := &fakeLLM{texts: []string{researchAnswer}}
		_, e := newRig(l)
		in := jobEnv(t, bus.ResearchParams{Topic: "Ottoman conquest", Message: msg, ConversationID: conv})
		if err := (&researcher{e}).handle(context.Background(), bus.TopicJobsManual, in); err != nil {
			t.Fatal(err)
		}
		if got := l.reqs[0].Messages[0].Text; !strings.Contains(got, want) {
			t.Errorf("message %q: request %q, want it to contain %q", msg, got, want)
		}
	}
}

func TestCleanCandidatesKeepsOnlySummariesOfAtLeast100Words(t *testing.T) {
	mk := func(words int) rawCandidate {
		return rawCandidate{Title: "t", Summary: longSummary(words), EntityName: "e", PlaceName: "p", YearFrom: 1, YearTo: 1, Confidence: 0.9}
	}
	out, dropped := cleanCandidates([]rawCandidate{mk(99), mk(100), mk(250), mk(1)}, 10)
	if len(out) != 2 || dropped != 2 {
		t.Fatalf("kept %d, dropped %d, want 2 and 2", len(out), dropped)
	}
	// words are counted the way a reader counts them, also in Cyrillic and across line breaks
	ru := mk(0)
	ru.Summary = strings.Repeat("слово\n", 100)
	if out, _ := cleanCandidates([]rawCandidate{ru}, 10); len(out) != 1 {
		t.Fatal("100 Russian words must be accepted")
	}
}
