package cc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"chronomap/internal/agents"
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

// DialogRecord is one completed dialog between a person and the agents (v0.7).
type DialogRecord struct {
	ID          string
	StartedBy   string
	CreatedAt   time.Time
	CompletedAt time.Time
	CompletedBy string
	Messages    int
	First       string // start of the first message of the person
}

// DialogMessage is one stored message of a dialog.
type DialogMessage struct {
	At         time.Time
	SenderKind string // user | agent
	Sender     string
	Recipient  string
	Kind       string // message | handoff | llm_call | error
	Content    string
	Model      string
	Tokens     int
	LatencyMS  int
}

// AgentStatus is one agent on the Agents tab: its health from the heartbeat and the
// tokens it has consumed, from the stored language-model calls.
type AgentStatus struct {
	Name        string
	Online      bool
	LastSeen    time.Time // zero = no heartbeat seen since the Command Centre started
	Instance    string
	Model       string
	Tokens      int // all time
	TokensToday int // since 00:00 UTC
}

// Backend provides data and events for the Command Centre.
type Backend interface {
	Entities() []model.Entity
	Locations() []model.Location
	Cohorts() []model.Cohort
	Connections() []model.Connection
	Snapshots() []model.Snapshot // v0.7: the snapshots saved on the Map tab, newest first
	Events() []EventRecord
	// Dialogs lists the completed dialogs, newest first; Dialog returns the
	// messages of one of them, oldest first (nil when id is not a completed dialog).
	Dialogs() []DialogRecord
	Dialog(id string) []DialogMessage
	// Agents returns one status per agent of the roster (v0.7).
	Agents() []AgentStatus
	// Conversations, Messages and AgentLogs return the newest rows (at most 200)
	// of the tables conversation, conversation_message and agent_log (v0.7).
	Conversations() []bus.ConversationRow
	Messages() []bus.MessageRow
	AgentLogs() []bus.AgentLogRow

	// EditEnabled reports the switch that allows editing in web (setting
	// web.edit_enabled, on when never set); SetEditEnabled flips it as the person by.
	EditEnabled() bool
	SetEditEnabled(on bool, by string) error
}

// Timeouts and TTLs.
const (
	queryTimeout = 5 * time.Second
	cacheTTL     = 30 * time.Second
	snapshotTTL  = 5 * time.Second
	// heartbeatTTL is how long after its last heartbeat an agent counts as online:
	// the agents beat every 30 s, so three beats may be lost.
	heartbeatTTL = 90 * time.Second
)

// beat is the last heartbeat of one agent container instance.
type beat struct {
	at       time.Time
	instance string
	model    string
	types    []string
}

// RemoteBackend connects to Kafka to fetch data via query requests to store and captures live events.
type RemoteBackend struct {
	req *bus.Requester
	log *slog.Logger

	mu        sync.RWMutex
	events    []EventRecord
	maxEvents int
	beats     map[string]beat // by instance

	entsCache cache[[]model.Entity]
	locsCache cache[[]model.Location]
	cohCache  cache[[]model.Cohort]
	connCache cache[[]model.Connection]
	snapCache cache[[]model.Snapshot]
}

// EditEnabled reads the setting from the store; no row means on. When the
// store cannot be asked it reports on, the state of a system nobody has changed.
func (b *RemoteBackend) EditEnabled() bool {
	var rows []bus.SettingView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindSettings}, &rows, queryTimeout); err != nil {
		b.log.Error("query settings", "err", err)
		return true
	}
	for _, r := range rows {
		var on bool
		if r.Key == bus.SettingEditEnabled && json.Unmarshal(r.Value, &on) == nil {
			return on
		}
	}
	return true
}

// SetEditEnabled stores the switch through the store.
func (b *RemoteBackend) SetEditEnabled(on bool, by string) error {
	v, _ := json.Marshal(on)
	_, err := b.req.Command(context.Background(), bus.TypeSettingSet,
		bus.SettingSet{Key: bus.SettingEditEnabled, Value: v, EditedBy: by}, queryTimeout)
	return err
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
		beats:     map[string]beat{},
	}
}

// recordHeartbeat remembers the heartbeat of an agent container instance.
func (b *RemoteBackend) recordHeartbeat(env bus.Envelope) {
	var hb bus.AgentHeartbeat
	if err := env.Decode(&hb); err != nil || hb.AgentID == "" {
		return
	}
	b.mu.Lock()
	b.beats[hb.AgentID] = beat{at: time.Now().UTC(), instance: hb.AgentID, model: hb.Model, types: hb.Types}
	b.mu.Unlock()
}

