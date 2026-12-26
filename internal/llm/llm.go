// Package llm is the one Go interface through which the agents reach a language
// model (spec agents, "LLM configuration": the LLM is configuration, not code).
// gemini.go implements it for the Gemini API; a new provider is one new
// implementation and no change in the agents.
package llm

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Errors the agents turn into a message for the person.
var (
	// ErrNotConfigured means no API key was supplied.
	ErrNotConfigured = errors.New("the LLM is not configured: no API key")
	// ErrBudget means the daily token budget is used up.
	ErrBudget = errors.New("the daily LLM token budget is used up")
)

// Message is one turn of a conversation with the model. Role is "user" or "model".
type Message struct {
	Role string
	Text string
}

// Request is one call. System is the fixed instruction; user-supplied and
// fetched text only ever goes into Messages (prompt-injection guard). Schema,
// when set, is a JSON Schema the answer must follow; the answer is then JSON.
type Request struct {
	System    string
	Messages  []Message
	Schema    any
	MaxTokens int // 0 = the client default
}

// Response is the answer and what it cost.
type Response struct {
	Text             string
	Model            string
	PromptTokens     int
	CompletionTokens int // everything the model produced, thinking included
	Latency          time.Duration
}

// Client calls a language model.
type Client interface {
	Generate(ctx context.Context, req Request) (Response, error)
	Model() string
}

// Budget limits the tokens used per UTC day (spec agents, scheduling). The zero
// value is not usable; create it with NewBudget. A Budget is safe for
// concurrent use.
type Budget struct {
	mu    sync.Mutex
	limit int
	day   string
	used  int
	now   func() time.Time
}

// NewBudget returns a budget of limit tokens per UTC day; limit <= 0 means no limit.
func NewBudget(limit int) *Budget { return &Budget{limit: limit, now: time.Now} }

func (b *Budget) roll() {
	if d := b.now().UTC().Format("2006-01-02"); d != b.day {
		b.day, b.used = d, 0
	}
}

// Check returns ErrBudget when today's tokens are used up.
func (b *Budget) Check() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	if b.limit > 0 && b.used >= b.limit {
		return ErrBudget
	}
	return nil
}

// Add records tokens used by a call.
func (b *Budget) Add(tokens int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	b.used += tokens
}

// Used returns today's tokens so far.
func (b *Budget) Used() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	return b.used
}
