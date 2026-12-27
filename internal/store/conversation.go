package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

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

// conversationComplete marks a conversation as completed by a person (v0.7). The
// messages stay where they are; web continues with a new conversation id.
// Completing a completed conversation changes nothing; a conversation that has no
// row yet gets one.
func (s *Store) conversationComplete(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.ConversationComplete
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	c.CompletedBy = strings.TrimSpace(c.CompletedBy)
	if c.ConversationID == "" || len(c.ConversationID) > maxIDLen {
		return bus.CommandResult{}, invalid("conversation_id is required and at most %d characters", maxIDLen)
	}
	if c.CompletedBy == "" {
		return bus.CommandResult{}, invalid("completing a dialog needs completed_by: it is made by a person")
	}
	// An upsert: a message of the person may still be on its way through Kafka, and the
	// row must then already be marked when HandleChat finds it (HandleChat never clears it).
	if _, err := tx.Exec(ctx, `
		INSERT INTO conversation (id, created_at, last_message_at, completed_at, completed_by)
		VALUES ($1, now(), now(), now(), $2)
		ON CONFLICT (id) DO UPDATE SET completed_at = COALESCE(conversation.completed_at, EXCLUDED.completed_at),
		       completed_by = COALESCE(conversation.completed_by, EXCLUDED.completed_by)`,
		c.ConversationID, c.CompletedBy); err != nil {
		return bus.CommandResult{}, err
	}
	return bus.CommandResult{}, nil
}

// tableCap is the most rows of one table query of the Command Centre (v0.7); the
// newest rows come first.
const tableCap = 200

// tableWindow returns the total of a capped table and the LIMIT for this page.
func tableWindow(count, offset, limit int) (total, lim int) {
	total = min(count, tableCap)
	return total, max(min(limit, tableCap-offset), 0)
}

// queryConversations returns the rows of the conversation table, newest activity first.
func (s *Store) queryConversations(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM conversation`).Scan(&count); err != nil {
		return 0, nil, err
	}
	total, lim := tableWindow(count, offset, limit)
	rows, err := s.DB.Query(ctx, `
		SELECT id, COALESCE(started_by, ''), created_at, last_message_at, completed_at, COALESCE(completed_by, '')
		FROM conversation ORDER BY last_message_at DESC, id OFFSET $1 LIMIT $2`, offset, lim)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.ConversationRow
		if err := rows.Scan(&v.ID, &v.StartedBy, &v.CreatedAt, &v.LastMessageAt, &v.CompletedAt, &v.CompletedBy); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryMessages returns the rows of the conversation_message table, newest first.
// Content and data are cut at 500 characters.
func (s *Store) queryMessages(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM conversation_message`).Scan(&count); err != nil {
		return 0, nil, err
	}
	total, lim := tableWindow(count, offset, limit)
	rows, err := s.DB.Query(ctx, `
		SELECT id, message_id::text, conversation_id, at, sender_kind, sender, COALESCE(recipient, ''), kind,
		       left(content, 500), COALESCE(job_id, ''), COALESCE(model, ''), COALESCE(prompt_tokens, 0),
		       COALESCE(completion_tokens, 0), COALESCE(latency_ms, 0), COALESCE(left(data::text, 500), '')
		FROM conversation_message ORDER BY id DESC OFFSET $1 LIMIT $2`, offset, lim)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.MessageRow
		if err := rows.Scan(&v.ID, &v.MessageID, &v.ConversationID, &v.At, &v.SenderKind, &v.Sender, &v.Recipient, &v.Kind,
			&v.Content, &v.JobID, &v.Model, &v.PromptTokens, &v.CompletionTokens, &v.LatencyMS, &v.Data); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryAgentLogs returns the rows of the agent_log table, newest first. Message and
// data are cut at 500 characters.
func (s *Store) queryAgentLogs(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM agent_log`).Scan(&count); err != nil {
		return 0, nil, err
	}
	total, lim := tableWindow(count, offset, limit)
	rows, err := s.DB.Query(ctx, `
		SELECT id, message_id::text, at, level, agent, COALESCE(instance, ''), event, left(message, 500),
		       COALESCE(conversation_id, ''), COALESCE(job_id, ''), COALESCE(left(data::text, 500), '')
		FROM agent_log ORDER BY id DESC OFFSET $1 LIMIT $2`, offset, lim)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.AgentLogRow
		if err := rows.Scan(&v.ID, &v.MessageID, &v.At, &v.Level, &v.Agent, &v.Instance, &v.Event, &v.Message,
			&v.ConversationID, &v.JobID, &v.Data); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}

// queryAgentUsage sums the tokens of the language-model calls of every agent that
// has made one: all time, and since 00:00 UTC today.
func (s *Store) queryAgentUsage(ctx context.Context) (int, []json.RawMessage, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT sender,
		       COALESCE(sum(COALESCE(prompt_tokens, 0) + COALESCE(completion_tokens, 0)), 0),
		       COALESCE(sum(COALESCE(prompt_tokens, 0) + COALESCE(completion_tokens, 0))
		                FILTER (WHERE at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'), 0)
		FROM conversation_message WHERE sender_kind = 'agent' AND kind = 'llm_call'
		GROUP BY sender ORDER BY sender`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.AgentUsageRow
		if err := rows.Scan(&v.Agent, &v.Tokens, &v.TokensToday); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return len(out), out, rows.Err()
}

// queryDialogs lists the completed conversations that have messages, newest
// completion first.
func (s *Store) queryDialogs(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM conversation c WHERE c.completed_at IS NOT NULL
		AND EXISTS (SELECT 1 FROM conversation_message m WHERE m.conversation_id = c.id)`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT c.id, COALESCE(c.started_by, ''), c.created_at, c.completed_at, COALESCE(c.completed_by, ''),
		       (SELECT count(*) FROM conversation_message m WHERE m.conversation_id = c.id),
		       COALESCE((SELECT left(m.content, 200) FROM conversation_message m
		                 WHERE m.conversation_id = c.id AND m.sender_kind = 'user' ORDER BY m.at, m.id LIMIT 1), '')
		FROM conversation c WHERE c.completed_at IS NOT NULL
		  AND EXISTS (SELECT 1 FROM conversation_message m WHERE m.conversation_id = c.id)
		ORDER BY c.completed_at DESC, c.id OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.DialogView
		if err := rows.Scan(&v.ID, &v.StartedBy, &v.CreatedAt, &v.CompletedAt, &v.CompletedBy, &v.Messages, &v.First); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}
