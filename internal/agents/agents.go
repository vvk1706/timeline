// Package agents holds the agents of the agents container (spec agents). Each
// agent is a bus.Handler on one topic; the container runs them in consumer
// groups of their own. Agents have no database and no inbound port: they talk
// to the store only through Kafka, and to the language model through the llm
// package.
//
// Roster:
//
//	concierge   chat.messages        answers a person, or hands research to the researcher
//	researcher  jobs.manual          asks the model for dated proposals (names, never ids)
//	resolver    cohort.candidates    turns names into dictionary rows and proposes cohorts to the store
//	connector   jobs.manual          proposes connections between published cohorts (build_connections jobs, v0.7)
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/llm"
)

// Agent names. They are the sender names in the conversation and the keys of the
// agent log.
const (
	Concierge  = "concierge"
	Researcher = "researcher"
	Resolver   = "resolver"
	Connector  = "connector"
)

// Env is what every agent shares.
type Env struct {
	Pub      bus.Publisher
	Req      *bus.Requester // queries and commands to the store
	LLM      llm.Client
	Budget   *llm.Budget // only reported in the heartbeat; the client enforces it
	Log      *Log
	Instance string // this container instance, in logs and heartbeats

	// Timeout of one query or command to the store (default 5 s).
	StoreTimeout time.Duration
}

func (e *Env) storeTimeout() time.Duration {
	if e.StoreTimeout > 0 {
		return e.StoreTimeout
	}
	return 5 * time.Second
}

// Agent is one handler on one topic.
type Agent struct {
	Name   string
	Topic  string
	Retry  bool // the topic has retry tiers that only this agent reads
	Handle bus.Handler
}

// Names lists every agent of the roster.
func Names() []string { return []string{Concierge, Researcher, Resolver, Connector} }

// Roster returns the agents named in names (empty = all of them).
func Roster(env *Env, names []string) ([]Agent, error) {
	if len(names) == 0 {
		names = Names()
	}
	var out []Agent
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		switch n {
		case Concierge:
			// chat.messages is also read by the store, whose retry tiers carry
			// the store's failures: the concierge must not read those again.
			out = append(out, Agent{Name: n, Topic: bus.TopicChatMessages, Handle: (&concierge{env}).handle})
		case Researcher:
			out = append(out, Agent{Name: n, Topic: bus.TopicJobsManual, Retry: true, Handle: (&researcher{env}).handle})
		case Resolver:
			out = append(out, Agent{Name: n, Topic: bus.TopicCohortCandidates, Retry: true, Handle: (&resolver{env}).handle})
		case Connector:
			out = append(out, Agent{Name: n, Topic: bus.TopicJobsManual, Retry: true, Handle: (&connector{env}).handle})
		default:
			return nil, fmt.Errorf("unknown agent %q (known: %s)", n, strings.Join(Names(), ", "))
		}
	}
	return out, nil
}

// say publishes one conversation message. id seeds the message id, so a message
// repeated after a crash has the same id and the store keeps one row.
func (e *Env) say(ctx context.Context, id string, m bus.ChatMessage, causation string) error {
	if m.ConversationID == "" {
		return nil // a job without a conversation reports only through job events and the log
	}
	m.SenderKind = bus.SenderAgent
	if m.Kind == "" {
		m.Kind = bus.ChatMessageKind
	}
	env, err := bus.NewEnvelope(m.Sender, bus.TypeChatMessage, m)
	if err != nil {
		return err
	}
	env.MessageID = bus.DeriveUUID(id)
	env.CausationID = causation
	env.JobID = m.JobID
	return e.Pub.Publish(ctx, bus.TopicChatMessages, m.ConversationID, env)
}

// sayLLM records one language-model call in the conversation: model, tokens and
// latency (the logging requirement: every LLM call is in the log).
func (e *Env) sayLLM(ctx context.Context, id, agent, conv, job, purpose string, r llm.Response, causation string) error {
	return e.say(ctx, id, bus.ChatMessage{
		ConversationID: conv, Sender: agent, Kind: bus.ChatLLMCall, JobID: job,
		Content: purpose, Model: r.Model, PromptTokens: r.PromptTokens,
		CompletionTokens: r.CompletionTokens, LatencyMS: int(r.Latency / time.Millisecond),
	}, causation)
}

// userText turns an LLM failure into a sentence for the person. Details of the
// provider error stay in the agent log.
func userText(err error) string {
	switch {
	case errors.Is(err, llm.ErrNotConfigured):
		return "I cannot answer because no LLM API key is configured for the agents container. " +
			"Ask the operator to provide the Gemini key (see the deployment notes)."
	case errors.Is(err, llm.ErrBudget):
		return "The daily LLM token budget is used up. Please try again tomorrow or ask the operator to raise MAX_TOKENS_PER_DAY."
	default:
		return "The language model did not answer (" + err.Error() + "). Please try again."
	}
}

// publishEvent publishes a job.* event on job.events (key = job id).
func (e *Env) publishEvent(ctx context.Context, typ, agent, job string, ev bus.JobEvent) error {
	if job == "" {
		return nil
	}
	env, err := bus.NewEnvelope(agent, typ, ev)
	if err != nil {
		return err
	}
	env.JobID = job
	return e.Pub.Publish(ctx, bus.TopicJobEvents, job, env)
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// clip shortens text for a log line or a topic hint.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
