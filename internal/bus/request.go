package bus

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// ErrTimeout is returned when no reply arrived in time (event-driven design,
// 4: 5 s for pages).
var ErrTimeout = errors.New("bus: no reply in time")

// Requester implements request/reply over two topics. The caller publishes an
// envelope with ReplyTo set and waits for the envelope with the same
// correlation id. Whoever reads the reply topic passes each envelope to
// Deliver.
type Requester struct {
	pub        Publisher
	producer   string
	replyTopic string

	mu      sync.Mutex
	waiters map[string]chan Envelope
}

// NewRequester returns a Requester that sends through pub and expects answers
// on replyTopic.
func NewRequester(pub Publisher, producer, replyTopic string) *Requester {
	return &Requester{pub: pub, producer: producer, replyTopic: replyTopic, waiters: map[string]chan Envelope{}}
}

// Deliver hands a reply to the waiting caller. Replies nobody waits for (late
// or meant for another instance) are dropped.
func (r *Requester) Deliver(env Envelope) {
	r.mu.Lock()
	ch, ok := r.waiters[env.CorrelationID]
	r.mu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- env:
	default: // a duplicate delivery of the same reply
	}
}

// Call sends payload as typ to topic and returns the reply envelope.
func (r *Requester) Call(ctx context.Context, topic, key, typ string, payload any, timeout time.Duration) (Envelope, error) {
	env, err := NewEnvelope(r.producer, typ, payload)
	if err != nil {
		return Envelope{}, err
	}
	env.ReplyTo = r.replyTopic
	ch := make(chan Envelope, 1)
	r.mu.Lock()
	r.waiters[env.CorrelationID] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.waiters, env.CorrelationID)
		r.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := r.pub.Publish(ctx, topic, key, env); err != nil {
		return Envelope{}, err
	}
	select {
	case rep := <-ch:
		return rep, nil
	case <-ctx.Done():
		return Envelope{}, ErrTimeout
	}
}

// Query runs a query and collects all pages into one item list. into must be a
// pointer to a slice of the row type of the query kind; nil discards the rows.
func (r *Requester) Query(ctx context.Context, q QueryRun, into any, timeout time.Duration) (QueryReply, error) {
	var all []json.RawMessage
	var last QueryReply
	for {
		env, err := r.Call(ctx, TopicQueryRequests, q.Kind, TypeQueryRun, q, timeout)
		if err != nil {
			return QueryReply{}, err
		}
		var rep QueryReply
		if err := env.Decode(&rep); err != nil {
			return QueryReply{}, err
		}
		if !rep.OK {
			return rep, errors.New("query " + q.Kind + ": " + rep.Error)
		}
		var page []json.RawMessage
		if len(rep.Items) > 0 {
			if err := json.Unmarshal(rep.Items, &page); err != nil {
				return rep, err
			}
		}
		all = append(all, page...)
		last = rep
		if rep.Next <= q.Offset { // 0 = last page; a non-advancing Next would loop forever
			break
		}
		q.Offset = rep.Next
	}
	if into != nil {
		b, err := json.Marshal(all)
		if err != nil {
			return last, err
		}
		if err := json.Unmarshal(b, into); err != nil {
			return last, err
		}
	}
	last.Total = len(all)
	return last, nil
}

// Command sends a command that wants a result and waits for it.
func (r *Requester) Command(ctx context.Context, typ string, payload any, timeout time.Duration) (CommandResult, error) {
	env, err := r.Call(ctx, TopicStoreCommands, typ, typ, payload, timeout)
	if err != nil {
		return CommandResult{}, err
	}
	var res CommandResult
	if err := env.Decode(&res); err != nil {
		return CommandResult{}, err
	}
	if !res.OK {
		return res, errors.New(typ + ": " + res.Error)
	}
	return res, nil
}
