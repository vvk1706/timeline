// Package remote is the Kafka-backed implementation of the web Backend seam
// (spec D16). Reads are query requests answered by the store, writes are
// commands to the store, and research requests are job messages for the
// agents. Web holds no database credentials (G12).
package remote

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/model"
)

// Timeouts: 5 s for a page (event-driven design, 4).
const (
	queryTimeout   = 5 * time.Second
	commandTimeout = 5 * time.Second
)

// Cache lifetimes. Events from the store clear the cohort caches at once; the
// lifetime is only the safety net when an event is lost.
const (
	cohortTTL   = 30 * time.Second
	categoryTTL = 60 * time.Second
	snapshotTTL = 10 * time.Second
	settingTTL  = 3 * time.Second // the Edit Enabled switch takes effect within seconds
)

// Backend implements web.Backend over the bus.
type Backend struct {
	req  *bus.Requester
	pub  bus.Publisher
	log  *slog.Logger
	name string

	cats   cache[[]model.Category]
	cohort cache[[]model.Cohort]
	cands  cache[[]model.Candidate]

	// Edit tab (v0.5)
	allCohorts cache[[]model.Cohort]
	ents       cache[[]model.Entity]
	locs       cache[[]model.Location]
	connCats   cache[[]model.ConnCategory]
	allConns   cache[[]model.Connection] // v0.7: every connection, for the map lines and the review list
	snaps      cache[[]model.Snapshot]   // v0.7
	editOff    cache[bool]               // v0.7: the Command Centre switch "web.edit_enabled", stored inverted so that the zero value means on

	started time.Time // when this backend began; the time of the greeting

	mu     sync.Mutex
	sent   map[string][]pendingMsg // conversation -> messages sent but not yet seen in the store
	failed map[string]string       // conversation -> note about a message that could not be sent
}

// pendingMsg is a message of the person that has been published.
type pendingMsg struct {
	id   string
	text string
	at   time.Time
}

// pendingTTL is how long a sent message is shown from memory when the store
// does not report it.
const pendingTTL = 10 * time.Minute

// New returns a backend that sends through pub and receives replies through
// req (whose Deliver must be fed from the reply topic, see Start).
func New(pub bus.Publisher, req *bus.Requester, log *slog.Logger) *Backend {
	if log == nil {
		log = slog.Default()
	}
	b := &Backend{req: req, pub: pub, log: log, name: "web", started: time.Now(), sent: map[string][]pendingMsg{}, failed: map[string]string{}}
	return b
}

// Start connects to Kafka: it reads query.replies for the requester and the
// store's change events for cache invalidation, and warms the connection. It
// returns at once; web serves pages even when Kafka or the store is down.
func Start(ctx context.Context, brokers string, log *slog.Logger) (*Backend, func(), error) {
	prod, err := bus.NewProducer(brokers)
	if err != nil {
		return nil, nil, err
	}
	replies, err := bus.NewListener(brokers, bus.TopicQueryReplies)
	if err != nil {
		prod.Close()
		return nil, nil, err
	}
	events, err := bus.NewListener(brokers, bus.TopicCohortPublished)
	if err != nil {
		prod.Close()
		replies.Close()
		return nil, nil, err
	}
	dict, err := bus.NewListener(brokers, bus.TopicDictionaryChange)
	if err != nil {
		prod.Close()
		replies.Close()
		events.Close()
		return nil, nil, err
	}
	req := bus.NewRequester(prod, "web", bus.TopicQueryReplies)
	b := New(prod, req, log)

	go replies.Run(ctx, req.Deliver)
	go events.Run(ctx, func(bus.Envelope) { b.invalidateCohorts() })
	go dict.Run(ctx, func(bus.Envelope) { b.invalidateDictionary() })
	go b.warm(ctx)
	return b, func() { replies.Close(); events.Close(); dict.Close(); prod.Close() }, nil
}

