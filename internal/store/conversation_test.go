package store

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"chronomap/internal/bus"
)

func validChat() bus.ChatMessage {
	return bus.ChatMessage{ConversationID: "c1", SenderKind: bus.SenderUser, Sender: "me", Kind: bus.ChatMessageKind, Content: "hi"}
}

func TestCheckChat(t *testing.T) {
	if err := checkChat(validChat()); err != nil {
		t.Fatal(err)
	}
	long := validChat()
	long.Content = strings.Repeat("x", 100000) // D22: no length limit on text
	if err := checkChat(long); err != nil {
		t.Fatalf("long content must be accepted: %v", err)
	}
	for name, mut := range map[string]func(*bus.ChatMessage){
		"no conversation": func(m *bus.ChatMessage) { m.ConversationID = "" },
		"long id":         func(m *bus.ChatMessage) { m.ConversationID = strings.Repeat("a", 101) },
		"bad sender kind": func(m *bus.ChatMessage) { m.SenderKind = "robot" },
		"no sender":       func(m *bus.ChatMessage) { m.Sender = " " },
		"bad kind":        func(m *bus.ChatMessage) { m.Kind = "shout" },
		"empty content":   func(m *bus.ChatMessage) { m.Content = "  " },
	} {
		m := validChat()
		mut(&m)
		if err := checkChat(m); err == nil {
			t.Errorf("%s: want a rejection", name)
		}
	}
}

// chatEnv builds a chat envelope with a fixed time so ordering is predictable.
func chatEnv(t *testing.T, m bus.ChatMessage, at time.Time) bus.Envelope {
	t.Helper()
	env, err := bus.NewEnvelope("test", bus.TypeChatMessage, m)
	if err != nil {
		t.Fatal(err)
	}
	env.CreatedAt = at
	return env
}

// convStore connects like testStore but without a transaction: the handlers
// open their own. It removes what the test wrote.
func convStore(t *testing.T) (*Store, context.Context) {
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
	return &Store{DB: pool, Name: "store-test", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, ctx
}

func TestDBChatIsStoredOnceAndQueriedInOrder(t *testing.T) {
	s, ctx := convStore(t)
	conv := "test-" + bus.NewUUID()
	t.Cleanup(func() { s.DB.Exec(ctx, `DELETE FROM conversation WHERE id = $1`, conv) }) //nolint:errcheck
	t0 := time.Now().UTC().Truncate(time.Millisecond)

	user := chatEnv(t, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderUser, Sender: "alice", Kind: bus.ChatMessageKind, Content: "research Rome"}, t0)
	call := chatEnv(t, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderAgent, Sender: "concierge", Kind: bus.ChatLLMCall,
		Content: "answering", Model: "gemini-x", PromptTokens: 100, CompletionTokens: 20, LatencyMS: 450, Data: json.RawMessage(`{"k":1}`)}, t0.Add(time.Second))
	say := chatEnv(t, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderAgent, Sender: "concierge", Kind: bus.ChatMessageKind, Content: "On it", JobID: "job-1"}, t0.Add(2*time.Second))
	for _, e := range []bus.Envelope{user, call, say, call} { // call twice: redelivery
		if err := s.HandleChat(ctx, bus.TopicChatMessages, e); err != nil {
			t.Fatal(err)
		}
	}
	// invalid messages are dropped, not retried
	if err := s.HandleChat(ctx, bus.TopicChatMessages, chatEnv(t, bus.ChatMessage{ConversationID: conv}, t0)); err != nil {
		t.Fatalf("a bad message must not return an error: %v", err)
	}

	var n int
	_ = s.DB.QueryRow(ctx, `SELECT count(*) FROM conversation_message WHERE conversation_id = $1`, conv).Scan(&n)
	if n != 3 {
		t.Fatalf("%d rows, want 3 (redelivery must not add one)", n)
	}
	var startedBy string
	_ = s.DB.QueryRow(ctx, `SELECT started_by FROM conversation WHERE id = $1`, conv).Scan(&startedBy)
	if startedBy != "alice" {
		t.Fatalf("started_by %q", startedBy)
	}

	total, items, err := s.queryConversation(ctx, bus.ConversationParams{ID: conv}, 0, 100)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("%v %d %d", err, total, len(items))
	}
	var v []bus.ConversationMessageView
	for _, it := range items {
		var m bus.ConversationMessageView
		_ = json.Unmarshal(it, &m)
		v = append(v, m)
	}
	if v[0].Content != "research Rome" || v[1].Kind != "llm_call" || v[1].Model != "gemini-x" || v[1].PromptTokens != 100 ||
		v[1].CompletionTokens != 20 || v[1].LatencyMS != 450 || v[2].JobID != "job-1" || v[2].MessageID != say.MessageID {
		t.Fatalf("%+v", v)
	}
	// Limit keeps the newest messages, still oldest first.
	total, items, err = s.queryConversation(ctx, bus.ConversationParams{ID: conv, Limit: 2}, 0, 100)
	var first bus.ConversationMessageView
	_ = json.Unmarshal(items[0], &first)
	if err != nil || total != 2 || first.Kind != "llm_call" {
		t.Fatalf("%v %d %+v", err, total, first)
	}
	if total, _, _ = s.queryConversation(ctx, bus.ConversationParams{ID: "nobody"}, 0, 100); total != 0 {
		t.Fatalf("unknown conversation: %d", total)
	}
}

