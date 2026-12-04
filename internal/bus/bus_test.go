package bus

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestUUID(t *testing.T) {
	a, b := NewUUID(), NewUUID()
	if a == b || !ValidUUID(a) || a[14] != '4' {
		t.Fatalf("bad uuids %s %s", a, b)
	}
	for _, bad := range []string{"", "x", a[:35], a + "0", "zzzzzzzz-zzzz-4zzz-8zzz-zzzzzzzzzzzz"} {
		if ValidUUID(bad) {
			t.Errorf("%q must not be valid", bad)
		}
	}
}

func TestEnvelopeRoundTripAndReply(t *testing.T) {
	env, err := NewEnvelope("web", TypeReviewDecide, ReviewDecide{Target: TargetCohort, ID: 7, Decision: DecisionApprove})
	if err != nil {
		t.Fatal(err)
	}
	if env.CorrelationID != env.MessageID || env.SchemaVersion != 1 {
		t.Fatalf("defaults: %+v", env)
	}
	b, err := marshalEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseEnvelope(b)
	if err != nil {
		t.Fatal(err)
	}
	var r ReviewDecide
	if err := got.Decode(&r); err != nil || r.ID != 7 || r.Decision != DecisionApprove {
		t.Fatalf("decode: %+v %v", r, err)
	}

	rep, err := got.Reply("store", TypeCommandResult, CommandResult{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.CorrelationID != env.MessageID || rep.CausationID != env.MessageID || rep.MessageID == env.MessageID {
		t.Fatalf("reply ids: %+v", rep)
	}
}

func TestParseEnvelopeRejectsBadInput(t *testing.T) {
	for name, in := range map[string]string{
		"not json":       `{`,
		"no type":        `{"message_id":"` + NewUUID() + `"}`,
		"bad message id": `{"type":"x.v1","message_id":"1"}`,
	} {
		if _, err := ParseEnvelope([]byte(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	// unknown fields are ignored (additive evolution)
	if _, err := ParseEnvelope([]byte(`{"type":"x.v1","message_id":"` + NewUUID() + `","future":1}`)); err != nil {
		t.Errorf("unknown field: %v", err)
	}
}

func TestMarshalEnvelopeNeedsIDAndType(t *testing.T) {
	if _, err := marshalEnvelope(Envelope{}); err == nil {
		t.Fatal("want error")
	}
}

func TestRetryTopicNames(t *testing.T) {
	if RetryTopic("store.commands", 0) != "store.commands.retry.1m" ||
		RetryTopic("store.commands", 2) != "store.commands.retry.1h" ||
		DLQTopic("store.commands") != "store.commands.dlq" {
		t.Fatal("names")
	}
	if got := RetryTopics("a"); len(got) != 3 || got[1] != "a.retry.10m" {
		t.Fatalf("%v", got)
	}
	for in, want := range map[string]struct {
		base string
		tier int
	}{
		"store.commands":             {"store.commands", -1},
		"store.commands.retry.1m":    {"store.commands", 0},
		"store.commands.retry.10m":   {"store.commands", 1},
		"store.commands.retry.1h":    {"store.commands", 2},
		"store.commands.retry.bogus": {"store.commands.retry.bogus", -1},
		"store.commands.dlq":         {"store.commands.dlq", -1},
	} {
		base, tier := splitRetry(in)
		if base != want.base || tier != want.tier {
			t.Errorf("%s: got %s %d", in, base, tier)
		}
	}
	if RetryDelay(0) != time.Minute || RetryDelay(1) != 10*time.Minute || RetryDelay(2) != time.Hour {
		t.Fatal("delays")
	}
}

// fakeStore answers every request that reaches it, like the store would.
type fakeStore struct {
	req     *Requester
	handler func(env Envelope) (Envelope, error)
	sent    []Envelope
}

func (f *fakeStore) Publish(_ context.Context, topic, key string, env Envelope) error {
	f.sent = append(f.sent, env)
	if f.handler == nil {
		return nil
	}
	rep, err := f.handler(env)
	if err != nil {
		return err
	}
	go f.req.Deliver(rep)
	return nil
}

func newFake(h func(env Envelope) (Envelope, error)) (*Requester, *fakeStore) {
	f := &fakeStore{handler: h}
	f.req = NewRequester(f, "test", TopicQueryReplies)
	return f.req, f
}

func TestQueryCollectsPages(t *testing.T) {
	rows := []CategoryView{{Slug: "a"}, {Slug: "b"}, {Slug: "c"}}
	req, f := newFake(func(env Envelope) (Envelope, error) {
		var q QueryRun
		if err := env.Decode(&q); err != nil {
			return Envelope{}, err
		}
		end := q.Offset + 2 // two rows per page
		if end > len(rows) {
			end = len(rows)
		}
		items, _ := json.Marshal(rows[q.Offset:end])
		rep := QueryReply{Kind: q.Kind, OK: true, Offset: q.Offset, Total: len(rows), Items: items}
		if end < len(rows) {
			rep.Next = end
		}
		return env.Reply("store", TypeQueryReply, rep)
	})
	var got []CategoryView
	if _, err := req.Query(context.Background(), QueryRun{Kind: KindCategories}, &got, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].Slug != "c" || len(f.sent) != 2 {
		t.Fatalf("got %v after %d requests", got, len(f.sent))
	}
	if f.sent[0].ReplyTo != TopicQueryReplies {
		t.Fatalf("reply_to %q", f.sent[0].ReplyTo)
	}
}

func TestQueryStopsWhenNextDoesNotAdvance(t *testing.T) {
	req, f := newFake(func(env Envelope) (Envelope, error) {
		return env.Reply("store", TypeQueryReply, QueryReply{OK: true, Items: json.RawMessage(`[]`), Next: 0})
	})
	if _, err := req.Query(context.Background(), QueryRun{Kind: KindPing}, nil, time.Second); err != nil || len(f.sent) != 1 {
		t.Fatalf("%v %d", err, len(f.sent))
	}
}

func TestQueryErrorReply(t *testing.T) {
	req, _ := newFake(func(env Envelope) (Envelope, error) {
		return env.Reply("store", TypeQueryReply, QueryReply{OK: false, Code: ResultCodeInvalid, Error: "nope"})
	})
	if _, err := req.Query(context.Background(), QueryRun{Kind: "x"}, nil, time.Second); err == nil {
		t.Fatal("want error")
	}
}

func TestCommandResults(t *testing.T) {
	ok := true
	req, _ := newFake(func(env Envelope) (Envelope, error) {
		return env.Reply("store", TypeCommandResult, CommandResult{OK: ok, ID: 5, Error: "bad", Code: ResultCodeInvalid})
	})
	res, err := req.Command(context.Background(), TypeCohortUpsert, CohortUpsert{}, time.Second)
	if err != nil || res.ID != 5 {
		t.Fatalf("%+v %v", res, err)
	}
	ok = false
	res, err = req.Command(context.Background(), TypeCohortUpsert, CohortUpsert{}, time.Second)
	if err == nil || res.Code != ResultCodeInvalid {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestCallTimesOutAndForgetsTheWaiter(t *testing.T) {
	req, _ := newFake(nil) // nobody answers
	_, err := req.Call(context.Background(), TopicQueryRequests, "k", TypeQueryRun, QueryRun{Kind: KindPing}, 30*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	req.mu.Lock()
	n := len(req.waiters)
	req.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d waiters left", n)
	}
	// a late reply is dropped without panic
	req.Deliver(Envelope{CorrelationID: "late"})
}

func TestPublishErrorIsReturned(t *testing.T) {
	req, _ := newFake(func(Envelope) (Envelope, error) { return Envelope{}, errors.New("broker down") })
	if _, err := req.Call(context.Background(), TopicQueryRequests, "k", TypeQueryRun, QueryRun{}, time.Second); err == nil {
		t.Fatal("want error")
	}
}
