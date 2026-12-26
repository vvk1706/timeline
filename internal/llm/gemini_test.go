package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func okBody(text string) string {
	return `{"candidates":[{"content":{"role":"model","parts":[{"text":` + jsonString(text) + `}]},"finishReason":"STOP"}],
	"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"thoughtsTokenCount":3,"totalTokenCount":18},
	"modelVersion":"gemini-test-001"}`
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func newTestClient(t *testing.T, h http.HandlerFunc, mod func(*GeminiConfig)) *Gemini {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cfg := GeminiConfig{APIKey: "secret-key", Model: "gemini-test", BaseURL: srv.URL, Backoff: time.Millisecond}
	if mod != nil {
		mod(&cfg)
	}
	return NewGemini(cfg)
}

func TestGenerateRequestShapeAndUsage(t *testing.T) {
	var got map[string]any
	var path, key string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("x-goog-api-key")
		if r.URL.RawQuery != "" {
			t.Errorf("the key must not travel in the URL: %q", r.URL.RawQuery)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(okBody(`{"a":1}`)))
	}, nil)
	schema := map[string]any{"type": "object"}
	res, err := c.Generate(context.Background(), Request{
		System:   "be brief",
		Messages: []Message{{Role: "user", Text: "hi"}, {Role: "model", Text: "hello"}, {Role: "user", Text: "again"}},
		Schema:   schema,
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1beta/models/gemini-test:generateContent" || key != "secret-key" {
		t.Errorf("path %q key %q", path, key)
	}
	si := got["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"]
	if si != "be brief" {
		t.Errorf("system instruction %v", si)
	}
	contents := got["contents"].([]any)
	if len(contents) != 3 || contents[1].(map[string]any)["role"] != "model" {
		t.Errorf("contents %v", contents)
	}
	gc := got["generationConfig"].(map[string]any)
	if gc["responseMimeType"] != "application/json" || gc["responseJsonSchema"] == nil || gc["maxOutputTokens"].(float64) != 8192 {
		t.Errorf("generationConfig %v", gc)
	}
	if res.Text != `{"a":1}` || res.PromptTokens != 10 || res.CompletionTokens != 8 || res.Model != "gemini-test-001" {
		t.Errorf("response %+v", res)
	}
}

func TestGenerateSkipsThoughtParts(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"thinking...","thought":true},{"text":"answer"}]},"finishReason":"STOP"}]}`))
	}, nil)
	res, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}})
	if err != nil || res.Text != "answer" || res.Model != "gemini-test" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := NewGemini(GeminiConfig{Model: "m"})
	if c.Configured() {
		t.Fatal("no key must mean not configured")
	}
	if _, err := c.Generate(context.Background(), Request{Messages: []Message{{Text: "x"}}}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("got %v", err)
	}
}

func TestRetriesOn429ThenSucceeds(t *testing.T) {
	var calls int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}`))
			return
		}
		_, _ = w.Write([]byte(okBody("fine")))
	}, nil)
	res, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}})
	if err != nil || res.Text != "fine" || calls != 3 {
		t.Fatalf("calls %d res %+v err %v", calls, res, err)
	}
}

func TestDoesNotRetryOn400AndReportsMessage(t *testing.T) {
	var calls int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":400,"message":"API key not valid","status":"INVALID_ARGUMENT"}}`))
	}, nil)
	_, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "API key not valid") || calls != 1 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatal("the key leaked into an error")
	}
}

func TestBlockedPromptAndEmptyAnswer(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"promptFeedback":{"blockReason":"SAFETY"}}`))
	}, nil)
	if _, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}}); err == nil || !strings.Contains(err.Error(), "SAFETY") {
		t.Fatalf("blocked: %v", err)
	}
	c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"  "}]},"finishReason":"STOP"}]}`))
	}, nil)
	if _, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}}); err == nil {
		t.Fatal("an empty answer must be an error")
	}
}

func TestTruncatedStructuredAnswerIsAnError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"a\":"}]},"finishReason":"MAX_TOKENS"}]}`))
	}, nil)
	_, err := c.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Text: "x"}}, Schema: map[string]any{"type": "object"}})
	if err == nil || !strings.Contains(err.Error(), "cut off") {
		t.Fatalf("got %v", err)
	}
}

func TestBudgetStopsCallsAndCountsTokens(t *testing.T) {
	b := NewBudget(20)
	var calls int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = w.Write([]byte(okBody("x"))) // 18 tokens
	}, func(cfg *GeminiConfig) { cfg.Budget = b })
	req := Request{Messages: []Message{{Role: "user", Text: "x"}}}
	if _, err := c.Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if b.Used() != 18 {
		t.Fatalf("used %d", b.Used())
	}
	if _, err := c.Generate(context.Background(), req); err != nil { // 18 < 20: still allowed, ends at 36
		t.Fatal(err)
	}
	if _, err := c.Generate(context.Background(), req); !errors.Is(err, ErrBudget) || calls != 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
}

func TestBudgetRollsOverAtUTCMidnight(t *testing.T) {
	now := time.Date(2026, 12, 26, 23, 59, 0, 0, time.UTC)
	b := NewBudget(10)
	b.now = func() time.Time { return now }
	b.Add(10)
	if !errors.Is(b.Check(), ErrBudget) {
		t.Fatal("budget should be used up")
	}
	now = now.Add(2 * time.Minute)
	if err := b.Check(); err != nil || b.Used() != 0 {
		t.Fatalf("new day: %v used %d", err, b.Used())
	}
	if NewBudget(0).Check() != nil {
		t.Fatal("limit 0 means no limit")
	}
}

func TestContextCancelStopsRetry(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
		func(cfg *GeminiConfig) { cfg.Backoff = time.Hour })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Generate(ctx, Request{Messages: []Message{{Role: "user", Text: "x"}}}); err == nil {
		t.Fatal("expected an error")
	}
}
