package web

import (
	"chronomap/internal/model"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestMapListsCarryEditHooksOnlyWhileEditingIsOn(t *testing.T) {
	be, h := newTestServer(t)
	_, body := do(h, "GET", "/map?sel=1", nil)
	for _, want := range []string{`data-edit="category" data-key="war"`, `data-edit="entity" data-key=`, `data-edit="location" data-key=`,
		`data-edit="cohort" data-key="1"`, `data-edit="connection"`, `<dialog id="editwin"`} {
		if want == `data-edit="connection"` {
			if len(be.Connections(1)) == 0 {
				continue
			}
		}
		if !strings.Contains(body, want) {
			t.Errorf("editing on: missing %q", want)
		}
	}
	be.SetEditEnabled(false)
	_, body = do(h, "GET", "/map?sel=1", nil)
	if strings.Contains(body, "data-edit") || strings.Contains(body, "editwin") {
		t.Error("editing off: the page must carry no edit hooks and no window")
	}
}

func TestPopupFormHasEveryComponentAndThreeOptions(t *testing.T) {
	be, h := newTestServer(t)
	ent, loc := be.Entities()[0], be.Locations()[0]
	if _, err := be.SaveConnection("x", connOf(1, 2)); err != nil {
		t.Fatal(err)
	}
	kk := be.Connections(1)[0]
	cases := []struct {
		target string
		want   []string
	}{
		{"/map/edit?kind=category&id=war", []string{`action="/map/edit/category/save"`, `name="name"`, `name="description"`, `name="colour"`, `name="glyph"`, `name="sort_order"`}},
		{"/map/edit?kind=entity&id=" + itoa(ent.ID), []string{`action="/map/edit/entity/save"`, `name="name"`, `name="kind"`, `name="description"`, `name="start_year"`, `name="end_year"`, `name="significance"`}},
		{"/map/edit?kind=location&id=" + itoa(loc.ID), []string{`action="/map/edit/location/save"`, `name="name"`, `name="kind"`, `name="lon"`, `name="lat"`, `name="precision"`, `name="significance"`}},
		{"/map/edit?kind=cohort&id=1", []string{`action="/map/edit/cohort/save"`, `name="title"`, `name="summary"`, `name="category"`, `name="year"`, `name="year_to"`, `name="significance"`, `name="source"`, `name="ent"`, ` name="ents"`, `name="loc"`, ` name="locs"`}},
		{"/map/edit?kind=connection&sel=1&id=" + itoa(kk.ID), []string{`action="/map/edit/connection/save"`, `name="role"`, `name="direction"`, `name="other"`, `name="category"`, `name="description"`, `name="effect"`, `name="effect_reverse"`}},
	}
	for _, c := range cases {
		rec, body := do(h, "GET", c.target, nil)
		if rec.Code != 200 {
			t.Errorf("%s: %d", c.target, rec.Code)
			continue
		}
		for _, w := range append(c.want, `>Save</button>`, `>Cancel</button>`, `>Delete</button>`) {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q", c.target, w)
			}
		}
	}
	if rec, _ := do(h, "GET", "/map/edit?kind=entity&id=999999", nil); rec.Code != 404 {
		t.Errorf("unknown row: %d", rec.Code)
	}
	if rec, _ := do(h, "GET", "/map/edit?kind=bogus&id=1", nil); rec.Code != 404 {
		t.Errorf("unknown kind: %d", rec.Code)
	}
}

