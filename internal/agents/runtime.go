package agents

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"chronomap/internal/bus"
)

// Runtime runs the agents of a container: one consumer group per agent (plus one
// per retry tier of a topic whose failures are retried), a heartbeat and the
// agent log.
type Runtime struct {
	Brokers   string
	Env       *Env
	Agents    []Agent
	Mover     *bus.Producer // moves failed messages to retry tiers and dead letters
	Heartbeat time.Duration // default 30 s
	Started   time.Time
	Out       *slog.Logger
}

// groupName is the consumer group of an agent.
func groupName(agent string) string { return "agent-" + agent }

// Run blocks until ctx ends or a consumer fails.
func (rt *Runtime) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if rt.Heartbeat <= 0 {
		rt.Heartbeat = 30 * time.Second
	}
	if rt.Out == nil {
		rt.Out = slog.Default()
	}
	var wg sync.WaitGroup
	errc := make(chan error, 16)
	start := func(group string, topics, retry []string, h bus.Handler) error {
		c, err := bus.NewConsumer(bus.ConsumerConfig{
			Brokers: rt.Brokers, Group: group, Topics: topics, Retry: retry,
			Handler: h, Mover: rt.Mover, Logger: rt.Out,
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

	var types []string
	for _, a := range rt.Agents {
		types = append(types, a.Name)
		var retry []string
		if a.Retry {
			retry = []string{a.Topic}
		}
		if err := start(groupName(a.Name), []string{a.Topic}, retry, a.Handle); err != nil {
			cancel()
			wg.Wait()
			return err
		}
		if a.Retry {
			for i, tier := range bus.RetryTiers {
				if err := start(groupName(a.Name)+"-retry-"+tier, []string{bus.RetryTopic(a.Topic, i)}, retry, a.Handle); err != nil {
					cancel()
					wg.Wait()
					return err
				}
			}
		}
		rt.Env.Log.Info("runtime", "agent.started", a.Name+" listens on "+a.Topic, Fields{})
	}

	wg.Add(1)
	go func() { defer wg.Done(); rt.heartbeat(ctx, types) }()

	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
		cancel()
	}
	wg.Wait()
	return err
}

func (rt *Runtime) heartbeat(ctx context.Context, types []string) {
	beat := func() {
		tokens := 0
		if rt.Env.Budget != nil {
			tokens = rt.Env.Budget.Used()
		}
		env, err := bus.NewEnvelope("agents", bus.TypeHeartbeat, bus.AgentHeartbeat{
			AgentID: rt.Env.Instance, Types: types, StartedAt: rt.Started, Model: rt.Env.LLM.Model(), TokensToday: tokens,
		})
		if err != nil {
			return
		}
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := rt.Env.Pub.Publish(pctx, bus.TopicAgentHeartbeat, rt.Env.Instance, env); err != nil && ctx.Err() == nil {
			rt.Out.Warn("heartbeat not published", "err", err)
		}
	}
	beat()
	t := time.NewTicker(rt.Heartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat()
		}
	}
}