// Agents returns one status per agent of the roster. An agent is online when an
// instance that runs it has beaten within heartbeatTTL.
func (b *RemoteBackend) Agents() []AgentStatus {
	var usage []bus.AgentUsageRow
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindAgentUsage}, &usage, queryTimeout); err != nil {
		b.log.Error("query agent usage", "err", err)
	}
	b.mu.RLock()
	beats := make([]beat, 0, len(b.beats))
	for _, h := range b.beats {
		beats = append(beats, h)
	}
	b.mu.RUnlock()
	return agentStatuses(beats, usage, time.Now().UTC())
}

// agentStatuses joins the heartbeats and the token usage per agent, roster first.
func agentStatuses(beats []beat, usage []bus.AgentUsageRow, now time.Time) []AgentStatus {
	names := agents.Names()
	byName := map[string]*AgentStatus{}
	var out []*AgentStatus
	get := func(name string) *AgentStatus {
		if s, ok := byName[name]; ok {
			return s
		}
		s := &AgentStatus{Name: name}
		byName[name] = s
		out = append(out, s)
		return s
	}
	for _, n := range names {
		get(n)
	}
	for _, h := range beats {
		for _, n := range h.types {
			if s := get(n); h.at.After(s.LastSeen) {
				s.LastSeen, s.Instance, s.Model = h.at, h.instance, h.model
			}
		}
	}
	for _, u := range usage {
		s := get(u.Agent)
		s.Tokens, s.TokensToday = u.Tokens, u.TokensToday
	}
	res := make([]AgentStatus, len(out))
	for i, s := range out {
		s.Online = !s.LastSeen.IsZero() && now.Sub(s.LastSeen) <= heartbeatTTL
		res[i] = *s
	}
	return res
}

// Conversations fetches the newest rows of the conversation table. Not cached.
func (b *RemoteBackend) Conversations() []bus.ConversationRow {
	var rows []bus.ConversationRow
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConversations}, &rows, queryTimeout); err != nil {
		b.log.Error("query conversations", "err", err)
	}
	return rows
}

// Messages fetches the newest rows of the conversation_message table. Not cached.
func (b *RemoteBackend) Messages() []bus.MessageRow {
	var rows []bus.MessageRow
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindMessages}, &rows, queryTimeout); err != nil {
		b.log.Error("query conversation messages", "err", err)
	}
	return rows
}

// AgentLogs fetches the newest rows of the agent_log table. Not cached.
func (b *RemoteBackend) AgentLogs() []bus.AgentLogRow {
	var rows []bus.AgentLogRow
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindAgentLogs}, &rows, queryTimeout); err != nil {
		b.log.Error("query agent logs", "err", err)
	}
	return rows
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

// Snapshots fetches the snapshots from the store, newest first.
func (b *RemoteBackend) Snapshots() []model.Snapshot {
	return b.snapCache.get(snapshotTTL, b.log, "snapshots", func() ([]model.Snapshot, error) {
		var rows []bus.SnapshotView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindSnapshots}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Snapshot, len(rows))
		for i, r := range rows {
			out[i] = model.Snapshot{ID: int(r.ID), Name: r.Name, Description: r.Description,
				Filters: url.Values(r.Filters), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
		}
		return out, nil
	})
}

// Dialogs fetches the completed dialogs from the store. Not cached: a dialog
// completed a moment ago must be in the list.
func (b *RemoteBackend) Dialogs() []DialogRecord {
	var rows []bus.DialogView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindDialogs}, &rows, queryTimeout); err != nil {
		b.log.Error("query dialogs", "err", err)
		return nil
	}
	out := make([]DialogRecord, len(rows))
	for i, r := range rows {
		out[i] = DialogRecord{ID: r.ID, StartedBy: r.StartedBy, CreatedAt: r.CreatedAt, CompletedAt: r.CompletedAt,
			CompletedBy: r.CompletedBy, Messages: r.Messages, First: r.First}
	}
	return out
}

// Dialog fetches the messages of one completed dialog.
func (b *RemoteBackend) Dialog(id string) []DialogMessage {
	if !hasDialog(b.Dialogs(), id) {
		return nil
	}
	params, _ := json.Marshal(bus.ConversationParams{ID: id, Limit: 1000})
	var rows []bus.ConversationMessageView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConversation, Params: params}, &rows, queryTimeout); err != nil {
		b.log.Error("query dialog", "id", id, "err", err)
		return nil
	}
	out := make([]DialogMessage, len(rows))
	for i, r := range rows {
		out[i] = DialogMessage{At: r.At, SenderKind: r.SenderKind, Sender: r.Sender, Recipient: r.Recipient, Kind: r.Kind,
			Content: r.Content, Model: r.Model, Tokens: r.PromptTokens + r.CompletionTokens, LatencyMS: r.LatencyMS}
	}
	return out
}

func hasDialog(list []DialogRecord, id string) bool {
	for _, d := range list {
		if d.ID == id {
			return true
		}
	}
	return false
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
			if top == bus.TopicAgentHeartbeat {
				b.recordHeartbeat(env)
			}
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
