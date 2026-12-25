// Command web serves the Chronomap presentation layer (spec section 9).
// With KAFKA_BROKERS set it reads and writes through the store over Kafka;
// without it, it runs on an in-memory mock.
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

	"chronomap/data/naturalearth"
	"chronomap/internal/mock"
	"chronomap/internal/remote"
	"chronomap/internal/web"
)

// healthcheck probes /healthz on the local listener. The image is distroless
// (no shell, no curl), so the container healthcheck runs the binary itself.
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
	var be web.Backend
	if brokers := os.Getenv("KAFKA_BROKERS"); brokers != "" {
		rb, closeBus, err := remote.Start(ctx, brokers, slog.Default())
		if err != nil {
			slog.Error("kafka", "err", err)
			os.Exit(1)
		}
		defer closeBus()
		be = rb
		slog.Info("backend: store over kafka", "brokers", brokers)
	} else {
		be = mock.New()
		slog.Info("backend: in-memory mock (KAFKA_BROKERS not set)")
	}
	srv, err := web.New(be, naturalearth.Countries)
	if err != nil {
		slog.Error("init", "err", err)
		os.Exit(1)
	}
	// No login (spec D11): manual edits are tagged with this configured user id.
	srv.SetEditor(os.Getenv("EDITOR_ID"))
	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		slog.Info("web listening", "addr", addr)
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
