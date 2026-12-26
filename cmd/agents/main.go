// Command agents runs the agents container (spec agents): the concierge, the
// researcher and the resolver. It has no database and no inbound port; it
// reads and writes Kafka, and calls the Gemini API. The API key is a mounted
// secret file, never an environment variable.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"chronomap/internal/agents"
	"chronomap/internal/bus"
	"chronomap/internal/llm"
)

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := env(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		slog.Error("bad number", "key", key)
		os.Exit(2)
	}
	return n
}

func envFloat(key string, def float64) float64 {
	v := env(key, "")
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		slog.Error("bad number", "key", key)
		os.Exit(2)
	}
	return f
}

// apiKey reads the key from LLM_API_KEY_FILE. A missing file or an empty one is
// not fatal: the agents start and tell the person that the LLM is not configured.
func apiKey() string {
	file := env("LLM_API_KEY_FILE", "")
	if file == "" {
		return ""
	}
	b, err := os.ReadFile(file)
	if err != nil {
		slog.Warn("LLM_API_KEY_FILE not readable; the agents will report that the LLM is not configured", "err", err)
		return ""
	}
	return strings.TrimSpace(string(b))
}

func healthcheck(addr string) int {
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func main() {
	hc := flag.Bool("healthcheck", false, "probe /healthz and exit")
	flag.Parse()
	healthAddr := env("HEALTH_ADDR", ":8082")
	if *hc {
		os.Exit(healthcheck(healthAddr))
	}

	brokers := env("KAFKA_BROKERS", "kafka:9092")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	prod, err := bus.NewProducer(brokers)
	if err != nil {
		slog.Error("kafka", "err", err)
		os.Exit(1)
	}
	defer prod.Close()
	replies, err := bus.NewListener(brokers, bus.TopicQueryReplies)
	if err != nil {
		slog.Error("kafka", "err", err)
		os.Exit(1)
	}
	defer replies.Close()

	host, _ := os.Hostname()
	instance := env("AGENT_ID", "agents-"+host)
	budget := llm.NewBudget(envInt("MAX_TOKENS_PER_DAY", 0))
	gem := llm.NewGemini(llm.GeminiConfig{
		APIKey:      apiKey(),
		Model:       env("LLM_MODEL", "gemini-3.5-flash-lite"),
		BaseURL:     env("LLM_BASE_URL", ""),
		Temperature: envFloat("LLM_TEMPERATURE", 0.2),
		MaxTokens:   envInt("LLM_MAX_OUTPUT_TOKENS", 8192),
		Budget:      budget,
	})
	lg := agents.NewLog(prod, instance, slog.Default())
	defer lg.Close()

	req := bus.NewRequester(prod, "agents", bus.TopicQueryReplies)
	go replies.Run(ctx, req.Deliver)

	e := &agents.Env{Pub: prod, Req: req, LLM: gem, Budget: budget, Log: lg, Instance: instance}
	var names []string
	if v := env("AGENT_TYPES", ""); v != "" {
		names = strings.Split(v, ",")
	}
	roster, err := agents.Roster(e, names)
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(2)
	}
	if !gem.Configured() {
		lg.Warn("runtime", "llm.not_configured", "no LLM API key: agents will answer that the LLM is not configured", agents.Fields{})
	}

	var rtErr error
	healthy := func() error {
		if rtErr != nil {
			return rtErr
		}
		return prod.Ping(ctx)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := healthy(); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "ok")
	})
	hs := &http.Server{Addr: healthAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("health", "err", err)
		}
	}()

	rt := &agents.Runtime{Brokers: brokers, Env: e, Agents: roster, Mover: prod, Started: time.Now().UTC(), Out: slog.Default()}
	slog.Info("agents running", "instance", instance, "model", gem.Model(), "llm_configured", gem.Configured(), "agents", len(roster), "health", healthAddr)
	rtErr = rt.Run(ctx)
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(shutdown)
	if rtErr != nil {
		slog.Error("agents stopped", "err", rtErr)
		os.Exit(1)
	}
	slog.Info("agents stopped")
}
