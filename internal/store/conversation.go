package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"chronomap/internal/bus"
)

// conversationCap is the most messages one conversation query returns.
const (
	conversationDefault = 200
	conversationCap     = 1000
)

var (
	senderKinds  = []string{bus.SenderUser, bus.SenderAgent}
	chatKinds    = []string{bus.ChatMessageKind, bus.ChatHandoff, bus.ChatLLMCall, bus.ChatError}
	logLevels    = []string{bus.LogDebug, bus.LogInfo, bus.LogWarn, bus.LogError}
	maxIDLen     = 100
	maxSenderLen = 200
)

// HandleChat is the bus.Handler of chat.messages: it appends one message to
// its conversation (v0.6). The envelope message_id is the idempotency key, so a
// redelivered message adds no second row. A message that is wrong on its merits
// is logged and dropped; only a database failure returns an error and sends the
// message through the retry topics.
func (s *Store) HandleChat(ctx context.Context, topic string, env bus.Envelope) error {
	var m bus.ChatMessage
	if err := env.Decode(&m); err != nil {
		s.Log.Warn("chat message dropped", "message_id", env.MessageID, "err", err)
		return nil
	}
	if err := checkChat(m); err != nil {
		s.Log.Warn("chat message dropped", "message_id", env.MessageID, "err", err)
		return nil
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // after Commit it is a no-op

	started := ""
	if m.SenderKind == bus.SenderUser {
		started = m.Sender
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO conversation (id, started_by, created_at, last_message_at)
		VALUES ($1, NULLIF($2, ''), $3, $3)
		ON CONFLICT (id) DO UPDATE SET last_message_at = GREATEST(conversation.last_message_at, EXCLUDED.last_message_at),
		       started_by = COALESCE(conversation.started_by, EXCLUDED.started_by)`,
		m.ConversationID, started, env.CreatedAt); err != nil {
		return err
	}
	data := []byte(m.Data)
	if len(data) == 0 {
		data = nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO conversation_message (message_id, conversation_id, at, sender_kind, sender, recipient, kind, content,
		                                  job_id, model, prompt_tokens, completion_tokens, latency_ms, data)
		VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, NULLIF($9, ''), NULLIF($10, ''),
		        NULLIF($11, 0), NULLIF($12, 0), NULLIF($13, 0), $14::text::jsonb)
		ON CONFLICT (message_id) DO NOTHING`,
		env.MessageID, m.ConversationID, env.CreatedAt, m.SenderKind, m.Sender, m.Recipient, m.Kind, m.Content,
		m.JobID, m.Model, m.PromptTokens, m.CompletionTokens, m.LatencyMS, nullableJSON(data)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func checkChat(m bus.ChatMessage) error {
	switch {
	case m.ConversationID == "" || len(m.ConversationID) > maxIDLen:
		return invalid("conversation_id is required and at most %d characters", maxIDLen)
	case !has(senderKinds, m.SenderKind):
		return invalid("sender_kind %q must be user or agent", m.SenderKind)
	case strings.TrimSpace(m.Sender) == "" || len(m.Sender) > maxSenderLen:
		return invalid("sender is required")
	case !has(chatKinds, m.Kind):
		return invalid("kind %q is not valid", m.Kind)
	case strings.TrimSpace(m.Content) == "":
		return invalid("content must not be empty")
	}
	return nil
}

// HandleAgentLog is the bus.Handler of agent.log: it stores one log line.
func (s *Store) HandleAgentLog(ctx context.Context, topic string, env bus.Envelope) error {
	var l bus.AgentLog
	if err := env.Decode(&l); err != nil {
		s.Log.Warn("agent log dropped", "message_id", env.MessageID, "err", err)
		return nil
	}
	if !has(logLevels, l.Level) || strings.TrimSpace(l.Agent) == "" || strings.TrimSpace(l.Event) == "" || l.Message == "" {
		s.Log.Warn("agent log dropped", "message_id", env.MessageID, "err", "level, agent, event and message are required")
		return nil
	}
	data := []byte(l.Data)
	if len(data) == 0 {
		data = nil
	}
	_, err := s.DB.Exec(ctx, `
		INSERT INTO agent_log (message_id, at, level, agent, instance, event, message, conversation_id, job_id, data)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, ''), $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10::text::jsonb)
		ON CONFLICT (message_id) DO NOTHING`,
		env.MessageID, env.CreatedAt, l.Level, l.Agent, l.Instance, l.Event, l.Message, l.ConversationID, l.JobID, nullableJSON(data))
	return err
}

// nullableJSON passes a JSON document as text for a jsonb column, or NULL.
func nullableJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

// queryConversation returns the last Limit messages of one conversation, oldest
// first. Offset pages through them in that order.
func (s *Store) queryConversation(ctx context.Context, p bus.ConversationParams, offset, limit int) (int, []json.RawMessage, error) {
	n := p.Limit
	if n <= 0 {
		n = conversationDefault
	}
	if n > conversationCap {
		n = conversationCap
	}
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM conversation_message WHERE conversation_id = $1`, p.ID).Scan(&count); err != nil {
		return 0, nil, err
	}
	total := count
	skip := 0
	if count > n {
		total, skip = n, count-n
	}
	rows, err := s.DB.Query(ctx, `
		SELECT message_id::text, at, sender_kind, sender, COALESCE(recipient, ''), kind, content, COALESCE(job_id, ''),
		       COALESCE(model, ''), COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0), COALESCE(latency_ms, 0)
		FROM conversation_message WHERE conversation_id = $1 ORDER BY at, id OFFSET $2 LIMIT $3`,
		p.ID, skip+offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.ConversationMessageView
		var at time.Time
		if err := rows.Scan(&v.MessageID, &at, &v.SenderKind, &v.Sender, &v.Recipient, &v.Kind, &v.Content, &v.JobID,
			&v.Model, &v.PromptTokens, &v.CompletionTokens, &v.LatencyMS); err != nil {
			return 0, nil, err
		}
		v.At = at
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}
