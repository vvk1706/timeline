package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"chronomap/internal/model"
)

func publishedConns(be interface{ AllConnections() []model.Connection }) []model.Connection {
	var out []model.Connection
	for _, k := range be.AllConnections() {
		if k.Status == "published" {
			out = append(out, k)
		}
	}
	return out
}

func TestMapDrawsConnectionLinesAndHidesThem(t *testing.T) {
	be, h := newTestServer(t)
	cs := be.Cohorts()
	for i := 0; i < 3; i++ {
		if _, err := be.SaveConnection("bob", model.Connection{From: cs[i].ID, To: cs[i+1].ID, Category: "cause", Description: "d", Effect: "e"}); err != nil {
			t.Fatal(err)
		}
	}
	pub := publishedConns(be)
	if len(pub) != 3 {
		t.Fatalf("%d published connections", len(pub))
	}
	_, body := do(h, "GET", "/map", nil)
	if n := strings.Count(body, `class="conn"`); n == 0 || n > len(pub) {
		t.Fatalf("%d lines for %d published connections", n, len(pub))
	}
	for _, want := range []string{`class="connbar`, `data-conn="hide-all"`, `data-conn="show-all"`, `data-conn="toggle"`, "hall=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}

	// hide one line: its row is dimmed and offers Show, the others stay drawn
	before := strings.Count(body, `class="conn"`)
	_, one := do(h, "GET", "/map?hc="+strconv.Itoa(pub[0].ID), nil)
	if after := strings.Count(one, `class="conn"`); after != before-1 {
		t.Fatalf("hiding one line: %d -> %d", before, after)
	}
	if !strings.Contains(one, "data-hidden") || !strings.Contains(one, ">Show</a>") {
		t.Error("a hidden connection is marked and can be shown again")
	}

	// hide all: no lines, rows stay in the list; show all brings them back
	_, none := do(h, "GET", "/map?hall=1", nil)
	if strings.Contains(none, `class="conn"`) {
		t.Fatal("hide all must draw no line")
	}
	if !strings.Contains(none, `data-conn="toggle"`) {
		t.Error("the list keeps the connections while their lines are hidden")
	}
	_, some := do(h, "GET", "/map?hall=1&hc="+strconv.Itoa(pub[0].ID), nil)
	if strings.Count(some, `class="conn"`) != 1 {
		t.Fatal("with all hidden, one chosen line is shown")
	}
}

func TestAgentsFindConnectionsThenAcceptAndReject(t *testing.T) {
	be, h := newTestServer(t)
	_, body := do(h, "GET", "/agents", nil)
	for _, want := range []string{"Review results", "No results to review yet", `action="/agents/connection-category"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}

	// Initiate connections search via dialog with concierge
	n := len(be.AllConnections())
	rec, _ := do(h, "POST", "/agents/chat", url.Values{"text": {"find connections"}})
	if rec.Code != 303 {
		t.Fatalf("chat: %d", rec.Code)
	}
	var cands []model.Connection
	for _, k := range be.AllConnections()[n:] {
		cands = append(cands, k)
	}
	if len(cands) == 0 {
		t.Fatal("the builder proposed nothing")
	}
	for _, k := range cands {
		if k.Status != "needs_review" || !k.Generated {
			t.Fatalf("a candidate waits for review: %+v", k)
		}
	}

	// Also add a cohort candidate to verify both are presented together
	do(h, "POST", "/agents/chat", url.Values{"text": {"Silk Road"}})

	_, body = do(h, "GET", "/agents", nil)
	if !strings.Contains(body, "badge-conn") || !strings.Contains(body, "Connection") ||
		!strings.Contains(body, "badge-cohort") || !strings.Contains(body, "Cohort") ||
		!strings.Contains(body, `stroke-dasharray`) {
		t.Fatal("candidates (both cohorts and connections) must be presented together with type indication and drawn on map")
	}
	_, mapBody := do(h, "GET", "/map", nil)
	if strings.Contains(mapBody, cands[0].Description) {
		t.Error("a candidate is not in the Map tab list before it is accepted")
	}

	// Accept connection candidate via unified review form
	do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(cands[0].ID)}, "kind": {"connection"}, "action": {"approve"}})
	if st := statusOf(be.AllConnections(), cands[0].ID); st != "published" {
		t.Fatalf("accepted: %s", st)
	}
	_, mapBody = do(h, "GET", "/map", nil)
	if !strings.Contains(mapBody, cands[0].Description) && !strings.Contains(mapBody, `/map?sel=`) {
		t.Error("an accepted connection shows on the Map tab")
	}
	if len(cands) > 1 {
		do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(cands[1].ID)}, "kind": {"connection"}, "action": {"reject"}})
		if st := statusOf(be.AllConnections(), cands[1].ID); st != "rejected" {
			t.Fatalf("rejected: %s", st)
		}
	}
	if rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {"x"}, "kind": {"connection"}, "action": {"approve"}}); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {"1"}, "kind": {"connection"}, "action": {"nope"}}); rec.Code != 400 {
		t.Fatalf("bad action: %d", rec.Code)
	}
}

func TestAgentsFindConnectionsAllAndNewCategory(t *testing.T) {
	be, h := newTestServer(t)
	n := len(be.AllConnections())
	do(h, "POST", "/agents/chat", url.Values{"text": {"connect cohorts"}})
	if len(be.AllConnections()) == n {
		t.Fatal("chat message requesting connections must start a search")
	}
	rec, _ := do(h, "POST", "/agents/connection-category", url.Values{"slug": {"trade-route"}, "name": {"Trade route"}, "colour": {"#112233"}, "directed": {"1"}})
	if rec.Code != 303 || strings.Contains(rec.Header().Get("Location"), "Could+not") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
	}
	found := false
	for _, c := range be.ConnCategories() {
		found = found || c.Slug == "trade-route" && c.Colour == "#112233"
	}
	if !found {
		t.Fatal("the category was not saved")
	}
	rec, _ = do(h, "POST", "/agents/connection-category", url.Values{"slug": {"trade-route"}, "name": {"Again"}})
	if !strings.Contains(rec.Header().Get("Location"), "Could+not") {
		t.Fatal("a duplicate slug is refused with a notice")
	}
}

func TestDuplicateConnectionReplaceRejectDelete(t *testing.T) {
	be, h := newTestServer(t)
	cs := be.Cohorts()
	if len(cs) < 2 {
		t.Fatal("need at least 2 cohorts")
	}
	pubID, err := be.SaveConnection("alice", model.Connection{
		From: cs[0].ID, To: cs[1].ID, Direction: "forward", Category: "cause",
		Description: "Old desc", Effect: "Old effect",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Asking to connect cohorts creates a candidate; for the existing pair it is marked DuplicateOf
	do(h, "POST", "/agents/chat", url.Values{"text": {"find connections"}})
	var dupCand model.Connection
	for _, k := range be.AllConnections() {
		if k.Status == "needs_review" && k.DuplicateOf == pubID {
			dupCand = k
			break
		}
	}
	if dupCand.ID == 0 {
		t.Fatalf("expected a duplicate connection candidate for published connection %d", pubID)
	}

	_, body := do(h, "GET", "/agents", nil)
	if !strings.Contains(body, "view the existing connection #"+strconv.Itoa(pubID)) || !strings.Contains(body, `value="replace"`) {
		t.Fatal("duplicate connection candidate must show already existed link and Replace button")
	}

	// Replace overwrites the published connection and removes the candidate
	rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(dupCand.ID)}, "kind": {"connection"}, "action": {"replace"}})
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "replaced") {
		t.Fatalf("replace failed: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if statusOf(be.AllConnections(), dupCand.ID) != "" {
		t.Fatal("duplicate connection candidate must be removed after replace")
	}
	var updated model.Connection
	for _, k := range be.AllConnections() {
		if k.ID == pubID {
			updated = k
			break
		}
	}
	if updated.Description == "Old desc" || updated.Category != dupCand.Category {
		t.Fatalf("published connection was not overwritten: %+v", updated)
	}
}

func statusOf(all []model.Connection, id int) string {
	for _, k := range all {
		if k.ID == id {
			return k.Status
		}
	}
	return ""
}
