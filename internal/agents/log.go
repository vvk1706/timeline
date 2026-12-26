package agents

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"chronomap/internal/bus"
)

// Log writes the agents' operational log. Every line goes to stderr (slog) and
// to the agent.log topic, where the store persists it in the agent_log table.
// Publishing never blocks an agent: lines wait in a bounded queue and are
// dropped, with a line on stderr, when Kafka is gone and the queue is full.
//
// Lines hold event names, ids and counts, never the API key and never the
// text of a person.
type Log struct {
	pub      bus.Publisher
	instance string
	out      *slog.Logger
	q        chan bus.Envelope
	wg       sync.WaitGroup
}

// Fields are the optional ids and data of a log line.
type Fields struct {
	Conversation string
	Job          string
	Data         any
}

// NewLog returns a log that publishes through pub; a nil pub logs to stderr
// only. Close it to flush.
func NewLog(pub bus.Publisher, instance string, out *slog.Logger) *Log {
	if out == nil {
		out = slog.Default()
	}
	l := &Log{pub: pub, instance: instance, out: out, q: make(chan bus.Envelope, 512)}
	if pub != nil {
		l.wg.Add(1)
		go l.pump()
	}
	return l
}

func (l *Log) pump() {
	defer l.wg.Done()
	for env := range l.q {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := l.pub.Publish(ctx, bus.TopicAgentLog, env.Producer, env); err != nil {
			l.out.Warn("agent log not published", "err", err)
		}
		cancel()
	}
}

// Close publishes what is queued and stops.
func (l *Log) Close() {
	if l.pub != nil {
		close(l.q)
		l.wg.Wait()
	}
}

// Emit writes one line.
func (l *Log) Emit(level, agent, event, msg string, f Fields) {
	attrs := []any{"agent", agent, "event", event}
	if f.Conversation != "" {
		attrs = append(attrs, "conversation", f.Conversation)
	}
	if f.Job != "" {
		attrs = append(attrs, "job", f.Job)
	}
	switch level {
	case bus.LogError:
		l.out.Error(msg, attrs...)
	case bus.LogWarn:
		l.out.Warn(msg, attrs...)
	case bus.LogDebug:
		l.out.Debug(msg, attrs...)
	default:
		l.out.Info(msg, attrs...)
	}
	if l.pub == nil {
		return
	}
	env, err := bus.NewEnvelope(agent, bus.TypeAgentLog, bus.AgentLog{
		Level: level, Agent: agent, Instance: l.instance, Event: event, Message: msg,
		ConversationID: f.Conversation, JobID: f.Job, Data: raw(f.Data),
	})
	if err != nil {
		return
	}
	select {
	case l.q <- env:
	default:
		l.out.Warn("agent log queue full, line dropped", "event", event)
	}
}

// Info, Warn and Error are shorthands for Emit.
func (l *Log) Info(agent, event, msg string, f Fields)  { l.Emit(bus.LogInfo, agent, event, msg, f) }
func (l *Log) Warn(agent, event, msg string, f Fields)  { l.Emit(bus.LogWarn, agent, event, msg, f) }
func (l *Log) Error(agent, event, msg string, f Fields) { l.Emit(bus.LogError, agent, event, msg, f) }
