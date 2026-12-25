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

	mu   sync.Mutex
	chat []model.ChatMsg
}

// New returns a backend that sends through pub and receives replies through
// req (whose Deliver must be fed from the reply topic, see Start).
func New(pub bus.Publisher, req *bus.Requester, log *slog.Logger) *Backend {
	if log == nil {
		log = slog.Default()
	}
	b := &Backend{req: req, pub: pub, log: log, name: "web"}
	b.chat = []model.ChatMsg{{
		From: "agent", At: time.Now(),
		Text: "Hello. Tell me what to research, for example \"Silk Road trade\", \"Black Death\" or \"Roman Empire\". " +
			"Requests are sent to the agents over Kafka; results appear here for you to approve or reject.",
	}}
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
			out[i] = model.Category{Slug: r.Slug, Name: r.Name, Colour: r.Colour, Glyph: r.Glyph}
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
			out = append(out, model.Candidate{Cohort: toCohort(r), Confidence: r.Confidence, Status: st})
		}
		return out, nil
	})
}

// Chat returns the dialog.
func (b *Backend) Chat() []model.ChatMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]model.ChatMsg(nil), b.chat...)
}

// Say records the user's message and publishes a research job on jobs.manual.
// No agent exists yet, so the job waits in Kafka until one is started.
func (b *Backend) Say(text string) {
	if text = trim(text); text == "" {
		return
	}
	now := time.Now()
	params, _ := json.Marshal(map[string]string{"topic": text})
	env, err := bus.NewEnvelope(b.name, bus.TypeJobRequested, bus.JobRequested{Type: "research_topic", Params: params, Origin: "manual"})
	reply := "Your request \"" + text + "\" was sent to the agents as a job on jobs.manual. " +
		"No agent has picked it up yet; results will appear in the review list when one does."
	if err == nil {
		env.JobID = env.MessageID
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		err = b.pub.Publish(ctx, bus.TopicJobsManual, env.JobID, env)
	}
	if err != nil {
		b.log.Error("publish job", "err", err)
		reply = "I could not send your request to the agents (" + err.Error() + "). Please try again."
	}
	b.mu.Lock()
	b.chat = append(b.chat,
		model.ChatMsg{From: "user", Text: text, At: now},
		model.ChatMsg{From: "agent", Text: reply, At: now})
	b.mu.Unlock()
}

// Review approves or rejects one candidate through the store.
func (b *Backend) Review(id int, approve bool) {
	d := bus.DecisionReject
	if approve {
		d = bus.DecisionApprove
	}
	b.decide(bus.ReviewDecide{Target: bus.TargetCohort, ID: int64(id), Decision: d})
}

// ApproveAbove approves every pending agent proposal with confidence >= min and
// returns how many were approved.
func (b *Backend) ApproveAbove(min float64) int {
	return b.decide(bus.ReviewDecide{Target: bus.TargetCohortsAbove, Decision: bus.DecisionApprove, MinConfidence: &min})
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
