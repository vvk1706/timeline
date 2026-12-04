package bus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Publisher sends one envelope to a topic. key decides the partition.
type Publisher interface {
	Publish(ctx context.Context, topic, key string, env Envelope) error
}

// Producer publishes with the idempotent, acks=all defaults of the client
// (event-driven design, 6).
type Producer struct {
	cl *kgo.Client
}

// NewProducer connects to the brokers (comma separated).
func NewProducer(brokers string, opts ...kgo.Opt) (*Producer, error) {
	cl, err := kgo.NewClient(append([]kgo.Opt{
		kgo.SeedBrokers(splitList(brokers)...),
		kgo.RecordPartitioner(kgo.StickyKeyPartitioner(nil)),
		kgo.ProducerBatchMaxBytes(1 << 20),
		kgo.RecordRetries(5),
	}, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("kafka producer: %w", err)
	}
	return &Producer{cl: cl}, nil
}

// Publish writes the envelope and waits until the broker has acknowledged it.
func (p *Producer) Publish(ctx context.Context, topic, key string, env Envelope) error {
	b, err := marshalEnvelope(env)
	if err != nil {
		return err
	}
	rec := &kgo.Record{Topic: topic, Key: []byte(key), Value: b}
	return p.cl.ProduceSync(ctx, rec).FirstErr()
}

// publishRaw republishes record bytes unchanged (retry and dead letter).
func (p *Producer) publishRaw(ctx context.Context, topic string, key, value []byte, headers []kgo.RecordHeader) error {
	rec := &kgo.Record{Topic: topic, Key: key, Value: value, Headers: headers}
	return p.cl.ProduceSync(ctx, rec).FirstErr()
}

// Ping checks that a broker answers.
func (p *Producer) Ping(ctx context.Context) error { return p.cl.Ping(ctx) }

// Close flushes and disconnects.
func (p *Producer) Close() { p.cl.Close() }

// Handler processes one message. Return nil when the message is done, also
// when it was rejected on its merits (the sender gets an answer). Return an
// error only for a failure that may go away by itself (database down): the
// message then travels through the retry topics.
type Handler func(ctx context.Context, topic string, env Envelope) error

// Consumer reads topics in a consumer group and commits offsets only after the
// handler returned (event-driven design, 6).
type Consumer struct {
	cl      *kgo.Client
	mover   *Producer
	handler Handler
	log     *slog.Logger
	retries map[string]bool // base topics whose failures go to retry and dead-letter topics
}

// ConsumerConfig describes one consumer.
type ConsumerConfig struct {
	Brokers string
	Group   string
	Topics  []string // read as they are; may include retry topics (see RetryTopics)
	// Retry lists the base topics whose failed messages move to the next retry
	// topic and finally to the dead-letter topic. Other topics drop a failed
	// message with a log line.
	Retry   []string
	Handler Handler
	Mover   *Producer // moves failed messages; required when Retry is set
	Logger  *slog.Logger
}

// RetryTopics lists the three retry topics of a base topic.
func RetryTopics(base string) []string {
	out := make([]string, len(RetryTiers))
	for i := range RetryTiers {
		out[i] = RetryTopic(base, i)
	}
	return out
}

// NewConsumer joins the group. Give every retry tier its own consumer (own
// group): a tier sleeps until its delay has passed and must not hold back the
// main topic.
func NewConsumer(c ConsumerConfig) (*Consumer, error) {
	if c.Handler == nil {
		return nil, errors.New("consumer: handler required")
	}
	if len(c.Retry) > 0 && c.Mover == nil {
		return nil, errors.New("consumer: mover required for retry topics")
	}
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(splitList(c.Brokers)...),
		kgo.ConsumerGroup(c.Group),
		kgo.ConsumeTopics(c.Topics...),
		kgo.DisableAutoCommit(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.FetchMaxBytes(16<<20),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka consumer %s: %w", c.Group, err)
	}
	log := c.Logger
	if log == nil {
		log = slog.Default()
	}
	retries := map[string]bool{}
	for _, t := range c.Retry {
		retries[t] = true
	}
	return &Consumer{cl: cl, mover: c.Mover, handler: c.Handler, log: log, retries: retries}, nil
}

// Run polls until ctx ends. Records are handled one by one in order, so the
// order inside a partition is kept. A record whose handling fails only because
// Kafka itself is unreachable is tried again in place; it is never skipped.
func (c *Consumer) Run(ctx context.Context) error {
	for {
		fetches := c.cl.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return ctx.Err()
		}
		fetches.EachError(func(t string, p int32, err error) {
			c.log.Error("fetch", "topic", t, "partition", p, "err", err)
		})
		var done []*kgo.Record
		fetches.EachRecord(func(r *kgo.Record) {
			for ctx.Err() == nil {
				err := c.handle(ctx, r)
				if err == nil {
					done = append(done, r)
					return
				}
				c.log.Error("handle", "topic", r.Topic, "offset", r.Offset, "err", err)
				select {
				case <-ctx.Done():
				case <-time.After(time.Second):
				}
			}
		})
		if len(done) > 0 {
			if err := c.cl.CommitRecords(context.WithoutCancel(ctx), done...); err != nil {
				c.log.Error("commit", "err", err)
			}
		}
	}
}

