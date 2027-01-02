// Package mock is an in-memory stand-in for the store + agents containers.
// The web container will later replace it with Kafka request/reply
// (spec 4.3); the web handlers only depend on the Backend methods below.
package mock

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"chronomap/internal/model"
)

// ChatMsg is one line of the dialog with the AI agent.
type ChatMsg = model.ChatMsg

// Backend is the mock data source.
type Backend struct {
	mu      sync.Mutex
	cats    []model.Category
	cohorts []model.Cohort
	cands   []model.Candidate
	chat    []ChatMsg
	done    [][]ChatMsg // completed dialogs
	nextID  int
	nextJob int

	// Edit tab (edit.go)
	ents     []model.Entity
	locs     []model.Location
	conns    []model.Connection
	conCats  []model.ConnCategory
	nextEnt  int
	nextLoc  int
	nextConn int

	snaps    []model.Snapshot // v0.7, oldest first
	nextSnap int

	editOff bool // v0.7: editing switched off (the Command Centre does this on the real system)
}

// New returns a backend with seed data.
func New() *Backend {
	b := &Backend{
		cats:    append(model.StarterCategories(), russianCategories()...),
		cohorts: append(seedCohorts(), seedRussian()...),
		nextJob: 1,
	}
	b.nextID = 1000
	b.initDictionary()
	b.chat = []ChatMsg{{
		From: "agent", At: time.Now(),
		Text: "Hello. Tell me what to research, for example \"Silk Road trade\", \"Black Death\" or \"Roman Empire\". I will propose cohorts here for you to approve or reject.",
	}}
	return b
}

// Categories returns the editable category list.
func (b *Backend) Categories() []model.Category {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]model.Category(nil), b.cats...)
}

// Cohorts returns a copy of the published cohorts.
func (b *Backend) Cohorts() []model.Cohort {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]model.Cohort(nil), b.cohorts...)
}

// Cohort looks one up by id.
func (b *Backend) Cohort(id int) (model.Cohort, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.cohorts {
		if c.ID == id {
			return c, true
		}
	}
	for _, c := range b.cands {
		if c.ID == id {
			return c.Cohort, true
		}
	}
	return model.Cohort{}, false
}

// Candidates returns a copy of all candidates, newest job first.
func (b *Backend) Candidates() []model.Candidate {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]model.Candidate, 0, len(b.cands))
	for i := len(b.cands) - 1; i >= 0; i-- {
		out = append(out, b.cands[i])
	}
	return out
}

// Chat returns a copy of the dialog. The mock has one dialog; the conversation
// id is ignored.
func (b *Backend) Chat(_ string) []ChatMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]ChatMsg(nil), b.chat...)
}

// Say records a user message and lets the mock agent answer: it picks the
// matching proposals from its topic pool and queues them as candidates.
func (b *Backend) Say(_, _, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.chat = append(b.chat, ChatMsg{From: "user", Text: text, At: now})

	lower := strings.ToLower(text)
	if strings.Contains(lower, "connect") || strings.Contains(lower, "link") {
		b.nextJob++
		job := b.nextJob
		var added int
		if len(b.cohorts) >= 2 {
			for i := 0; i+1 < len(b.cohorts) && added < 3; i++ {
				from, to := b.cohorts[i], b.cohorts[i+1]
				dupOf := 0
				waiting := false
				for _, k := range b.conns {
					if (k.From == from.ID && k.To == to.ID) || (k.From == to.ID && k.To == from.ID) {
						if k.Status == "published" && k.DuplicateOf == 0 && dupOf == 0 {
							dupOf = k.ID
						} else if k.Status == "needs_review" {
							waiting = true
						}
					}
				}
				if !waiting {
					b.nextConn++
					b.conns = append(b.conns, model.Connection{
						ID: b.nextConn, From: from.ID, To: to.ID, FromTitle: from.Title, ToTitle: to.Title,
						Direction: "forward", Category: "following", Status: "needs_review", Generated: true, Confidence: 0.8,
						DuplicateOf: dupOf,
						Description: from.Title + " comes before " + to.Title + " on the same path of history.",
						Effect:      "What happened in " + from.Title + " set the stage for " + to.Title + ".",
					})
					added++
				}
			}
		}
		b.chat = append(b.chat, ChatMsg{From: "agent", Agent: "concierge", At: now, Job: job,
			Text: fmt.Sprintf("I looked for connections among cohorts on the map. Found %d connection candidates. Approve or reject each one.", added)})
		return
	}

	found := researchPool(text)
	if len(found) == 0 {
		b.chat = append(b.chat, ChatMsg{From: "agent", At: now,
			Text: "I found nothing usable for \"" + text + "\" in the allowed sources. Try a person, a place, a period or a topic such as \"Silk Road\"."})
		return
	}
	job := b.nextJob
	b.nextJob++
	for _, c := range found {
		b.nextID++
		c.ID = b.nextID
		b.cands = append(b.cands, model.Candidate{Cohort: c.Cohort, Confidence: c.Confidence, Status: "pending", Job: job, DuplicateOf: b.repeatOf(c.Cohort)})
	}
	b.chat = append(b.chat, ChatMsg{From: "agent", At: now, Job: job,
		Text: fmt.Sprintf("Job #%d finished: %d candidate cohorts for \"%s\". They are drawn dashed on the map and listed in the review window. Approve or reject each one.", job, len(found), text)})
}

