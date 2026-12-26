package store

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"chronomap/internal/bus"
)

// Config is the environment of the store process (spec: process and image).
type Config struct {
	Brokers           string
	DBURL             string
	OutboxPoll        time.Duration
	ProcessedRetained time.Duration
	Log               *slog.Logger
}

// Service is a running store: the database pool, a producer and the consumers.
type Service struct {
	Store *Store
	prod  *bus.Producer
	cfg   Config
}

// Open connects to the database and to Kafka.
func Open(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	pool, err := pgxpool.New(ctx, cfg.DBURL)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	prod, err := bus.NewProducer(cfg.Brokers)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Service{Store: &Store{DB: pool, Pub: prod, Log: cfg.Log, Name: "store"}, prod: prod, cfg: cfg}, nil
}

// Healthy reports whether the database and Kafka answer (spec: health).
func (sv *Service) Healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := sv.Store.DB.Ping(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if err := sv.prod.Ping(ctx); err != nil {
		return fmt.Errorf("kafka: %w", err)
	}
	return nil
}

// Run starts the consumers, the outbox relay and the pruner and blocks until
// ctx ends. store.commands, chat.messages and agent.log have their three retry
// tiers, each read by its own consumer group, so a sleeping tier never holds
// back the main topic.
func (sv *Service) Run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var wg sync.WaitGroup
	errc := make(chan error, 8)
	start := func(group string, topics []string, retry []string, h bus.Handler) error {
		c, err := bus.NewConsumer(bus.ConsumerConfig{
			Brokers: sv.cfg.Brokers, Group: group, Topics: topics, Retry: retry,
			Handler: h, Mover: sv.prod, Logger: sv.cfg.Log,
		})
		if err != nil {
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer c.Close()
			if err := c.Run(ctx); err != nil && ctx.Err() == nil {
				errc <- fmt.Errorf("%s: %w", group, err)
			}
		}()
		return nil
	}

	// Every persisted topic has its three retry tiers, each read by its own consumer
	// group, so a database outage delays a message and never loses it.
	persisted := []struct {
		group, topic string
		h            bus.Handler
	}{
		{"store", bus.TopicStoreCommands, sv.Store.HandleCommand},
		{"store-chat", bus.TopicChatMessages, sv.Store.HandleChat},      // v0.6
		{"store-agent-log", bus.TopicAgentLog, sv.Store.HandleAgentLog}, // v0.6
	}
	for _, p := range persisted {
		if err := start(p.group, []string{p.topic}, []string{p.topic}, p.h); err != nil {
			return err
		}
		for i, tier := range bus.RetryTiers {
			if err := start(p.group+"-retry-"+tier, []string{bus.RetryTopic(p.topic, i)}, []string{p.topic}, p.h); err != nil {
				return err
			}
		}
	}
	if err := start("store-query", []string{bus.TopicQueryRequests}, nil, sv.Store.HandleQuery); err != nil {
		return err
	}

	wg.Add(2)
	go func() { defer wg.Done(); sv.Store.RunRelay(ctx, sv.cfg.OutboxPoll) }()
	go func() { defer wg.Done(); sv.Store.RunPrune(ctx, sv.cfg.ProcessedRetained) }()

	select {
	case <-ctx.Done():
	case err := <-errc:
		cancel() // stop the other consumers before reporting
		wg.Wait()
		return err
	}
	wg.Wait()
	return nil
}

// Close releases the connections.
func (sv *Service) Close() {
	sv.prod.Close()
	sv.Store.DB.Close()
}
