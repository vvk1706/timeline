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

const mockDialogID = "00000000-0000-4000-8000-0000000000d1"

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

// Agents returns the sample agents: two online, one without a heartbeat.
func (b *MockBackend) Agents() []AgentStatus {
	now := time.Now().UTC()
	return []AgentStatus{
		{Name: "concierge", Online: true, LastSeen: now.Add(-10 * time.Second), Instance: "agents-1", Model: "gemini-2.0-flash", Tokens: 5200, TokensToday: 1800},
		{Name: "researcher", Online: true, LastSeen: now.Add(-10 * time.Second), Instance: "agents-1", Model: "gemini-2.0-flash", Tokens: 12400, TokensToday: 4100},
		{Name: "resolver", Instance: "", Tokens: 0, TokensToday: 0},
	}
}

// Conversations returns the sample conversation rows.
func (b *MockBackend) Conversations() []bus.ConversationRow {
	at := time.Now().UTC().Add(-time.Hour)
	done := at.Add(5 * time.Minute)
	return []bus.ConversationRow{
		{ID: "00000000-0000-4000-8000-0000000000d2", StartedBy: "local-editor", CreatedAt: at.Add(10 * time.Minute), LastMessageAt: at.Add(12 * time.Minute)},
		{ID: mockDialogID, StartedBy: "local-editor", CreatedAt: at, LastMessageAt: done, CompletedAt: &done, CompletedBy: "local-editor"},
	}
}

// Messages returns the sample conversation_message rows, newest first.
func (b *MockBackend) Messages() []bus.MessageRow {
	at := time.Now().UTC().Add(-time.Hour)
	return []bus.MessageRow{
		{ID: 3, MessageID: "00000000-0000-4000-8000-0000000000e3", ConversationID: mockDialogID, At: at.Add(time.Minute), SenderKind: "agent", Sender: "resolver", Kind: "message", Content: "Job finished: 5 candidate cohorts."},
		{ID: 2, MessageID: "00000000-0000-4000-8000-0000000000e2", ConversationID: mockDialogID, At: at.Add(2 * time.Second), SenderKind: "agent", Sender: "concierge", Recipient: "researcher", Kind: "handoff", Content: "Research: Silk Road trade"},
		{ID: 1, MessageID: "00000000-0000-4000-8000-0000000000e1", ConversationID: mockDialogID, At: at, SenderKind: "user", Sender: "local-editor", Kind: "message", Content: "Silk Road trade"},
	}
}

// AgentLogs returns the sample agent_log rows, newest first.
func (b *MockBackend) AgentLogs() []bus.AgentLogRow {
	at := time.Now().UTC().Add(-time.Hour)
	return []bus.AgentLogRow{
		{ID: 2, MessageID: "00000000-0000-4000-8000-0000000000f2", At: at.Add(time.Minute), Level: "info", Agent: "resolver", Instance: "agents-1", Event: "job.finished", Message: "5 candidate cohorts proposed", ConversationID: mockDialogID},
		{ID: 1, MessageID: "00000000-0000-4000-8000-0000000000f1", At: at, Level: "info", Agent: "runtime", Instance: "agents-1", Event: "agent.started", Message: "concierge listens on chat.messages"},
	}
}

// Dialogs returns one sample completed dialog.
func (b *MockBackend) Dialogs() []DialogRecord {
	at := time.Now().UTC().Add(-time.Hour)
	return []DialogRecord{{ID: mockDialogID, StartedBy: "local-editor", CreatedAt: at, CompletedAt: at.Add(5 * time.Minute),
		CompletedBy: "local-editor", Messages: 3, First: "Silk Road trade"}}
}

// Dialog returns the messages of the sample dialog.
func (b *MockBackend) Dialog(id string) []DialogMessage {
	if id != mockDialogID {
		return nil
	}
	at := time.Now().UTC().Add(-time.Hour)
	return []DialogMessage{
		{At: at, SenderKind: "user", Sender: "local-editor", Kind: "message", Content: "Silk Road trade"},
		{At: at.Add(2 * time.Second), SenderKind: "agent", Sender: "concierge", Recipient: "researcher", Kind: "handoff", Content: "Research: Silk Road trade"},
		{At: at.Add(time.Minute), SenderKind: "agent", Sender: "resolver", Kind: "message", Content: "Job finished: 5 candidate cohorts."},
	}
}

// EditEnabled reports the switch of the mock web backend.
func (b *MockBackend) EditEnabled() bool { return b.mock.EditEnabled() }

// SetEditEnabled flips the switch of the mock web backend.
func (b *MockBackend) SetEditEnabled(on bool, _ string) error {
	b.mock.SetEditEnabled(on)
	return nil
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

// Mock gives tests the web mock behind the Command Centre mock.
func (b *MockBackend) Mock() *mock.Backend { return b.mock }

// Snapshots returns the snapshots saved on the mock web backend.
func (b *MockBackend) Snapshots() []model.Snapshot { return b.mock.Snapshots() }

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
