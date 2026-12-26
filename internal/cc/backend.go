package cc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/model"
)

// EventRecord represents an event captured from Kafka.
type EventRecord struct {
	ID        string    `json:"id"`
	Topic     string    `json:"topic"`
	Producer  string    `json:"producer"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   string    `json:"payload"`
}

// Backend provides data and events for the Command Centre.
type Backend interface {
	Entities() []model.Entity
	Locations() []model.Location
	Cohorts() []model.Cohort
	Connections() []model.Connection
	Events() []EventRecord
}

// Timeouts and TTLs.
const (
	queryTimeout = 5 * time.Second
	cacheTTL     = 30 * time.Second
)

// RemoteBackend connects to Kafka to fetch data via query requests to store and captures live events.
type RemoteBackend struct {
	req *bus.Requester
	log *slog.Logger

	mu       sync.RWMutex
	events   []EventRecord
	maxEvents int

	entsCache  cache[[]model.Entity]
	locsCache  cache[[]model.Location]
	cohCache   cache[[]model.Cohort]
	connCache  cache[[]model.Connection]
}

// NewRemoteBackend creates a new RemoteBackend.
func NewRemoteBackend(req *bus.Requester, log *slog.Logger) *RemoteBackend {
	if log == nil {
		log = slog.Default()
	}
	return &RemoteBackend{
		req:       req,
		log:       log,
		maxEvents: 500,
	}
}

// RecordEvent records an incoming event from any subscribed topic.
func (b *RemoteBackend) RecordEvent(topic string, env bus.Envelope) {
	b.mu.Lock()
	defer b.mu.Unlock()

	var payloadFormatted string
	var pretty json.RawMessage
	if err := json.Unmarshal(env.Payload, &pretty); err == nil {
		if formatted, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			payloadFormatted = string(formatted)
		} else {
			payloadFormatted = string(env.Payload)
		}
	} else {
		payloadFormatted = string(env.Payload)
	}

	ts := env.CreatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	rec := EventRecord{
		ID:        env.MessageID,
		Topic:     topic,
		Producer:  env.Producer,
		Type:      env.Type,
		Timestamp: ts,
		Payload:   payloadFormatted,
	}

	b.events = append([]EventRecord{rec}, b.events...)
	if len(b.events) > b.maxEvents {
		b.events = b.events[:b.maxEvents]
	}
}

// Events returns the recorded events (newest first).
func (b *RemoteBackend) Events() []EventRecord {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]EventRecord(nil), b.events...)
}

func at(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func toCohort(v bus.CohortView) model.Cohort {
	c := model.Cohort{
		ID: int(v.ID), Title: v.Title, Entity: v.Entity, Place: v.Place, Summary: v.Summary,
		Category: v.Category, Lon: v.Lon, Lat: v.Lat, Year: v.Year, Significance: v.Significance, Source: v.Source,
		YearTo: v.YearTo, Status: v.Status, EditedBy: v.EditedBy,
	}
	if v.EditedAt != nil {
		c.EditedAt = *v.EditedAt
	}
	for _, e := range v.Entities {
		c.Entities = append(c.Entities, model.Ref{ID: int(e.ID), Role: e.Role})
	}
	for _, l := range v.Locations {
		c.Locations = append(c.Locations, model.Ref{ID: int(l.ID), Role: l.Role})
	}
	return c
}

// Entities fetches all entity dictionary rows from store.
func (b *RemoteBackend) Entities() []model.Entity {
	return b.entsCache.get(cacheTTL, b.log, "entities", func() ([]model.Entity, error) {
		var rows []bus.EntityView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindEntities}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Entity, len(rows))
		for i, r := range rows {
			out[i] = model.Entity{
				ID: int(r.ID), Kind: r.Kind, Name: r.Name, Description: r.Description,
				StartYear: r.StartYear, EndYear: r.EndYear, Significance: r.Significance, Cohorts: r.Cohorts,
				EditedBy: r.EditedBy, EditedAt: at(r.EditedAt),
			}
		}
		return out, nil
	})
}

// Locations fetches all location dictionary rows from store.
func (b *RemoteBackend) Locations() []model.Location {
	return b.locsCache.get(cacheTTL, b.log, "locations", func() ([]model.Location, error) {
		var rows []bus.LocationView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindLocations}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Location, len(rows))
		for i, r := range rows {
			out[i] = model.Location{
				ID: int(r.ID), Kind: r.Kind, Name: r.Name, Lon: r.Lon, Lat: r.Lat, HasGeo: r.HasGeo,
				Precision: r.Precision, Significance: r.Significance, Cohorts: r.Cohorts,
				EditedBy: r.EditedBy, EditedAt: at(r.EditedAt),
			}
		}
		return out, nil
	})
}

// Cohorts fetches all cohorts (published and drafts/candidates) from store.
func (b *RemoteBackend) Cohorts() []model.Cohort {
	return b.cohCache.get(cacheTTL, b.log, "all cohorts", func() ([]model.Cohort, error) {
		var rows []bus.CohortView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCohortsAll}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Cohort, len(rows))
		for i, r := range rows {
			out[i] = toCohort(r)
		}
		return out, nil
	})
}

// Connections fetches all connections from store across all cohorts.
func (b *RemoteBackend) Connections() []model.Connection {
	return b.connCache.get(cacheTTL, b.log, "connections", func() ([]model.Connection, error) {
		cohorts := b.Cohorts()
		seen := make(map[int]bool)
		var out []model.Connection
		for _, c := range cohorts {
			params, _ := json.Marshal(bus.ConnectionsParams{CohortID: int64(c.ID)})
			var rows []bus.ConnectionView
			if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConnections, Params: params}, &rows, queryTimeout); err != nil {
				continue
			}
			for _, r := range rows {
				id := int(r.ID)
				if seen[id] {
					continue
				}
				seen[id] = true
				out = append(out, model.Connection{
					ID: id, From: int(r.FromCohortID), To: int(r.ToCohortID),
					FromTitle: r.FromTitle, ToTitle: r.ToTitle, Direction: r.Direction, Category: r.Category,
					Description: r.Description, Effect: r.Effect, EffectReverse: r.EffectReverse, Status: r.Status,
					EditedBy: r.EditedBy, EditedAt: at(r.EditedAt),
				})
			}
		}
		return out, nil
	})
}

// Start connects to Kafka, runs reply requester and event listeners.
func Start(ctx context.Context, brokers string, log *slog.Logger) (*RemoteBackend, func(), error) {
	prod, err := bus.NewProducer(brokers)
	if err != nil {
		return nil, nil, err
	}
	replies, err := bus.NewListener(brokers, bus.TopicQueryReplies)
	if err != nil {
		prod.Close()
		return nil, nil, err
	}
	req := bus.NewRequester(prod, "command-center", bus.TopicQueryReplies)
	b := NewRemoteBackend(req, log)

	var listeners []*bus.Listener
	topicsToListen := []string{
		bus.TopicCohortPublished,
		bus.TopicDictionaryChange,
		bus.TopicJobEvents,
		bus.TopicAgentHeartbeat,
		bus.TopicStoreCommands,
		bus.TopicJobsManual,
		bus.TopicJobsScheduled,
		bus.TopicJobControl,
		bus.TopicQueryRequests,
		bus.TopicQueryReplies,
	}

	for _, t := range topicsToListen {
		top := t
		l, err := bus.NewListener(brokers, top)
		if err != nil {
			log.Warn("cannot listen on topic", "topic", top, "err", err)
			continue
		}
		listeners = append(listeners, l)
		go l.Run(ctx, func(env bus.Envelope) {
			b.RecordEvent(top, env)
			if top == bus.TopicCohortPublished {
				b.cohCache.clear()
				b.connCache.clear()
			} else if top == bus.TopicDictionaryChange {
				b.entsCache.clear()
				b.locsCache.clear()
				b.cohCache.clear()
			}
		})
	}

	go replies.Run(ctx, req.Deliver)

	closeFn := func() {
		for _, l := range listeners {
			l.Close()
		}
		replies.Close()
		prod.Close()
	}

	return b, closeFn, nil
}

type cache[T any] struct {
	mu      sync.Mutex
	val     T
	has     bool
	fetched time.Time
}

func (c *cache[T]) clear() {
	c.mu.Lock()
	c.has = false
	c.mu.Unlock()
}

func (c *cache[T]) get(ttl time.Duration, log *slog.Logger, what string, fetch func() (T, error)) T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.has && time.Since(c.fetched) < ttl {
		return c.val
	}
	v, err := fetch()
	if err != nil {
		log.Error(fmt.Sprintf("query %s", what), "err", err)
		return c.val
	}
	c.val, c.has, c.fetched = v, true, time.Now()
	return v
}