// warm sends pings until the store answers, so that the reply listener has its
// partitions before the first page asks for data.
func (b *Backend) warm(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := b.req.Query(ctx, bus.QueryRun{Kind: bus.KindPing}, nil, 2*time.Second); err == nil {
			b.log.Info("store reachable over kafka")
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (b *Backend) invalidateCohorts() {
	b.cohort.clear()
	b.cands.clear()
	b.allCohorts.clear()
	b.allConns.clear()
}

// invalidateDictionary drops the entity and location lists (and the cohort
// lists, whose first entity and place come from them).
func (b *Backend) invalidateDictionary() {
	b.ents.clear()
	b.locs.clear()
	b.invalidateCohorts()
}

// Categories returns the active categories, ordered.
func (b *Backend) Categories() []model.Category {
	return b.cats.get(categoryTTL, b.log, "categories", func() ([]model.Category, error) {
		var rows []bus.CategoryView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCategories}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Category, len(rows))
		for i, r := range rows {
			out[i] = model.Category{Slug: r.Slug, Name: r.Name, Colour: r.Colour, Glyph: r.Glyph, Description: r.Description, SortOrder: r.SortOrder}
		}
		return out, nil
	})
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

// Cohorts returns the published cohorts that have a place on the map.
func (b *Backend) Cohorts() []model.Cohort {
	return b.cohort.get(cohortTTL, b.log, "cohorts", func() ([]model.Cohort, error) {
		var rows []bus.CohortView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCohorts}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Cohort, len(rows))
		for i, r := range rows {
			out[i] = toCohort(r)
		}
		return out, nil
	})
}

// Cohort looks one cohort up, whatever its status.
func (b *Backend) Cohort(id int) (model.Cohort, bool) {
	params, _ := json.Marshal(bus.IDParams{ID: int64(id)})
	var rows []bus.CohortView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCohort, Params: params}, &rows, queryTimeout); err != nil {
		b.log.Error("query cohort", "id", id, "err", err)
		return model.Cohort{}, false
	}
	if len(rows) == 0 {
		return model.Cohort{}, false
	}
	return toCohort(rows[0]), true
}

// Candidates returns the cohorts proposed by agents, newest first. needs_review
// and draft are pending; published is approved.
func (b *Backend) Candidates() []model.Candidate {
	return b.cands.get(cohortTTL, b.log, "candidates", func() ([]model.Candidate, error) {
		var rows []bus.CohortView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCandidates}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Candidate, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			r := rows[i]
			st := bus.CandidatePending
			switch r.Status {
			case bus.StatusPublished:
				st = bus.CandidateApproved
			case bus.StatusRejected:
				st = bus.CandidateRejected
			}
			out = append(out, model.Candidate{Cohort: toCohort(r), Confidence: r.Confidence, Status: st, DuplicateOf: int(r.DuplicateOf)})
		}
		return out, nil
	})
}

// Chat returns the dialog of conversation conv: a greeting, what the store has
// kept of the conversation, and the person's own messages that the store has not
// stored yet (they travel through Kafka first, so the page would otherwise miss
// them for a moment). When the store does not answer, the greeting and the
// pending messages are all there is.
func (b *Backend) Chat(conv string) []model.ChatMsg {
	out := []model.ChatMsg{{
		From: "agent", Agent: "concierge", At: b.started,
		Text: "Hello. Ask me about history, or tell me what to research, for example \"Silk Road trade\", \"Black Death\" or \"Roman Empire\". " +
			"The agents work over Kafka and call a language model; their results appear on the right for you to approve or reject.",
	}}
	params, _ := json.Marshal(bus.ConversationParams{ID: conv, Limit: 200})
	var rows []bus.ConversationMessageView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConversation, Params: params}, &rows, queryTimeout); err != nil {
		b.log.Warn("conversation query", "err", err)
		rows = nil
	}
	stored := map[string]bool{}
	for _, r := range rows {
		stored[r.MessageID] = true
		out = append(out, model.ChatMsg{
			From: r.SenderKind, Agent: agentName(r), Text: r.Content, At: r.At, Kind: r.Kind, To: r.Recipient,
			JobID: r.JobID, Model: r.Model, Tokens: r.PromptTokens + r.CompletionTokens, LatencyMS: r.LatencyMS,
		})
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := b.sent[conv][:0]
	for _, p := range b.sent[conv] {
		if stored[p.id] || time.Since(p.at) > pendingTTL {
			continue
		}
		kept = append(kept, p)
		out = append(out, model.ChatMsg{From: "user", Text: p.text, At: p.at, Kind: bus.ChatMessageKind})
	}
	if note := b.failed[conv]; note != "" {
		delete(b.failed, conv)
		out = append(out, model.ChatMsg{From: "agent", Agent: "web", Kind: bus.ChatError, Text: note, At: time.Now()})
	}
	if len(kept) == 0 {
		delete(b.sent, conv)
	} else {
		b.sent[conv] = kept
	}
	return out
}

func agentName(r bus.ConversationMessageView) string {
	if r.SenderKind == bus.SenderAgent {
		return r.Sender
	}
	return ""
}

