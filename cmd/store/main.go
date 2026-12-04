// Command store is the only container with a database connection (spec G12).
// It consumes commands and query requests from Kafka, writes PostgreSQL and
// publishes change events through the outbox.
//
//	store                run the service (default)
//	store -healthcheck   probe /healthz on the local health port and exit
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"chronomap/internal/store"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func duration(key, def string) time.Duration {
	d, err := time.ParseDuration(env(key, def))
	if err != nil || d <= 0 {
		slog.Error("bad duration", "key", key)
		os.Exit(2)
	}
	return d
}

// dbURL adds the password from DB_PASSWORD_FILE to DB_URL: the password is a
// mounted secret and never part of the environment (spec: process and image).
func dbURL() (string, error) {
	raw := os.Getenv("DB_URL")
	if raw == "" {
		return "", errors.New("DB_URL is required")
	}
	file := os.Getenv("DB_PASSWORD_FILE")
	if file == "" {
		return raw, nil
	}
	pw, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("DB_PASSWORD_FILE: %w", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("DB_URL is not a valid URL")
	}
	u.User = url.UserPassword(u.User.Username(), strings.TrimSpace(string(pw)))
	return u.String(), nil
}

func healthcheck(addr string) int {
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 4 * time.Second}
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
	healthAddr := env("HEALTH_ADDR", ":8081")
	if *hc {
		os.Exit(healthcheck(healthAddr))
	}

	dsn, err := dbURL()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sv, err := store.Open(ctx, store.Config{
		Brokers:           env("KAFKA_BROKERS", "kafka:9092"),
		DBURL:             dsn,
		OutboxPoll:        duration("OUTBOX_POLL_INTERVAL", "200ms"),
		ProcessedRetained: duration("PROCESSED_RETENTION", "168h"),
	})
	if err != nil {
		slog.Error("start", "err", err)
		os.Exit(1)
	}
	defer sv.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := sv.Healthy(r.Context()); err != nil {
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

	slog.Info("store running", "health", healthAddr)
	err = sv.Run(ctx)
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(shutdown)
	if err != nil {
		slog.Error("store stopped", "err", err)
		os.Exit(1)
	}
	slog.Info("store stopped")
}
