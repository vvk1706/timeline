package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var regexpStamp = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`)

func mustParse(q string) url.Values {
	v, _ := url.ParseQuery(q)
	return v
}

const snapFilters = "f=1&cat=war&ent=Rome&from=-500&to=200&q=silk"

func TestMapHasSnapshotButtonsAndWindow(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?"+snapFilters, nil)
	for _, want := range []string{`data-snap="save"`, ">Snapshot</a>", `data-snap="load"`, ">Load Snapshot</a>", `<dialog id="snapwin"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Map tab lacks %q", want)
		}
	}
	if !strings.Contains(body, "/map/snapshot/save?") || !strings.Contains(body, "ent=Rome") {
		t.Error("the Snapshot link must carry the filters applied")
	}
}

func TestSnapshotSaveWindowDefaultsNameToTimestamp(t *testing.T) {
	_, h := newTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/map/snapshot/save?"+snapFilters, nil)
	req.Header.Set("X-Requested-With", "fetch")
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "<html") {
		t.Fatalf("a fetched window is a fragment: %d", rec.Code)
	}
	ts := regexpStamp.FindString(body)
	if ts == "" {
		t.Errorf("the name must default to a timestamp: %s", body)
	}
	for _, want := range []string{`name="name"`, `name="description"`, `name="ent" value="Rome"`, `name="from" value="-500"`, `name="cat" value="war"`, "Save", "Cancel"} {
		if !strings.Contains(body, want) {
			t.Errorf("save window lacks %q", want)
		}
	}
	// without script the same form is a page of its own
	_, page := do(h, "GET", "/map/snapshot/save?"+snapFilters, nil)
	if !strings.Contains(page, "<html") || !strings.Contains(page, `name="description"`) {
		t.Error("the save window must work as a page")
	}
}

func TestSnapshotIsSavedListedAndRestored(t *testing.T) {
	be, h := newTestServer(t)
	form := url.Values{"name": {"Rome and silk"}, "description": {"for the talk"}}
	for k, v := range mustParse(snapFilters) {
		form[k] = v
	}
	form.Set("cs", "ignored")
	rec, _ := do(h, "POST", "/map/snapshot/save", form)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/map?") {
		t.Fatalf("without script a save goes back to the Map tab: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	snaps := be.Snapshots()
	if len(snaps) != 1 || snaps[0].Name != "Rome and silk" || snaps[0].Description != "for the talk" || snaps[0].CreatedBy != DefaultEditor {
		t.Fatalf("%+v", snaps)
	}
	if snaps[0].Filters.Get("cs") != "" || snaps[0].Filters.Get("ent") != "Rome" || snaps[0].Filters.Get("from") != "-500" {
		t.Fatalf("the filters are saved, the list search is not: %v", snaps[0].Filters)
	}

	_, body := do(h, "GET", "/map/snapshot/load", nil)
	for _, want := range []string{"Load snapshot", "Rome and silk", "for the talk", "entities: Rome", "time: 500 BCE - 200", "text: silk"} {
		if !strings.Contains(body, want) {
			t.Errorf("load window lacks %q", want)
		}
	}
	href := snaps[0].Href()
	if !strings.Contains(body, strings.ReplaceAll(href, "&", "&amp;")) {
		t.Errorf("load window must link to %s", href)
	}
	// the link restores the filters: the Map tab shows the chips again
	_, restored := do(h, "GET", href, nil)
	if !strings.Contains(restored, "entities: Rome") || !strings.Contains(restored, "time: 500 BCE - 200") {
		t.Error("the restored Map tab must show the saved filters")
	}
}

func TestSnapshotSaveFetchedAnswers204AndEmptyNameIsTimestamp(t *testing.T) {
	be, h := newTestServer(t)
	form := url.Values{"name": {"  "}, "f": {"1"}, "cat": {"war"}}
	req := httptest.NewRequest("POST", "/map/snapshot/save", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "fetch")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("%d", rec.Code)
	}
	s := be.Snapshots()
	if len(s) != 1 || !regexpStamp.MatchString(s[0].Name) {
		t.Fatalf("an empty name becomes the timestamp: %+v", s)
	}
}

func TestSnapshotSaveRefusalShowsTheWindowAgain(t *testing.T) {
	be, h := newTestServer(t)
	form := url.Values{"name": {strings.Repeat("x", 201)}, "description": {"keep me"}, "f": {"1"}}
	req := httptest.NewRequest("POST", "/map/snapshot/save", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "fetch")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Not saved:") || !strings.Contains(rec.Body.String(), "keep me") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(be.Snapshots()) != 0 {
		t.Error("a refused snapshot must not be stored")
	}
}

func TestSnapshotSaveRefusesOtherSites(t *testing.T) {
	_, h := newTestServer(t)
	req := httptest.NewRequest("POST", "/map/snapshot/save", strings.NewReader("f=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("%d", rec.Code)
	}
}

func TestLoadSnapshotWindowWhenThereAreNone(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map/snapshot/load", nil)
	if !strings.Contains(body, "There are no snapshots yet") {
		t.Error(body)
	}
}

func TestMapJSWiresTheSnapshotWindows(t *testing.T) {
	_, h := newTestServer(t)
	_, js := do(h, "GET", "/static/map.js", nil)
	for _, want := range []string{"snapwin", "/map/snapshot/", "data-snap"} {
		if !strings.Contains(js, want) {
			t.Errorf("map.js lacks %q", want)
		}
	}
}
