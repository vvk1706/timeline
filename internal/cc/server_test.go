package cc_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chronomap/internal/cc"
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
	for _, expected := range []string{"Entities Dictionary", "Locations Dictionary", "Cohorts", "Connections"} {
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

	// 7. Agents tab (mock)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/agents", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Stage 1 Mock") || !strings.Contains(rec.Body.String(), "Agents Status") {
		t.Errorf("GET /agents: mock not rendered properly")
	}

	// 8. Controls tab (mock)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/controls", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Stage 1 Mock") || !strings.Contains(rec.Body.String(), "System &amp; Pipeline Controls") {
		t.Errorf("GET /controls: mock not rendered properly")
	}
}
