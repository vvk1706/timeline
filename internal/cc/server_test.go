package cc_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"chronomap/internal/cc"
	"chronomap/internal/model"
)

func TestCommandCentreRoutes(t *testing.T) {
	be := cc.NewMockBackend()
	srv, err := cc.NewServer(be)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	handler := srv.Handler()

	// 1. Root redirect to /data
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/data" {
		t.Errorf("GET /: got status %d, loc %q; want 303 /data", rec.Code, rec.Header().Get("Location"))
	}

	// 2. Health check
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/healthz", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Errorf("GET /healthz: got %d %q", rec.Code, rec.Body.String())
	}

	// 3. Data tab
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/data", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /data: status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, expected := range []string{"Entities Dictionary", "Locations Dictionary", "Cohorts", "Connections", "Snapshots", "No snapshots found."} {
		if !strings.Contains(body, expected) {
			t.Errorf("GET /data: missing %q", expected)
		}
	}

	// 4. Data tab with record full card selection
	ents := be.Entities()
	if len(ents) > 0 {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/data?sel_type=entity&sel_id=1", nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Entity Card #1") {
			t.Errorf("GET /data?sel_type=entity&sel_id=1: card not rendered")
		}
	}

	// 5. Events tab
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/events", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /events: status %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "Kafka Events Stream") {
		t.Errorf("GET /events: missing Kafka Events Stream")
	}

	// 6. Events tab with event selection
	events := be.Events()
	if len(events) > 0 {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/events?sel="+events[0].ID, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event Card") {
			t.Errorf("GET /events?sel=...: card not rendered")
		}
	}

	// 7. Agents tab: indicators (name, health, tokens) instead of the mock panel
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/agents", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Stage 1 Mock") {
		t.Errorf("GET /agents: status %d or mock panel still shown", rec.Code)
	}
	for _, expected := range []string{"concierge", "researcher", "resolver", "Online", "Offline", "Tokens consumed", "12400"} {
		if !strings.Contains(rec.Body.String(), expected) {
			t.Errorf("GET /agents: missing indicator text %q", expected)
		}
	}
	// the three tables below the dialogs table, with the columns of their database tables
	body = rec.Body.String()
	pos := strings.Index(body, `id="dialogs"`)
	for _, expected := range []string{`id="conversations"`, "<h2>Conversations</h2>", `id="conversation-messages"`, "<h2>Conversations messages</h2>",
		"completion_tokens", `id="agent-logs"`, "<h2>Agents Logs</h2>", "job.finished", "last_message_at"} {
		i := strings.Index(body, expected)
		if i < 0 || i < pos {
			t.Errorf("GET /agents: %q missing or above the dialogs table", expected)
		}
	}

	// 7b. Agents tab: completed dialogs table, and a dialog opened with its messages
	body = rec.Body.String()
	for _, expected := range []string{"Dialogs", "completed dialogs stored", "Silk Road trade"} {
		if !strings.Contains(body, expected) {
			t.Errorf("GET /agents: missing %q", expected)
		}
	}
	dialogs := be.Dialogs()
	if len(dialogs) == 0 {
		t.Fatal("mock has no dialog")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/agents?sel="+dialogs[0].ID, nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `id="dialog-card"`) || !strings.Contains(rec.Body.String(), "Research: Silk Road trade") {
		t.Errorf("GET /agents?sel=...: dialog not rendered")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/agents?sel=nope", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `id="dialog-card"`) {
		t.Errorf("an unknown dialog must show no card")
	}

	// 8. Controls tab (mock)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/controls", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Stage 1 Mock") || !strings.Contains(rec.Body.String(), "System &amp; Pipeline Controls") {
		t.Errorf("GET /controls: mock not rendered properly")
	}

	// 9. Controls tab: the Edit Enabled switch
	if !strings.Contains(rec.Body.String(), "Edit Enabled") || !strings.Contains(rec.Body.String(), "Disable editing") || !strings.Contains(rec.Body.String(), "Enabled</span>") {
		t.Errorf("GET /controls: switch missing or not on by default")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/controls/edit", strings.NewReader("enabled=off"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || be.EditEnabled() {
		t.Errorf("POST /controls/edit off: %d, enabled=%v", rec.Code, be.EditEnabled())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/controls?notice=Editing+in+web+is+now+disabled.", nil))
	if !strings.Contains(rec.Body.String(), "Enable editing") || !strings.Contains(rec.Body.String(), "Disabled</span>") || !strings.Contains(rec.Body.String(), "now disabled") {
		t.Errorf("GET /controls after disabling: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/controls/edit", strings.NewReader("enabled=on"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if !be.EditEnabled() {
		t.Error("POST /controls/edit on did not enable editing")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/controls/edit", strings.NewReader("enabled=off"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://evil.example")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !be.EditEnabled() {
		t.Errorf("cross-site POST must be refused: %d", rec.Code)
	}
}

func TestDataTabListsSnapshots(t *testing.T) {
	be := cc.NewMockBackend()
	b := be.Mock()
	q := model.ParseQuery(url.Values{"f": {"1"}, "cat": {"war"}, "q": {"silk"}})
	id, err := b.SaveSnapshot("alice", "Silk and war", "talk", q)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := cc.NewServer(be)
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string) string {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", target, rec.Code)
		}
		return rec.Body.String()
	}
	body := get("/data")
	for _, want := range []string{"Silk and war", "talk", "alice", "categories: war", "text: silk"} {
		if !strings.Contains(body, want) {
			t.Errorf("Data tab lacks %q", want)
		}
	}
	card := get("/data?sel_type=snapshot&sel_id=" + strconv.Itoa(id))
	if !strings.Contains(card, "Snapshot Card #"+strconv.Itoa(id)) || !strings.Contains(card, "cat=war") {
		t.Error("the snapshot card must show the stored filters")
	}
}