// CompleteDialog ends the dialog: the mock keeps one dialog in memory, so it
// starts again with the greeting. (The store keeps the real ones.)
func (b *Backend) CompleteDialog(_, by string) error {
	if strings.TrimSpace(by) == "" {
		return errors.New("completing a dialog needs the person who does it")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.done = append(b.done, b.chat)
	b.chat = b.chat[:1:1]
	return nil
}

// repeatOf returns the id of the published cohort that c repeats (same title
// ignoring case, start year within 1), 0 if there is none. The caller holds the lock.
func (b *Backend) repeatOf(c model.Cohort) int {
	for _, o := range b.cohorts {
		if strings.EqualFold(o.Title, c.Title) && o.Year >= c.Year-1 && o.Year <= c.Year+1 {
			return o.ID
		}
	}
	return 0
}

// ResolveDuplicate replaces the cohort that candidate id repeats with the
// candidate, or merges the two (the cohort keeps its text), and removes the
// candidate.
func (b *Backend) ResolveDuplicate(id int, replace bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.cands {
		if b.cands[i].ID != id || b.cands[i].Status != "pending" {
			continue
		}
		cand := b.cands[i]
		at := b.cohortIdx(cand.DuplicateOf)
		if cand.DuplicateOf == 0 || at < 0 {
			return fmt.Errorf("cohort %d does not repeat another cohort; accept or reject it instead", id)
		}
		if replace {
			c := cand.Cohort
			c.ID, c.Status = cand.DuplicateOf, b.cohorts[at].Status
			b.linkByName(&c)
			b.cohorts[at] = c
		}
		b.cands = append(b.cands[:i], b.cands[i+1:]...)
		return nil
	}
	return fmt.Errorf("cohort %d does not exist", id)
}

// ResolveDuplicateConnection settles a connection candidate that repeats a
// published connection: replace overwrites it, otherwise they are merged.
func (b *Backend) ResolveDuplicateConnection(id int, replace bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.conns {
		if b.conns[i].ID != id || b.conns[i].Status != "needs_review" {
			continue
		}
		cand := b.conns[i]
		if cand.DuplicateOf == 0 {
			return fmt.Errorf("connection %d does not repeat another connection; accept or reject it instead", id)
		}
		for j := range b.conns {
			if b.conns[j].ID == cand.DuplicateOf {
				if replace {
					b.conns[j].From = cand.From
					b.conns[j].To = cand.To
					b.conns[j].FromTitle = cand.FromTitle
					b.conns[j].ToTitle = cand.ToTitle
					b.conns[j].Direction = cand.Direction
					b.conns[j].Category = cand.Category
					b.conns[j].Description = cand.Description
					b.conns[j].Effect = cand.Effect
					b.conns[j].EffectReverse = cand.EffectReverse
				}
				if cand.Confidence > b.conns[j].Confidence {
					b.conns[j].Confidence = cand.Confidence
				}
				b.conns = append(b.conns[:i], b.conns[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("connection %d does not exist", cand.DuplicateOf)
	}
	return fmt.Errorf("connection %d does not exist", id)
}

// Review approves or rejects one candidate. Approved candidates become
// published cohorts; a candidate that repeats a cohort cannot be approved.
func (b *Backend) Review(id int, approve bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.cands {
		if b.cands[i].ID != id || b.cands[i].Status != "pending" {
			continue
		}
		if approve {
			if b.cands[i].DuplicateOf != 0 {
				return
			}
			b.cands[i].Status = "approved"
			c := b.cands[i].Cohort
			b.linkByName(&c)
			b.cohorts = append(b.cohorts, c)
		} else {
			b.cands[i].Status = "rejected"
		}
		return
	}
}

// ApproveAbove approves every pending candidate with confidence >= min.
func (b *Backend) ApproveAbove(min float64) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for i := range b.cands {
		if b.cands[i].Status == "pending" && b.cands[i].DuplicateOf == 0 && b.cands[i].Confidence >= min {
			b.cands[i].Status = "approved"
			c := b.cands[i].Cohort
			b.linkByName(&c)
			b.cohorts = append(b.cohorts, c)
			n++
		}
	}
	for i := range b.conns {
		if b.conns[i].Status == "needs_review" && b.conns[i].DuplicateOf == 0 && b.conns[i].Confidence >= min {
			if b.cohortIdx(b.conns[i].From) >= 0 && b.cohortIdx(b.conns[i].To) >= 0 {
				b.conns[i].Status = "published"
				n++
			}
		}
	}
	return n
}
