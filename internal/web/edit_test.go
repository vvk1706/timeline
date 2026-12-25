package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"chronomap/data/naturalearth"
	"chronomap/internal/model"
)

func itoa(n int) string { return strconv.Itoa(n) }

func connOf(from, to int) model.Connection {
	return model.Connection{From: from, To: to, Category: "cause", Description: "d", Effect: "e"}
}

func newPost(target string, form url.Values) *http.Request {
	req := httptest.NewRequest("POST", target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEditTabHasMapLayoutAndTab(t *testing.T) {
	_, h := newTestServer(t)
	rec, body := do(h, "GET", "/edit", nil)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	for _, want := range []string{`href="/edit" class="active"`, `<svg class="map"`, `action="/edit" class="query"`,
		`name="cat" value="war"`, "Matching cohorts (75)", "Editing as <b>local-editor</b>", "Choose a cohort on the map"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(body, "<script") != 3 {
		t.Error("the Edit tab must load the same three external scripts and no inline script")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("/edit must not be cached")
	}
	// marker and list links stay on the Edit tab
	if !strings.Contains(body, `href="/edit?sel=`) || strings.Contains(body, `class="pt" href="/map`) {
		t.Error("markers and rows must link to /edit")
	}
	_, mp := do(h, "GET", "/map", nil)
	if !strings.Contains(mp, `href="/edit"`) {
		t.Error("Map tab must link to the Edit tab")
	}
}

func TestEditSelectShowsFormWithTag(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/edit?sel=1", nil)
	for _, want := range []string{`action="/edit/cohort/save"`, `name="title"`, "Not edited by hand.", `action="/edit/cohort/delete"`,
		`name="confirm"`, "Add a connection"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestEditCohortCreateTagsAndShowsEditor(t *testing.T) {
	be, h := newTestServer(t)
	ents, locs := be.Entities(), be.Locations()
	form := url.Values{"title": {"Hand made"}, "summary": {"A cohort typed by a person."}, "category": {"other"},
		"year": {"1500"}, "significance": {"40"}, "source": {"https://example.org/x"},
		"ent": {itoa(ents[0].ID)}, "loc": {itoa(locs[0].ID)}, "back": {"f=1"}}
	rec, _ := do(h, "POST", "/edit/cohort/save", form)
	if rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Path != "/edit" || loc.Query().Get("sel") == "" || loc.Query().Get("f") != "1" || !strings.Contains(loc.Query().Get("notice"), "local-editor") {
		t.Fatalf("redirect %s", loc)
	}
	_, page := do(h, "GET", loc.RequestURI(), nil)
	for _, want := range []string{"Edit cohort #", "Hand made", "Last edited by hand: <b>local-editor</b>", "Saved cohort Hand made"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	// the Map tab shows the tag on the card as well
	_, card := do(h, "GET", "/map?sel="+loc.Query().Get("sel"), nil)
	if !strings.Contains(card, "Edited by local-editor at") {
		t.Error("map card must carry the manual edit tag")
	}
}

func TestEditCohortDuplicateIsRefusedAndFormKept(t *testing.T) {
	be, h := newTestServer(t)
	c := be.Cohorts()[0]
	ents, locs := be.Entities(), be.Locations()
	form := url.Values{"title": {c.Title}, "summary": {"x"}, "category": {"other"}, "year": {itoa(c.Year)},
		"source": {"https://e.org"}, "ent": {itoa(ents[0].ID)}, "loc": {itoa(locs[0].ID)}}
	rec, body := do(h, "POST", "/edit/cohort/save", form)
	if rec.Code != 422 || !strings.Contains(body, "Not saved:") || !strings.Contains(body, "already has this title and year") {
		t.Fatalf("%d", rec.Code)
	}
	if !strings.Contains(body, `value="`+c.Title+`"`) {
		t.Error("the typed values must stay in the form")
	}
}

func TestEditCohortDeleteChecksConnections(t *testing.T) {
	be, h := newTestServer(t)
	cs := be.Cohorts()
	a, b := cs[0], cs[1]
	if _, err := be.SaveConnection("x", connOf(a.ID, b.ID)); err != nil {
		t.Fatal(err)
	}
	// connections of the cohort are listed on its page
	_, page := do(h, "GET", "/edit?sel="+itoa(a.ID), nil)
	if !strings.Contains(page, "Connections (1)") || !strings.Contains(page, `name="with_connections"`) {
		t.Error("the cohort page must list its connection and offer to delete it along")
	}
	// no confirmation: refused
	rec, body := do(h, "POST", "/edit/cohort/delete", url.Values{"id": {itoa(a.ID)}})
	if rec.Code != 409 || !strings.Contains(body, "tick the confirmation box") {
		t.Fatalf("%d", rec.Code)
	}
	// confirmed, but the cohort still has a connection: refused with the reason
	rec, body = do(h, "POST", "/edit/cohort/delete", url.Values{"id": {itoa(a.ID)}, "confirm": {"yes"}})
	if rec.Code != 409 || !strings.Contains(body, "has 1 connections") {
		t.Fatalf("%d %s", rec.Code, body[:200])
	}
	if _, ok := be.Cohort(a.ID); !ok {
		t.Fatal("refused delete must keep the cohort")
	}
	// with the connections: done
	rec, _ = do(h, "POST", "/edit/cohort/delete", url.Values{"id": {itoa(a.ID)}, "confirm": {"yes"}, "with_connections": {"yes"}})
	if rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	if _, ok := be.Cohort(a.ID); ok {
		t.Fatal("cohort must be gone")
	}
	if len(be.Connections(b.ID)) != 0 {
		t.Fatal("its connection must be gone too")
	}
}

func TestEditConnectionCreateEditDelete(t *testing.T) {
	be, h := newTestServer(t)
	cs := be.Cohorts()
	a, b := cs[0], cs[1]
	form := url.Values{"sel": {itoa(a.ID)}, "role": {"from"}, "other": {itoa(b.ID)}, "direction": {"forward"}, "category": {"cause"},
		"description": {"d"}, "effect": {"e"}}
	if rec, _ := do(h, "POST", "/edit/connection/save", form); rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	ks := be.Connections(a.ID)
	if len(ks) != 1 || ks[0].EditedBy != "local-editor" || ks[0].EditedAt.IsZero() || ks[0].From != a.ID || ks[0].To != b.ID {
		t.Fatalf("%+v", ks)
	}
	// the same pair and category again is a conflict
	rec, body := do(h, "POST", "/edit/connection/save", form)
	if rec.Code != 422 || !strings.Contains(body, "already links these cohorts") {
		t.Fatalf("%d", rec.Code)
	}
	// edit it from the other end
	_, page := do(h, "GET", "/edit?sel="+itoa(b.ID)+"&do=connection&id="+itoa(ks[0].ID), nil)
	if !strings.Contains(page, "Edit connection #") || !strings.Contains(page, `value="to" selected`) {
		t.Error("the connection form must know that this cohort is the to end")
	}
	// delete
	if rec, _ := do(h, "POST", "/edit/connection/delete", url.Values{"id": {itoa(ks[0].ID)}, "confirm": {"yes"}}); rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	if len(be.Connections(a.ID)) != 0 {
		t.Fatal("connection must be gone")
	}
}

func TestEditEntityAndLocationCRUDWithUsageCheck(t *testing.T) {
	be, h := newTestServer(t)
	rec, _ := do(h, "POST", "/edit/entity/save", url.Values{"kind": {"person"}, "name": {"Ada Test"}, "description": {"d"}, "significance": {"5"}})
	if rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	var id int
	for _, e := range be.Entities() {
		if e.Name == "Ada Test" {
			id = e.ID
			if e.EditedBy != "local-editor" || e.EditedAt.IsZero() {
				t.Fatalf("entity not tagged: %+v", e)
			}
		}
	}
	if id == 0 {
		t.Fatal("entity not created")
	}
	if rec, body := do(h, "POST", "/edit/entity/save", url.Values{"kind": {"person"}, "name": {"ada test"}}); rec.Code != 422 || !strings.Contains(body, "already exists") {
		t.Fatalf("duplicate entity: %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/edit/entity/delete", url.Values{"id": {itoa(id)}, "confirm": {"yes"}}); rec.Code != 303 {
		t.Fatalf("delete unused entity: %d", rec.Code)
	}
	// an entity that cohorts use cannot be deleted
	used := be.Cohorts()[0].Entities[0].ID
	rec, body := do(h, "POST", "/edit/entity/delete", url.Values{"id": {itoa(used)}, "confirm": {"yes"}})
	if rec.Code != 409 || !strings.Contains(body, "is used by") {
		t.Fatalf("delete used entity: %d", rec.Code)
	}
	// location with a point
	rec, _ = do(h, "POST", "/edit/location/save", url.Values{"kind": {"city"}, "name": {"Testville"}, "lon": {"10.5"}, "lat": {"50.25"}, "precision": {"exact"}})
	if rec.Code != 303 {
		t.Fatalf("%d", rec.Code)
	}
	found := false
	for _, l := range be.Locations() {
		if l.Name == "Testville" {
			found = l.HasGeo && l.Lon == 10.5 && l.Lat == 50.25 && l.EditedBy == "local-editor"
		}
	}
	if !found {
		t.Fatal("location not stored with its point and tag")
	}
	if rec, body := do(h, "POST", "/edit/location/save", url.Values{"kind": {"city"}, "name": {"X"}, "lon": {"abc"}, "lat": {"1"}}); rec.Code != 422 || !strings.Contains(body, "must be numbers") {
		t.Fatalf("bad lon: %d", rec.Code)
	}
	_, page := do(h, "GET", "/edit?do=location&dq=testv", nil)
	if !strings.Contains(page, "Testville") || !strings.Contains(page, "Showing 1 of") {
		t.Error("location list search")
	}
}

func TestEditUsesConfiguredEditorAndRefusesCrossSitePosts(t *testing.T) {
	be, _ := newTestServer(t)
	s, err := New(be, naturalearth.Countries)
	if err != nil {
		t.Fatal(err)
	}
	s.SetEditor("  alice ")
	h := s.Handler()
	if rec, _ := do(h, "POST", "/edit/entity/save", url.Values{"kind": {"person"}, "name": {"By Alice"}}); rec.Code != 303 {
		t.Fatal(rec.Code)
	}
	for _, e := range be.Entities() {
		if e.Name == "By Alice" && e.EditedBy != "alice" {
			t.Fatalf("tag %q", e.EditedBy)
		}
	}
	req := newPost("/edit/entity/save", url.Values{"kind": {"person"}, "name": {"Evil"}})
	req.Header.Set("Origin", "http://evil.example")
	rec := serve(h, req)
	if rec.Code != 403 {
		t.Fatalf("cross-site post: %d", rec.Code)
	}
	for _, e := range be.Entities() {
		if e.Name == "Evil" {
			t.Fatal("cross-site post must not write")
		}
	}
	if rec, _ := do(h, "GET", "/edit/entity/save", nil); rec.Code != 405 {
		t.Errorf("GET save -> %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/edit/nothing/save", url.Values{}); rec.Code != 404 {
		t.Errorf("unknown kind -> %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/edit/entity/delete", url.Values{"id": {"x"}}); rec.Code != 400 {
		t.Errorf("bad id -> %d", rec.Code)
	}
}
