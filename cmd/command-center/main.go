// Command command-center serves the Chronomap Command Centre control plane (spec command-center).
// It talks to other containers over Kafka only, has no database credentials (P2, G12).
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"chronomap/internal/cc"
)

// healthcheck probes /healthz on the local listener.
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

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if *hc {
		os.Exit(healthcheck(addr))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var be cc.Backend
	if brokers := os.Getenv("KAFKA_BROKERS"); brokers != "" {
		rb, closeBus, err := cc.Start(ctx, brokers, slog.Default())
		if err != nil {
			slog.Error("kafka", "err", err)
			os.Exit(1)
		}
		defer closeBus()
		be = rb
		slog.Info("command-center backend: kafka", "brokers", brokers)
	} else {
		be = cc.NewMockBackend()
		slog.Info("command-center backend: in-memory mock (KAFKA_BROKERS not set)")
	}

	srv, err := cc.NewServer(be)
	if err != nil {
		slog.Error("init server", "err", err)
		os.Exit(1)
	}

	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		slog.Info("command-center listening", "addr", addr)
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("serve", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	cancel()

	shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	_ = hs.Shutdown(shutdown)
}