func TestPopupSaveChangesEveryKindAndRefusalKeepsTheWindow(t *testing.T) {
	be, h := newTestServer(t)

	// category
	rec, _ := do(h, "POST", "/map/edit/category/save", url.Values{"slug": {"war"}, "name": {"Wars"}, "description": {"battles"},
		"colour": {"#112233"}, "glyph": {"star"}, "sort_order": {"3"}})
	if rec.Code != 204 {
		t.Fatalf("category save: %d", rec.Code)
	}
	var war = be.Categories()
	found := false
	for _, c := range war {
		if c.Slug == "war" {
			found = c.Name == "Wars" && c.Colour == "#112233" && c.Glyph == "star" && c.Description == "battles" && c.SortOrder == 3
		}
	}
	if !found {
		t.Error("category not changed")
	}
	if rec, body := do(h, "POST", "/map/edit/category/save", url.Values{"slug": {"war"}, "name": {" "}}); rec.Code != 422 || !strings.Contains(body, "Not saved") {
		t.Errorf("empty category name: %d", rec.Code)
	}

	// entity
	ent := be.Entities()[0]
	rec, _ = do(h, "POST", "/map/edit/entity/save", url.Values{"id": {itoa(ent.ID)}, "name": {"Renamed Entity"}, "kind": {"person"}, "significance": {"7"}})
	if rec.Code != 204 {
		t.Fatalf("entity save: %d", rec.Code)
	}
	for _, e := range be.Entities() {
		if e.ID == ent.ID && (e.Name != "Renamed Entity" || e.EditedBy != DefaultEditor) {
			t.Errorf("entity: %+v", e)
		}
	}

	// location with a bad longitude: refused, the window comes back with what was typed
	loc := be.Locations()[0]
	rec, body := do(h, "POST", "/map/edit/location/save", url.Values{"id": {itoa(loc.ID)}, "name": {"Typed Name"}, "kind": {"city"}, "lon": {"abc"}, "lat": {"1"}})
	if rec.Code != 422 || !strings.Contains(body, "must be numbers") || !strings.Contains(body, `value="Typed Name"`) || !strings.Contains(body, ">Delete</button>") {
		t.Errorf("location refusal: %d %.200s", rec.Code, body)
	}

	// cohort
	c1, _ := be.Cohort(1)
	f := url.Values{"id": {"1"}, "title": {"New Title"}, "summary": {c1.Summary}, "category": {c1.Category}, "year": {itoa(c1.Year)},
		"significance": {"50"}, "ent": {itoa(c1.Entities[0].ID)}, "loc": {itoa(c1.Locations[0].ID)}}
	if rec, _ := do(h, "POST", "/map/edit/cohort/save", f); rec.Code != 204 {
		t.Fatalf("cohort save: %d", rec.Code)
	}
	if c, _ := be.Cohort(1); c.Title != "New Title" || c.EditedBy == "" {
		t.Errorf("cohort: %+v", c)
	}
	f.Set("year", "0")
	if rec, body := do(h, "POST", "/map/edit/cohort/save", f); rec.Code != 422 || !strings.Contains(body, "no year 0") {
		t.Errorf("cohort year 0: %d", rec.Code)
	}

	// connection
	if _, err := be.SaveConnection("x", connOf(1, 2)); err != nil {
		t.Fatal(err)
	}
	kk := be.Connections(1)[0]
	rec, _ = do(h, "POST", "/map/edit/connection/save", url.Values{"id": {itoa(kk.ID)}, "sel": {"1"}, "role": {"from"}, "other": {"2"},
		"direction": {"forward"}, "category": {"cause"}, "description": {"changed"}, "effect": {"e"}})
	if rec.Code != 204 || be.Connections(1)[0].Description != "changed" {
		t.Errorf("connection save: %d", rec.Code)
	}
}

