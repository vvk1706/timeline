package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"chronomap/internal/bus"
)

// resolver turns the names of a cohort.candidates message into dictionary rows
// and proposes the cohorts to the store (agents: the LLM produces names, never
// ids). It looks names up through the store's queries and creates what is
// missing with entity.upsert and location.upsert. The cohort.upsert it sends
// carries no AutoPublish flag: the store applies its publish policy, so a
// proposal waits for a person (needs_review) and a doubtful one is rejected.
type resolver struct{ env *Env }

func (r *resolver) handle(ctx context.Context, _ string, env bus.Envelope) error {
	if env.Type != bus.TypeCohortCandidates {
		return nil
	}
	var c bus.CohortCandidates
	if err := env.Decode(&c); err != nil {
		return nil
	}
	jobID := c.JobID
	if jobID == "" {
		jobID = env.JobID
	}
	f := Fields{Conversation: c.ConversationID, Job: jobID}
	r.env.Log.Info(Resolver, "resolve.started", fmt.Sprintf("resolving %d proposals", len(c.Candidates)), f)
	if err := r.env.publishEvent(ctx, bus.TypeJobProgress, Resolver, jobID, bus.JobEvent{Level: bus.LogInfo, Step: "resolve", Message: fmt.Sprintf("resolving %d proposals", len(c.Candidates))}); err != nil {
		return err
	}

	ents, err := r.nameIndex(ctx, bus.KindEntities, func(raw json.RawMessage) ([]nameID, error) {
		var rows []bus.EntityView
		err := json.Unmarshal(raw, &rows)
		out := make([]nameID, len(rows))
		for i, v := range rows {
			out[i] = nameID{v.Name, v.ID}
		}
		return out, err
	})
	if err != nil {
		return err
	}
	locs, err := r.nameIndex(ctx, bus.KindLocations, func(raw json.RawMessage) ([]nameID, error) {
		var rows []bus.LocationView
		err := json.Unmarshal(raw, &rows)
		out := make([]nameID, len(rows))
		for i, v := range rows {
			out[i] = nameID{v.Name, v.ID}
		}
		return out, err
	})
	if err != nil {
		return err
	}

	var review, setAside, skipped, repeats int
	var titles, existing []string
	for _, cand := range c.Candidates {
		res, err := r.propose(ctx, cand, ents, locs)
		switch {
		case err == nil && res.Duplicate:
			// the store folded it into a candidate that already waits: nothing new to review
			existing = append(existing, cand.Title)
		case err == nil:
			titles = append(titles, cand.Title)
			if res.DuplicateOf != 0 {
				repeats++ // it repeats a cohort in the database; the person chooses replace, reject or delete
			}
			if cand.Confidence < 0.5 {
				setAside++
			} else {
				review++
			}
		case isInvalid(err):
			skipped++
			r.env.Log.Warn(Resolver, "candidate.skipped", "the store refused a proposal", Fields{Conversation: c.ConversationID, Job: jobID, Data: map[string]string{"title": clip(cand.Title, 200), "error": err.Error()}})
		default:
			return err // the store is unreachable: retry the whole message later
		}
	}

	summary := fmt.Sprintf("Proposed %d of %d facts about \"%s\": %d wait for your review in the list on the right", review+setAside, len(c.Candidates), clip(c.Topic, 120), review)
	if setAside > 0 {
		summary += fmt.Sprintf(", %d were set aside as too uncertain", setAside)
	}
	if repeats > 0 {
		summary += fmt.Sprintf(" (%d of them already exist in the database: replace, reject or delete them)", repeats)
	}
	if len(existing) > 0 {
		summary += fmt.Sprintf(", %d were already waiting for review and were not proposed again (%s)", len(existing), clip(strings.Join(existing, "; "), 300))
	}
	if skipped > 0 {
		summary += fmt.Sprintf(", %d were refused by the store", skipped)
	}
	summary += "."
	if review+setAside == 0 {
		summary = fmt.Sprintf("None of the %d facts about \"%s\" could be stored.", len(c.Candidates), clip(c.Topic, 120))
		if len(existing) > 0 {
			summary = fmt.Sprintf("Nothing new to review for \"%s\": %d of %d facts were already waiting for review (%s)", clip(c.Topic, 120), len(existing), len(c.Candidates), clip(strings.Join(existing, "; "), 300))
			if skipped > 0 {
				summary += fmt.Sprintf(", %d were refused by the store", skipped)
			}
			summary += "."
		}
	}
	r.env.Log.Info(Resolver, "resolve.done", summary, f)
	if err := r.env.say(ctx, "result:"+env.MessageID, bus.ChatMessage{
		ConversationID: c.ConversationID, Sender: Resolver, JobID: jobID, Content: summary, Data: raw(map[string]any{"titles": titles, "existing": existing}),
	}, env.MessageID); err != nil {
		return err
	}
	status := "done"
	if review+setAside+len(existing) == 0 {
		status = "failed"
	}
	return r.env.publishEvent(ctx, bus.TypeJobFinished, Resolver, jobID, bus.JobEvent{Level: bus.LogInfo, Step: "resolve", Status: status, Message: summary})
}

