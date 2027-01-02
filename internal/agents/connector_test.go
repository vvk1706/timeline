package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"chronomap/internal/bus"
)

func connRig(l *fakeLLM) (*rig, *Env) {
	r, e := newRig(l)
	r.cohorts = []bus.CohortView{
		{ID: 1, Title: "Black Death", Summary: "Plague kills a third of Europe.", Year: 1347, Place: "Messina", Category: "disaster"},
		{ID: 2, Title: "Peasants' Revolt", Summary: "Labour shortage and taxes lead to revolt.", Year: 1381, Place: "London", Category: "war"},
		{ID: 3, Title: "Statute of Labourers", Summary: "Wages are capped.", Year: 1351, Place: "London", Category: "law"},
		{ID: 4, Title: "Unrelated", Summary: "x", Year: 1500, Place: "Lima", Category: "other"},
	}
	r.connCats = []bus.ConnectionCategoryView{
		{Slug: "cause", Name: "Cause", IsDirected: true},
		{Slug: "response", Name: "Response", IsDirected: true},
	}
	r.conns = []bus.ConnectionView{{ID: 9, FromCohortID: 1, ToCohortID: 3, Status: bus.StatusNeedsReview}}
	return r, e
}

func connJob(t *testing.T, p bus.ConnectionParams) bus.Envelope {
	t.Helper()
	params, _ := json.Marshal(p)
	env, err := bus.NewEnvelope("web", bus.TypeJobRequested, bus.JobRequested{Type: bus.JobBuildConnections, Params: params, Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	env.JobID = env.MessageID
	return env
}

const connectorAnswer = `{"connections":[
 {"from_id":1,"to_id":2,"category":"cause","description":"Labour shortage after the plague.","effect":"Raised the wages demanded.","confidence":0.8},
 {"from_id":3,"to_id":1,"category":"response","description":"Already connected pair, reversed.","effect":"x","confidence":0.9},
 {"from_id":2,"to_id":99,"category":"cause","description":"Invented id.","effect":"x","confidence":0.9},
 {"from_id":2,"to_id":2,"category":"cause","description":"Itself.","effect":"x","confidence":0.9},
 {"from_id":3,"to_id":2,"category":"nonsense","description":"Unknown category.","effect":"x","confidence":0.9},
 {"from_id":3,"to_id":2,"category":"response","description":"","effect":"x","confidence":0.9},
 {"from_id":1,"to_id":2,"category":"response","description":"Second category for the same pair.","effect":"x","confidence":0.9}
]}`

func TestConnectorProposesOnlyValidNewPairsAndNeverPublishes(t *testing.T) {
	l := &fakeLLM{texts: []string{connectorAnswer}}
	r, e := connRig(l)
	in := connJob(t, bus.ConnectionParams{CohortIDs: []int64{1, 2, 3}, ConversationID: conv, RequestedBy: "me"})
	if err := (&connector{e}).handle(context.Background(), bus.TopicJobsManual, in); err != nil {
		t.Fatal(err)
	}
	var ups []bus.ConnectionUpsert
	for _, c := range r.commands {
		if c.env.Type != bus.TypeConnectionUpsert {
			continue
		}
		var u bus.ConnectionUpsert
		_ = c.env.Decode(&u)
		ups = append(ups, u)
	}
	if len(ups) != 1 {
		t.Fatalf("only the one valid new pair may be sent: %+v", ups)
	}
	u := ups[0]
	if u.FromCohortID != 1 || u.ToCohortID != 2 || u.Category != "cause" || u.Status != bus.StatusNeedsReview || !u.Generated || u.Confidence != 0.8 {
		t.Fatalf("%+v", u)
	}
	if len(l.reqs) != 1 {
		t.Fatalf("%d model calls", len(l.reqs))
	}
	prompt := l.reqs[0].Messages[0].Text
	if strings.Contains(prompt, "Unrelated") || !strings.Contains(prompt, "1-3") {
		t.Fatalf("the prompt must hold only the chosen cohorts and the known pairs: %s", prompt)
	}
	msgs := r.chat(t)
	if last := msgs[len(msgs)-1]; !strings.Contains(last.Content, "Proposed 1 connections") {
		t.Fatalf("%+v", last)
	}
}

func TestConnectorAllScopeAndOtherJobs(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"connections":[]}`}}
	r, e := connRig(l)
	if err := (&connector{e}).handle(context.Background(), bus.TopicJobsManual, connJob(t, bus.ConnectionParams{All: true, ConversationID: conv})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(l.reqs[0].Messages[0].Text, "Unrelated") {
		t.Fatal("all = every cohort")
	}
	if len(r.commands) != 0 {
		t.Fatal("no proposals, no commands")
	}
	// a research job is not the connector's
	l2 := &fakeLLM{texts: []string{"x"}}
	_, e2 := connRig(l2)
	if err := (&connector{e2}).handle(context.Background(), bus.TopicJobsManual, jobEnv(t, bus.ResearchParams{Topic: "x", ConversationID: conv})); err != nil || len(l2.reqs) != 0 {
		t.Fatalf("%v %d", err, len(l2.reqs))
	}
}

func TestConnectorNeedsTwoCohorts(t *testing.T) {
	l := &fakeLLM{texts: []string{"x"}}
	r, e := connRig(l)
	if err := (&connector{e}).handle(context.Background(), bus.TopicJobsManual, connJob(t, bus.ConnectionParams{CohortIDs: []int64{1}, ConversationID: conv})); err != nil {
		t.Fatal(err)
	}
	msgs := r.chat(t)
	if len(l.reqs) != 0 || len(msgs) != 1 || msgs[0].Kind != bus.ChatError {
		t.Fatalf("%d %+v", len(l.reqs), msgs)
	}
}

func TestConnectorTopicFilterNarrowsCohorts(t *testing.T) {
	l := &fakeLLM{texts: []string{`{"connections":[]}`}}
	r, e := connRig(l)
	r.cohorts = append(r.cohorts,
		bus.CohortView{ID: 5, Title: "Coronation of Elizabeth I", Summary: "Queen of England.", Entity: "Elizabeth I", Year: 1559, Place: "London", Category: "politics"},
		bus.CohortView{ID: 6, Title: "Spanish Armada Defeat", Summary: "Naval victory under Elizabeth I.", Entity: "Elizabeth I", Year: 1588, Place: "English Channel", Category: "war"},
	)
	if err := (&connector{e}).handle(context.Background(), bus.TopicJobsManual, connJob(t, bus.ConnectionParams{All: true, Topic: "Elisabeth 1", ConversationID: conv})); err != nil {
		t.Fatal(err)
	}
	if len(l.reqs) != 1 {
		t.Fatalf("expected 1 LLM call, got %d", len(l.reqs))
	}
	prompt := l.reqs[0].Messages[0].Text
	if !strings.Contains(prompt, "Coronation of Elizabeth I") || !strings.Contains(prompt, "Spanish Armada Defeat") {
		t.Fatalf("expected Elizabeth I cohorts in prompt: %s", prompt)
	}
	if strings.Contains(prompt, "Black Death") || strings.Contains(prompt, "Unrelated") {
		t.Fatalf("topic filter must exclude non-matching cohorts: %s", prompt)
	}
}