func TestDBCompletedDialogIsListedWithItsMessages(t *testing.T) {
	s, ctx := convStore(t)
	conv := "test-" + bus.NewUUID()
	empty := "test-" + bus.NewUUID()
	t.Cleanup(func() { s.DB.Exec(ctx, `DELETE FROM conversation WHERE id IN ($1, $2)`, conv, empty) }) //nolint:errcheck
	t0 := time.Now().UTC().Truncate(time.Millisecond)
	for i, m := range []bus.ChatMessage{
		{ConversationID: conv, SenderKind: bus.SenderUser, Sender: "alice", Kind: bus.ChatMessageKind, Content: "research Rome"},
		{ConversationID: conv, SenderKind: bus.SenderAgent, Sender: "concierge", Kind: bus.ChatMessageKind, Content: "On it"},
	} {
		if err := s.HandleChat(ctx, bus.TopicChatMessages, chatEnv(t, m, t0.Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(id string) *bus.DialogView {
		_, items, err := s.queryDialogs(ctx, 0, 5000)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			var v bus.DialogView
			_ = json.Unmarshal(it, &v)
			if v.ID == id {
				return &v
			}
		}
		return nil
	}
	if listed(conv) != nil {
		t.Fatal("an open dialog must not be listed")
	}
	complete := func(id, by string) error {
		env, _ := bus.NewEnvelope("web", bus.TypeConversationDone, bus.ConversationComplete{ConversationID: id, CompletedBy: by})
		tx, err := s.DB.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err = s.conversationComplete(ctx, tx, env); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := complete(conv, " "); err == nil {
		t.Fatal("completing needs a person")
	}
	if err := complete(conv, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := complete(conv, "bob"); err != nil { // completing twice changes nothing
		t.Fatal(err)
	}
	v := listed(conv)
	if v == nil || v.Messages != 2 || v.CompletedBy != "alice" || v.StartedBy != "alice" || v.First != "research Rome" {
		t.Fatalf("%+v", v)
	}
	if total, _, _ := s.queryConversation(ctx, bus.ConversationParams{ID: conv}, 0, 100); total != 2 {
		t.Fatalf("the messages must stay stored: %d", total)
	}
	// A dialog completed before its first message arrived is marked, but not listed while empty.
	if err := complete(empty, "alice"); err != nil {
		t.Fatal(err)
	}
	if listed(empty) != nil {
		t.Fatal("an empty dialog must not be listed")
	}
	// A late message does not reopen a completed conversation.
	late := chatEnv(t, bus.ChatMessage{ConversationID: conv, SenderKind: bus.SenderAgent, Sender: "resolver", Kind: bus.ChatMessageKind, Content: "late"}, t0.Add(time.Minute))
	if err := s.HandleChat(ctx, bus.TopicChatMessages, late); err != nil {
		t.Fatal(err)
	}
	if v := listed(conv); v == nil || v.Messages != 3 {
		t.Fatalf("%+v", v)
	}
}

func TestDBAgentLogIsStoredOnce(t *testing.T) {
	s, ctx := convStore(t)
	conv := "test-" + bus.NewUUID()
	t.Cleanup(func() { s.DB.Exec(ctx, `DELETE FROM agent_log WHERE conversation_id = $1`, conv) }) //nolint:errcheck
	env, err := bus.NewEnvelope("researcher", bus.TypeAgentLog, bus.AgentLog{
		Level: bus.LogWarn, Agent: "researcher", Instance: "agents-1", Event: "llm.error", Message: "boom",
		ConversationID: conv, JobID: "j", Data: json.RawMessage(`{"error":"x"}`)})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.HandleAgentLog(ctx, bus.TopicAgentLog, env); err != nil {
			t.Fatal(err)
		}
	}
	bad, _ := bus.NewEnvelope("x", bus.TypeAgentLog, bus.AgentLog{Level: "loud", Agent: "a", Event: "e", Message: "m", ConversationID: conv})
	if err := s.HandleAgentLog(ctx, bus.TopicAgentLog, bad); err != nil {
		t.Fatalf("a bad line must not return an error: %v", err)
	}
	var n int
	var level, agent, event string
	var data string
	_ = s.DB.QueryRow(ctx, `SELECT count(*) FROM agent_log WHERE conversation_id = $1`, conv).Scan(&n)
	_ = s.DB.QueryRow(ctx, `SELECT level, agent, event, data::text FROM agent_log WHERE conversation_id = $1`, conv).Scan(&level, &agent, &event, &data)
	if n != 1 || level != "warn" || agent != "researcher" || event != "llm.error" || !strings.Contains(data, `"error"`) {
		t.Fatalf("%d %s %s %s %s", n, level, agent, event, data)
	}
}