// nameID is one dictionary row for name matching.
type nameID struct {
	name string
	id   int64
}

// index maps a lower-cased name to its id; a name that two rows share is
// ambiguous and is not matched (a new row is better than a wrong link).
type index map[string]int64

const ambiguous = int64(-1)

func (x index) add(name string, id int64) {
	k := strings.ToLower(strings.TrimSpace(name))
	if k == "" {
		return
	}
	if old, ok := x[k]; ok && old != id {
		x[k] = ambiguous
		return
	}
	x[k] = id
}

func (x index) find(name string) (int64, bool) {
	id, ok := x[strings.ToLower(strings.TrimSpace(name))]
	return id, ok && id != ambiguous
}

func (r *resolver) nameIndex(ctx context.Context, kind string, decode func(json.RawMessage) ([]nameID, error)) (index, error) {
	var rows []json.RawMessage
	if _, err := r.env.Req.Query(ctx, bus.QueryRun{Kind: kind}, &rows, r.env.storeTimeout()*2); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(rows)
	items, err := decode(raw)
	if err != nil {
		return nil, err
	}
	x := index{}
	for _, it := range items {
		x.add(it.name, it.id)
	}
	return x, nil
}

// propose resolves one candidate and sends its cohort.upsert. The result says
// whether the store merged it into a candidate that already waits (Duplicate)
// or kept it as a candidate that repeats a cohort in the database (DuplicateOf).
func (r *resolver) propose(ctx context.Context, c bus.CandidateCohort, ents, locs index) (bus.CommandResult, error) {
	t := r.env.storeTimeout()
	entityID, ok := ents.find(c.Entity.Name)
	if !ok {
		res, err := r.env.Req.Command(ctx, bus.TypeEntityUpsert, bus.EntityUpsert{Kind: orOther(c.Entity.Kind), Name: strings.TrimSpace(c.Entity.Name), Status: "auto"}, t)
		if err != nil {
			return res, wrap(err, res)
		}
		entityID = res.ID
		ents.add(c.Entity.Name, entityID)
	}
	placeID, ok := locs.find(c.Place.Name)
	if !ok {
		up := bus.LocationUpsert{Kind: orOther(c.Place.Kind), Name: strings.TrimSpace(c.Place.Name), Status: "auto"}
		if c.Place.Lat != nil && c.Place.Lon != nil {
			up.Lat, up.Lon, up.Precision = c.Place.Lat, c.Place.Lon, "approximate"
		}
		res, err := r.env.Req.Command(ctx, bus.TypeLocationUpsert, up, t)
		if err != nil {
			return res, wrap(err, res)
		}
		placeID = res.ID
		locs.add(c.Place.Name, placeID)
	}
	res, err := r.env.Req.Command(ctx, bus.TypeCohortUpsert, bus.CohortUpsert{
		Title: c.Title, Summary: c.Summary, Category: c.Category, Tags: []string{"agent:researcher"},
		YearFrom: c.YearFrom, YearTo: c.YearTo, MonthFrom: c.MonthFrom, DayFrom: c.DayFrom, MonthTo: c.MonthTo, DayTo: c.DayTo,
		Calendar: c.Calendar, PrecisionFrom: c.Precision, PrecisionTo: c.Precision, DisplayDate: c.DisplayDate,
		Confidence: c.Confidence, Generated: true,
		Entities: []bus.EntityRef{{ID: entityID}}, Locations: []bus.LocationRef{{ID: placeID}},
		Sources: []bus.SourceRef{suggestedSource(c)},
	}, t)
	if err != nil {
		return res, wrap(err, res)
	}
	return res, nil
}

func orOther(k string) string {
	if k == "" {
		return "other"
	}
	return k
}

// suggestedSource is the evidence of a proposal: a search in the encyclopedia
// for the article the model named. It is a place to check the fact, not a
// citation the model has verified; the reviewer is told so by the title.
func suggestedSource(c bus.CandidateCohort) bus.SourceRef {
	q := c.SourceTitle
	if q == "" {
		q = c.Title
	}
	return bus.SourceRef{
		URL:       "https://en.wikipedia.org/wiki/Special:Search?search=" + url.QueryEscape(q),
		Title:     "Wikipedia search: " + q + " (suggested by the language model, not verified)",
		Publisher: "Wikipedia",
	}
}

// invalidError is a refusal on the merits; any other error is a failure to reach the store.
type invalidError struct{ msg string }

func (e invalidError) Error() string { return e.msg }

func isInvalid(err error) bool { var e invalidError; return errors.As(err, &e) }

// wrap marks a command the store answered with a refusal as invalid, so the
// caller skips it; a transport failure stays a plain error and is retried.
func wrap(err error, res bus.CommandResult) error {
	if res.Code == bus.ResultCodeInvalid || res.Code == bus.ResultCodeConflict || res.Code == bus.ResultCodeNotFound {
		return invalidError{err.Error()}
	}
	return err
}