// handle runs the handler for one record and moves it to the next retry tier
// or to the dead-letter topic when it fails. It returns an error only when the
// move itself failed, so the caller tries the record again.
func (c *Consumer) handle(ctx context.Context, r *kgo.Record) error {
	base, tier := splitRetry(r.Topic)
	if tier >= 0 {
		// A retry topic holds the record until its delay has passed.
		if wait := time.Until(r.Timestamp.Add(RetryDelay(tier))); wait > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	env, err := ParseEnvelope(r.Value)
	if err != nil {
		return c.fail(ctx, r, base, tier, err, true)
	}
	if err := c.handler(ctx, base, env); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.fail(ctx, r, base, tier, err, false)
	}
	return nil
}

func (c *Consumer) fail(ctx context.Context, r *kgo.Record, base string, tier int, cause error, poison bool) error {
	if !c.retries[base] {
		c.log.Warn("dropped message", "topic", r.Topic, "err", cause)
		return nil
	}
	target := DLQTopic(base)
	if !poison && tier+1 < len(RetryTiers) {
		target = RetryTopic(base, tier+1)
	}
	headers := append([]kgo.RecordHeader(nil), r.Headers...)
	headers = append(headers,
		kgo.RecordHeader{Key: "error", Value: []byte(cause.Error())},
		kgo.RecordHeader{Key: "failed_topic", Value: []byte(r.Topic)},
	)
	c.log.Warn("message moved", "from", r.Topic, "to", target, "err", cause)
	return c.mover.publishRaw(ctx, target, r.Key, r.Value, headers)
}

// Close leaves the group.
func (c *Consumer) Close() { c.cl.Close() }

// RetryDelay is the delay of retry tier i.
func RetryDelay(tier int) time.Duration {
	switch tier {
	case 0:
		return time.Minute
	case 1:
		return 10 * time.Minute
	default:
		return time.Hour
	}
}

// splitRetry returns the base topic and the retry tier (-1 for a plain topic).
func splitRetry(topic string) (string, int) {
	if i := strings.Index(topic, ".retry."); i >= 0 {
		for tier, name := range RetryTiers {
			if topic[i+len(".retry."):] == name {
				return topic[:i], tier
			}
		}
	}
	return topic, -1
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Listener reads a topic (replies or events) from its end, without a consumer group, so
// that every web instance sees every reply and no group has to be cleaned up.
type Listener struct {
	cl *kgo.Client
}

// NewListener starts reading topic at its current end.
func NewListener(brokers, topic string) (*Listener, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(splitList(brokers)...),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka reply listener: %w", err)
	}
	return &Listener{cl: cl}, nil
}

// Run delivers every parseable message to deliver until ctx ends.
func (l *Listener) Run(ctx context.Context, deliver func(Envelope)) {
	for {
		fetches := l.cl.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return
		}
		fetches.EachRecord(func(r *kgo.Record) {
			if env, err := ParseEnvelope(r.Value); err == nil {
				deliver(env)
			}
		})
	}
}

// Close disconnects.
func (l *Listener) Close() { l.cl.Close() }