// Say sends the person's message into conversation conv on chat.messages. The
// concierge agent answers it, and hands research to the researcher; web never
// creates a job itself. A message that cannot be sent is not shown as sent.
func (b *Backend) Say(conv, by, text string) {
	if text = trim(text); text == "" {
		return
	}
	env, err := bus.NewEnvelope(b.name, bus.TypeChatMessage, bus.ChatMessage{
		ConversationID: conv, SenderKind: bus.SenderUser, Sender: by, Kind: bus.ChatMessageKind, Content: text,
	})
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		err = b.pub.Publish(ctx, bus.TopicChatMessages, conv, env)
	}
	if err != nil {
		b.log.Error("publish chat message", "err", err)
		b.mu.Lock()
		b.failed[conv] = "Your message could not be sent (" + err.Error() + "). Please try again."
		b.mu.Unlock()
		return
	}
	b.mu.Lock()
	b.sent[conv] = append(b.sent[conv], pendingMsg{id: env.MessageID, text: text, at: time.Now()})
	b.mu.Unlock()
}

// CompleteDialog completes conversation conv as the person by. The store keeps
// the whole dialog; nothing is deleted. Messages of conv that web still shows
// from memory are dropped, since the browser moves on to a new conversation.
func (b *Backend) CompleteDialog(conv, by string) error {
	_, err := b.req.Command(context.Background(), bus.TypeConversationDone,
		bus.ConversationComplete{ConversationID: conv, CompletedBy: by}, commandTimeout)
	if err != nil {
		b.log.Warn("complete dialog", "conversation", conv, "err", err)
		return err
	}
	b.mu.Lock()
	delete(b.sent, conv)
	delete(b.failed, conv)
	b.mu.Unlock()
	return nil
}

// Review approves or rejects one candidate through the store.
func (b *Backend) Review(id int, approve bool) {
	d := bus.DecisionReject
	if approve {
		d = bus.DecisionApprove
	}
	b.decide(bus.ReviewDecide{Target: bus.TargetCohort, ID: int64(id), Decision: d})
}

// ResolveDuplicate settles a candidate that repeats a cohort in the database:
// replace overwrites that cohort with the candidate's content, otherwise the
// candidate's links and sources are merged into it. The candidate is removed.
func (b *Backend) ResolveDuplicate(id int, replace bool) error {
	d := bus.DecisionMerge
	if replace {
		d = bus.DecisionReplace
	}
	_, err := b.req.Command(context.Background(), bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetCohort, ID: int64(id), Decision: d}, commandTimeout)
	if err != nil {
		b.log.Warn("review.decide "+d, "id", id, "err", err)
		return err
	}
	b.invalidateCohorts()
	return nil
}

// ResolveDuplicateConnection settles a connection candidate that repeats a
// published connection in the database.
func (b *Backend) ResolveDuplicateConnection(id int, replace bool) error {
	d := bus.DecisionMerge
	if replace {
		d = bus.DecisionReplace
	}
	_, err := b.req.Command(context.Background(), bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: int64(id), Decision: d}, commandTimeout)
	if err != nil {
		b.log.Warn("review.decide connection "+d, "id", id, "err", err)
		return err
	}
	b.invalidateCohorts()
	return nil
}

// ApproveAbove approves every pending agent proposal with confidence >= min and
// returns how many were approved.
func (b *Backend) ApproveAbove(min float64) int {
	n := b.decide(bus.ReviewDecide{Target: bus.TargetCohortsAbove, Decision: bus.DecisionApprove, MinConfidence: &min})
	for _, k := range b.AllConnections() {
		if k.Status == "needs_review" && k.DuplicateOf == 0 && k.Confidence >= min {
			if err := b.ReviewConnection(k.ID, true); err == nil {
				n++
			}
		}
	}
	return n
}

func (b *Backend) decide(r bus.ReviewDecide) int {
	res, err := b.req.Command(context.Background(), bus.TypeReviewDecide, r, commandTimeout)
	if err != nil {
		b.log.Error("review.decide", "err", err)
		return 0
	}
	b.invalidateCohorts() // do not wait for the event: the next page must show the decision
	return res.Count
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

// cache holds one fetched value. A failed fetch returns the last good value,
// so a slow or stopped store does not blank the page.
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
	defer c.mu.Unlock() // held during the fetch: concurrent pages wait for one request
	if c.has && time.Since(c.fetched) < ttl {
		return c.val
	}
	v, err := fetch()
	if err != nil {
		log.Error("query "+what, "err", err)
		return c.val // zero value when nothing was ever fetched
	}
	c.val, c.has, c.fetched = v, true, time.Now()
	return v
}
