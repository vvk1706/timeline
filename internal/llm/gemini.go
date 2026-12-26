package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the public Gemini API.
const DefaultBaseURL = "https://generativelanguage.googleapis.com"

// maxResponseBytes caps what is read from the API (a structured answer is far smaller).
const maxResponseBytes = 8 << 20

// GeminiConfig configures the Gemini client. APIKey is read from a mounted
// secret by the caller; it is sent in the x-goog-api-key header and appears
// nowhere else: not in URLs, errors or logs.
type GeminiConfig struct {
	APIKey      string
	Model       string
	BaseURL     string  // default DefaultBaseURL; tests point it at a local server
	Temperature float64 // 0 is allowed
	MaxTokens   int     // default maxOutputTokens per call (0 = 8192)
	Budget      *Budget // optional
	HTTP        *http.Client
	Retries     int           // extra attempts after a 429 or 5xx (0 = 2)
	Backoff     time.Duration // first retry delay, doubled each time (0 = 1s)
}

// Gemini implements Client over the generateContent REST method.
type Gemini struct {
	cfg GeminiConfig
}

// NewGemini returns a client. A missing key is not an error here: Generate then
// returns ErrNotConfigured, so the agents can start and tell the person why they
// cannot answer.
func NewGemini(cfg GeminiConfig) *Gemini {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 8192
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 120 * time.Second}
	}
	if cfg.Retries <= 0 {
		cfg.Retries = 2
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = time.Second
	}
	return &Gemini{cfg: cfg}
}

// Model returns the configured model name.
func (g *Gemini) Model() string { return g.cfg.Model }

// Configured reports whether an API key is present.
func (g *Gemini) Configured() bool { return strings.TrimSpace(g.cfg.APIKey) != "" }

// wire types of the generateContent method (only the fields used).
type (
	gPart struct {
		Text    string `json:"text,omitempty"`
		Thought bool   `json:"thought,omitempty"`
	}
	gContent struct {
		Role  string  `json:"role,omitempty"`
		Parts []gPart `json:"parts"`
	}
	gGenConfig struct {
		Temperature      float64 `json:"temperature"`
		MaxOutputTokens  int     `json:"maxOutputTokens"`
		ResponseMIMEType string  `json:"responseMimeType,omitempty"`
		ResponseSchema   any     `json:"responseJsonSchema,omitempty"`
	}
	gRequest struct {
		SystemInstruction *gContent  `json:"systemInstruction,omitempty"`
		Contents          []gContent `json:"contents"`
		GenerationConfig  gGenConfig `json:"generationConfig"`
	}
	gResponse struct {
		Candidates []struct {
			Content      gContent `json:"content"`
			FinishReason string   `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
			TotalTokenCount      int `json:"totalTokenCount"`
		} `json:"usageMetadata"`
		ModelVersion string `json:"modelVersion"`
	}
	gError struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
)

// Generate sends one request and returns the text of the first candidate.
func (g *Gemini) Generate(ctx context.Context, req Request) (Response, error) {
	if !g.Configured() {
		return Response{}, ErrNotConfigured
	}
	if g.cfg.Budget != nil {
		if err := g.cfg.Budget.Check(); err != nil {
			return Response{}, err
		}
	}
	if len(req.Messages) == 0 {
		return Response{}, errors.New("llm: a request needs at least one message")
	}
	body := gRequest{GenerationConfig: gGenConfig{Temperature: g.cfg.Temperature, MaxOutputTokens: g.cfg.MaxTokens}}
	if req.MaxTokens > 0 {
		body.GenerationConfig.MaxOutputTokens = req.MaxTokens
	}
	if req.System != "" {
		body.SystemInstruction = &gContent{Parts: []gPart{{Text: req.System}}}
	}
	if req.Schema != nil {
		body.GenerationConfig.ResponseMIMEType = "application/json"
		body.GenerationConfig.ResponseSchema = req.Schema
	}
	for _, m := range req.Messages {
		role := "user"
		if m.Role == "model" {
			role = "model"
		}
		body.Contents = append(body.Contents, gContent{Role: role, Parts: []gPart{{Text: m.Text}}})
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	endpoint := strings.TrimRight(g.cfg.BaseURL, "/") + "/v1beta/models/" + url.PathEscape(g.cfg.Model) + ":generateContent"

	start := time.Now()
	var raw []byte
	delay := g.cfg.Backoff
	for attempt := 0; ; attempt++ {
		var status int
		raw, status, err = g.post(ctx, endpoint, payload)
		if err == nil && status == http.StatusOK {
			break
		}
		retryable := err != nil && ctx.Err() == nil // a network error
		if err == nil {
			retryable = status == http.StatusTooManyRequests || status >= 500
			err = apiError(status, raw)
		}
		if !retryable || attempt >= g.cfg.Retries {
			return Response{}, err
		}
		select {
		case <-ctx.Done():
			return Response{}, ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}

	var gr gResponse
	if err := json.Unmarshal(raw, &gr); err != nil {
		return Response{}, fmt.Errorf("llm: unreadable answer from the model API: %w", err)
	}
	u := gr.UsageMetadata
	completion := u.CandidatesTokenCount + u.ThoughtsTokenCount
	if g.cfg.Budget != nil {
		total := u.TotalTokenCount
		if total == 0 {
			total = u.PromptTokenCount + completion
		}
		g.cfg.Budget.Add(total)
	}
	if gr.PromptFeedback.BlockReason != "" {
		return Response{}, fmt.Errorf("llm: the model refused the request (%s)", gr.PromptFeedback.BlockReason)
	}
	if len(gr.Candidates) == 0 {
		return Response{}, errors.New("llm: the model returned no answer")
	}
	c := gr.Candidates[0]
	var text strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			text.WriteString(p.Text)
		}
	}
	if c.FinishReason == "MAX_TOKENS" && req.Schema != nil {
		return Response{}, errors.New("llm: the answer was cut off at the token limit")
	}
	if strings.TrimSpace(text.String()) == "" {
		return Response{}, fmt.Errorf("llm: the model returned an empty answer (%s)", c.FinishReason)
	}
	model := gr.ModelVersion
	if model == "" {
		model = g.cfg.Model
	}
	return Response{
		Text: text.String(), Model: model, PromptTokens: u.PromptTokenCount,
		CompletionTokens: completion, Latency: time.Since(start),
	}, nil
}

func (g *Gemini) post(ctx context.Context, endpoint string, payload []byte) ([]byte, int, error) {
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-goog-api-key", strings.TrimSpace(g.cfg.APIKey))
	resp, err := g.cfg.HTTP.Do(hr)
	if err != nil {
		return nil, 0, sanitize(err, g.cfg.APIKey)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	return raw, resp.StatusCode, err
}

// sanitize makes sure a transport error cannot carry the key.
func sanitize(err error, key string) error {
	if key = strings.TrimSpace(key); key != "" && strings.Contains(err.Error(), key) {
		return errors.New("llm: request failed")
	}
	return err
}

func apiError(status int, raw []byte) error {
	var e gError
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		return fmt.Errorf("llm: the model API answered %d %s: %s", status, e.Error.Status, e.Error.Message)
	}
	return fmt.Errorf("llm: the model API answered %d", status)
}