func TestPopupDeleteRemovesRowOrRefusesWithReason(t *testing.T) {
	be, h := newTestServer(t)

	// a category that cohorts use is refused, an unused one goes
	if rec, body := do(h, "POST", "/map/edit/category/delete", url.Values{"slug": {"war"}}); rec.Code != 409 || !strings.Contains(body, "Not deleted") {
		t.Errorf("used category: %d %s", rec.Code, body)
	}
	if rec, _ := do(h, "POST", "/map/edit/category/delete", url.Values{"slug": {"other"}}); rec.Code != 409 {
		t.Errorf("category other: %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/map/edit/category/delete", url.Values{"slug": {"migration"}}); rec.Code != 204 {
		t.Errorf("unused category: %d", rec.Code)
	}
	for _, c := range be.Categories() {
		if c.Slug == "migration" {
			t.Error("category migration must be gone")
		}
	}
	// an entity used by a cohort is refused
	c1, _ := be.Cohort(1)
	if rec, _ := do(h, "POST", "/map/edit/entity/delete", url.Values{"id": {itoa(c1.Entities[0].ID)}}); rec.Code != 409 {
		t.Errorf("used entity: %d", rec.Code)
	}
	// a new, unused entity is deleted
	id, _ := be.SaveEntity("x", modelEntity("Lonely"))
	if rec, _ := do(h, "POST", "/map/edit/entity/delete", url.Values{"id": {itoa(id)}}); rec.Code != 204 {
		t.Errorf("unused entity: %d", rec.Code)
	}
	// a cohort with a connection: refused without the flag, deleted with it
	if _, err := be.SaveConnection("x", connOf(1, 2)); err != nil {
		t.Fatal(err)
	}
	if rec, _ := do(h, "POST", "/map/edit/cohort/delete", url.Values{"id": {"1"}}); rec.Code != 409 {
		t.Errorf("cohort with connection: %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/map/edit/cohort/delete", url.Values{"id": {"1"}, "with_connections": {"yes"}}); rec.Code != 204 {
		t.Errorf("cohort with flag: %d", rec.Code)
	}
	if _, ok := be.Cohort(1); ok {
		t.Error("cohort 1 must be gone")
	}
	// a connection
	if _, err := be.SaveConnection("x", connOf(2, 3)); err != nil {
		t.Fatal(err)
	}
	kk := be.Connections(2)[0]
	if rec, _ := do(h, "POST", "/map/edit/connection/delete", url.Values{"id": {itoa(kk.ID)}}); rec.Code != 204 {
		t.Errorf("connection: %d", rec.Code)
	}
	if rec, _ := do(h, "POST", "/map/edit/entity/delete", url.Values{}); rec.Code != 400 {
		t.Errorf("no id: %d", rec.Code)
	}
}

func TestEditingOffRefusesEveryWrite(t *testing.T) {
	be, h := newTestServer(t)
	be.SetEditEnabled(false)
	posts := map[string]url.Values{
		"/map/edit/category/save":     {"slug": {"war"}, "name": {"x"}},
		"/map/edit/entity/delete":     {"id": {"1"}},
		"/map/edit/cohort/save":       {"id": {"1"}},
		"/map/edit/connection/delete": {"id": {"1"}},
	}
	for target, form := range posts {
		if rec, _ := do(h, "POST", target, form); rec.Code != 403 {
			t.Errorf("POST %s with editing off: %d", target, rec.Code)
		}
	}
	if rec, _ := do(h, "GET", "/map/edit?kind=category&id=war", nil); rec.Code != 403 {
		t.Errorf("window with editing off: %d", rec.Code)
	}
	if c, _ := be.Cohort(1); c.EditedBy != "" {
		t.Error("nothing may have changed")
	}
	be.SetEditEnabled(true)
	if rec, _ := do(h, "GET", "/map/edit?kind=category&id=war", nil); rec.Code != 200 {
		t.Errorf("window with editing back on: %d", rec.Code)
	}
}

func TestPopupScriptDoubleClicksListLines(t *testing.T) {
	_, h := newTestServer(t)
	_, js := do(h, "GET", "/static/map.js", nil)
	for _, want := range []string{"'dblclick'", "[data-edit]", "showModal", "/map/edit?", "data-act", "selTimer", "editedCohort", "'/delete'"} {
		if !strings.Contains(js, want) {
			t.Errorf("map.js lacks %q", want)
		}
	}
}

func modelEntity(name string) model.Entity { return model.Entity{Kind: "person", Name: name} }
func itoa(n int) string                    { return strconv.Itoa(n) }
func connOf(from, to int) model.Connection {
	return model.Connection{From: from, To: to, Category: "cause", Description: "d", Effect: "e"}
}
