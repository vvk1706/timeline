package cc

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/mock"
	"chronomap/internal/model"
)

// MockBackend implements cc.Backend with in-memory mock data and synthetic/captured Kafka events.
type MockBackend struct {
	mu     sync.RWMutex
	mock   *mock.Backend
	events []EventRecord
}

// NewMockBackend creates a MockBackend pre-seeded with sample Kafka events and mock DB data.
func NewMockBackend() *MockBackend {
	b := &MockBackend{
		mock: mock.New(),
	}
	b.initMockEvents()
	return b
}

func (b *MockBackend) initMockEvents() {
	now := time.Now().UTC()

	samplePayload1, _ := json.MarshalIndent(bus.DictionaryChanged{
		Dictionary: "entity",
		ID:         1,
		Change:     "created",
		EditedBy:   "seeder",
	}, "", "  ")

	samplePayload2, _ := json.MarshalIndent(bus.CohortPublished{
		CohortID: 101,
		Status:   "published",
		Change:   "created",
		EditedBy: "seeder",
	}, "", "  ")

	samplePayload3, _ := json.MarshalIndent(bus.ConnectionChanged{
		ConnectionID: 1,
		FromCohortID: 101,
		ToCohortID:   102,
		Status:       "published",
		Change:       "created",
		EditedBy:     "seeder",
	}, "", "  ")

	samplePayload4, _ := json.MarshalIndent(map[string]any{
		"agent_id": "seeder-1",
		"status":   "idle",
		"version":  "0.5",
	}, "", "  ")

	b.events = []EventRecord{
		{
			ID:        "a1111111-2222-4333-8444-555555555551",
			Topic:     bus.TopicDictionaryChange,
			Producer:  "store",
			Type:      bus.TypeDictionaryChange,
			Timestamp: now.Add(-12 * time.Minute),
			Payload:   string(samplePayload1),
		},
		{
			ID:        "a1111111-2222-4333-8444-555555555552",
			Topic:     bus.TopicCohortPublished,
			Producer:  "store",
			Type:      bus.TypeCohortPublished,
			Timestamp: now.Add(-10 * time.Minute),
			Payload:   string(samplePayload2),
		},
		{
			ID:        "a1111111-2222-4333-8444-555555555553",
			Topic:     bus.TopicCohortPublished,
			Producer:  "store",
			Type:      bus.TypeConnectionChange,
			Timestamp: now.Add(-8 * time.Minute),
			Payload:   string(samplePayload3),
		},
		{
			ID:        "a1111111-2222-4333-8444-555555555554",
			Topic:     bus.TopicAgentHeartbeat,
			Producer:  "agents",
			Type:      bus.TypeHeartbeat,
			Timestamp: now.Add(-2 * time.Minute),
			Payload:   string(samplePayload4),
		},
	}
}

// Entities returns mock entities.
func (b *MockBackend) Entities() []model.Entity {
	return b.mock.Entities()
}

// Locations returns mock locations.
func (b *MockBackend) Locations() []model.Location {
	return b.mock.Locations()
}

// Cohorts returns mock cohorts.
func (b *MockBackend) Cohorts() []model.Cohort {
	return b.mock.AllCohorts()
}

// Connections returns mock connections across all cohorts.
func (b *MockBackend) Connections() []model.Connection {
	cohorts := b.mock.AllCohorts()
	seen := make(map[int]bool)
	var out []model.Connection
	for _, c := range cohorts {
		conns := b.mock.Connections(c.ID)
		for _, k := range conns {
			if seen[k.ID] {
				continue
			}
			seen[k.ID] = true
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Events returns the recorded events.
func (b *MockBackend) Events() []EventRecord {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]EventRecord(nil), b.events...)
}

// AddEvent adds an event to the mock event log.
func (b *MockBackend) AddEvent(rec EventRecord) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rec.ID == "" {
		rec.ID = bus.NewUUID()
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	b.events = append([]EventRecord{rec}, b.events...)
	if len(b.events) > 500 {
		b.events = b.events[:500]
	}
}
