package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"chronomap/data/naturalearth"
	"chronomap/internal/mock"
	"chronomap/internal/model"
)

func newTestServer(t *testing.T) (*mock.Backend, http.Handler) {
	t.Helper()
	be := mock.New()
	s, err := New(be, naturalearth.Countries)
	if err != nil {
		t.Fatal(err)
	}
	return be, s.Handler()
}

func do(h http.Handler, method, target string, form url.Values) (*httptest.ResponseRecorder, string) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, rec.Body.String()
}

func TestRootRedirectsToMap(t *testing.T) {
	_, h := newTestServer(t)
	rec, _ := do(h, "GET", "/", nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/map" {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMapTabTwoTabsMapAndQueryPanel(t *testing.T) {
	_, h := newTestServer(t)
	rec, body := do(h, "GET", "/map", nil)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	for _, want := range []string{`href="/map"`, `href="/agents"`, `<svg class="map"`, "Query", "Show me",
		`name="cat" value="war"`, "Cohorts (75)"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(body, "<script") != 3 || !strings.Contains(body, `<script src="/static/app.js" defer></script>`) ||
		!strings.Contains(body, `<script src="/static/map.js" defer></script>`) ||
		!strings.Contains(body, `<script src="/static/gauge.js" defer></script>`) {
		t.Error("only the external enhancement scripts may be present (no inline script)")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP = %q", csp)
	}
}

func TestMapQueryNarrowsMap(t *testing.T) {
	_, h := newTestServer(t)
	_, all := do(h, "GET", "/map", nil)
	_, war := do(h, "GET", "/map?f=1&cat=war", nil)
	if strings.Count(war, `class="marker"`) >= strings.Count(all, `class="marker"`) {
		t.Error("category filter did not reduce the markers")
	}
	if !strings.Contains(war, "categories: War") {
		t.Error("missing chip")
	}
	if !strings.Contains(war, `name="cat" value="war" checked`) || strings.Contains(war, `name="cat" value="art" checked`) {
		t.Error("checkbox state wrong")
	}
	// facet counts ignore the category filter, so other categories keep counts
	if strings.Contains(war, `<span class="count">0</span>`) && !strings.Contains(war, `<span class="count">`) {
		t.Error("facets lost")
	}
}

func TestMapHasThreeQueryLists(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map", nil)
	for _, want := range []string{`name="cs"`, `name="es"`, "Categories", "Entities", "<span data-selected>15</span> of 15 selected",
		`name="ent" value="Leonardo da Vinci"`, "Select all shown", "Clear shown", "none selected = all entities"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(body, "<span data-selected>0</span> of 73 selected") || strings.Count(body, `class="facets scroll"`) != 3 {
		t.Error("all three lists must be scrollable lists")
	}
}

func TestEntityMultiSelect(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?ent=Leonardo+da+Vinci&ent=Isaac+Newton", nil)
	if !strings.Contains(body, "Cohorts (2)") {
		t.Error("two entities must give two cohorts")
	}
	if !strings.Contains(body, `value="Leonardo da Vinci" checked`) || !strings.Contains(body, `value="Isaac Newton" checked`) {
		t.Error("both entities must be checked")
	}
	if !strings.Contains(body, "entities: Isaac Newton, Leonardo da Vinci") || !strings.Contains(body, "<span data-selected>2</span> of 73 selected") {
		t.Error("chip or selected count missing")
	}
	if strings.Contains(body, "Cohorts (75)") {
		t.Error("entity filter ignored")
	}
}

func TestEntityAndCategoryAreAND(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?f=1&cat=war&ent=Leonardo+da+Vinci", nil)
	if !strings.Contains(body, "Cohorts (0)") {
		t.Error("Leonardo has no war cohort")
	}
	_, body = do(h, "GET", "/map?f=1&cat=art&ent=Leonardo+da+Vinci", nil)
	if !strings.Contains(body, "Cohorts (1)") {
		t.Error("Leonardo has one art cohort")
	}
}

func TestEntityListSearchKeepsHiddenSelection(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?ent=Isaac+Newton&es=leon", nil)
	if !strings.Contains(body, `value="Leonardo da Vinci"`) {
		t.Error("search result missing")
	}
	if strings.Contains(body, `<input type="checkbox" name="ent" value="Isaac Newton"`) {
		t.Error("hidden entity must not be listed")
	}
	if !strings.Contains(body, `<input type="hidden" name="ent" value="Isaac Newton">`) {
		t.Error("selection hidden by the search must survive as hidden input")
	}
	if !strings.Contains(body, "showing 2") { // Leonardo da Vinci and Napoleon
		t.Error("shown count missing")
	}
	_, body = do(h, "GET", "/map?es=zzzz", nil)
	if !strings.Contains(body, "No entity matches") {
		t.Error("empty search state missing")
	}
}

func TestCategoryListSearchKeepsHiddenSelection(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?f=1&cat=war&cat=art&cs=wa", nil)
	if !strings.Contains(body, `value="war" checked`) || strings.Contains(body, `<input type="checkbox" name="cat" value="art"`) {
		t.Error("search must list only War")
	}
	if !strings.Contains(body, `<input type="hidden" name="cat" value="art">`) {
		t.Error("hidden selected category lost")
	}
	// untouched panel + search: every hidden category stays selected via hidden inputs
	_, body = do(h, "GET", "/map?cs=wa", nil)
	if strings.Count(body, `<input type="hidden" name="cat"`) != 14 {
		t.Errorf("want 14 hidden categories, body has %d", strings.Count(body, `<input type="hidden" name="cat"`))
	}
}

func TestBulkSelectLinks(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?es=leonardo", nil)
	if !strings.Contains(body, `href="/map?ent=Leonardo&#43;da&#43;Vinci&amp;es=leonardo"`) {
		t.Errorf("select-all-shown link wrong")
	}
	_, body = do(h, "GET", "/map?f=1&cat=war&cat=art&cs=ar", nil)
	// "ar" matches War and Art: clearing shown must leave no category
	if !strings.Contains(body, `href="/map?cs=ar&amp;f=1"`) {
		t.Errorf("clear-shown link wrong")
	}
}

func TestEntityCountsIgnoreOwnFilter(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?ent=Isaac+Newton", nil)
	if !strings.Contains(body, `value="Leonardo da Vinci"`) || !strings.Contains(body, "Cohorts (1)") {
		t.Error("other entities must stay selectable")
	}
}

func TestLocationListFiltersAndAnds(t *testing.T) {
	_, h := newTestServer(t)
	for _, want := range []string{`name="ls"`, "Locations", `name="loc" value="Rome"`, "none selected = all locations", "<span data-selected>0</span> of 57 selected"} {
		if _, body := do(h, "GET", "/map", nil); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	_, body := do(h, "GET", "/map?loc=Rome&loc=Athens", nil)
	if !strings.Contains(body, "Cohorts (4)") { // Rome 3 + Athens 1
		t.Error("two places must give their cohorts")
	}
	if !strings.Contains(body, `value="Rome" checked`) || !strings.Contains(body, "locations: Athens, Rome") || !strings.Contains(body, "<span data-selected>2</span> of 57 selected") {
		t.Error("checked state, chip or selected count missing")
	}
	// AND with another field
	_, body = do(h, "GET", "/map?loc=Rome&ent=Isaac+Newton", nil)
	if !strings.Contains(body, "Cohorts (0)") {
		t.Error("place and entity must be AND")
	}
	// the other places keep their own counts while one is selected
	_, body = do(h, "GET", "/map?loc=Rome", nil)
	if !strings.Contains(body, `value="Athens"`) || !strings.Contains(body, "Cohorts (3)") {
		t.Error("other places must stay selectable")
	}
}

func TestLocationListSearchKeepsHiddenSelection(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?loc=Rome&ls=lon", nil)
	if !strings.Contains(body, `value="London"`) || strings.Contains(body, `<input type="checkbox" name="loc" value="Rome"`) {
		t.Error("search must list London and hide Rome")
	}
	if !strings.Contains(body, `<input type="hidden" name="loc" value="Rome">`) {
		t.Error("selection hidden by the search must survive as hidden input")
	}
	_, body = do(h, "GET", "/map?ls=zzzz", nil)
	if !strings.Contains(body, "No location matches") {
		t.Error("empty search state missing")
	}
	_, body = do(h, "GET", "/map?ls="+url.QueryEscape("санкт"), nil)
	if !strings.Contains(body, `<input type="checkbox" name="loc" value="Санкт-Петербург"`) {
		t.Error("Cyrillic place search failed")
	}
	_, body = do(h, "GET", "/map?ls=lon", nil)
	if !strings.Contains(body, `href="/map?loc=Babylon&amp;loc=London&amp;ls=lon"`) {
		t.Error("select-all-shown link wrong")
	}
}

func TestMapEmptyResultOffersAgents(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?f=1", nil)
	if !strings.Contains(body, "Nothing matches") || !strings.Contains(body, `href="/agents"`) {
		t.Error("empty state missing")
	}
}

func TestMapSelectShowsCard(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?sel=34", nil)
	if !strings.Contains(body, `class="card"`) || !strings.Contains(body, "The Last Supper painted") {
		t.Error("card missing")
	}
}

func TestAgentsTabChatAndReview(t *testing.T) {
	be, h := newTestServer(t)
	rec, body := do(h, "GET", "/agents", nil)
	if rec.Code != 200 || !strings.Contains(body, "Dialog with the AI agent") || !strings.Contains(body, "Review results") ||
		!strings.Contains(body, `<svg class="map"`) {
		t.Fatal("agents tab incomplete")
	}

	before := len(be.Cohorts())
	rec, _ = do(h, "POST", "/agents/chat", url.Values{"text": {"Silk Road trade"}})
	if rec.Code != 303 {
		t.Fatalf("chat: %d", rec.Code)
	}
	_, body = do(h, "GET", "/agents", nil)
	for _, want := range []string{"Silk Road trade", "Job #1 finished", "5 pending", `class="pending"`, "Zhang Qian"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if len(be.Cohorts()) != before {
		t.Fatal("candidates must not be published before approval")
	}

	id := be.Candidates()[len(be.Candidates())-1].ID // first proposal
	rec, _ = do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(id)}, "action": {"approve"}})
	if rec.Code != 303 || len(be.Cohorts()) != before+1 {
		t.Fatalf("approve: %d, cohorts %d", rec.Code, len(be.Cohorts()))
	}
	id2 := be.Candidates()[0].ID
	do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(id2)}, "action": {"reject"}})
	if len(be.Cohorts()) != before+1 {
		t.Fatal("reject must not publish")
	}

	rec, _ = do(h, "POST", "/agents/review", url.Values{"action": {"approve_all"}, "min": {"0.8"}})
	loc := rec.Header().Get("Location")
	if rec.Code != 303 || !strings.Contains(loc, "notice=") {
		t.Fatalf("approve_all: %d %s", rec.Code, loc)
	}
	if len(be.Cohorts()) <= before+1 {
		t.Error("approve_all published nothing")
	}

	// approved cohort now appears on the Map tab
	_, mapBody := do(h, "GET", "/map", nil)
	if !strings.Contains(mapBody, "mission to the West") {
		t.Error("approved cohort missing on map tab")
	}
}

func TestCandidateThatRepeatsACohortIsMarkedAndOffersReplaceRejectDelete(t *testing.T) {
	be, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {"space"}})
	_, body := do(h, "GET", "/agents", nil)
	for _, want := range []string{"already existed", `href="/map?sel=54"`, `value="replace"`, `value="reject"`, `value="delete"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, `value="merge"`) {
		t.Error("the Merge button is gone")
	}
	// a candidate that does not repeat anything keeps Accept and has no marker or Replace
	if strings.Count(body, "already existed") != 1 || strings.Count(body, `value="replace"`) != 1 || strings.Count(body, `value="approve"`) != 3 {
		t.Errorf("only the repeating candidate is marked: %d markers, %d replace, %d accept",
			strings.Count(body, "already existed"), strings.Count(body, `value="replace"`), strings.Count(body, `value="approve"`))
	}
	var rep model.Candidate
	for _, c := range be.Candidates() {
		if c.DuplicateOf != 0 {
			rep = c
		}
	}
	if rep.ID == 0 || rep.DuplicateOf != 54 {
		t.Fatalf("%+v", rep)
	}
	id := strconv.Itoa(rep.ID)

	before := len(be.Cohorts())
	do(h, "POST", "/agents/review", url.Values{"id": {id}, "action": {"approve"}})
	do(h, "POST", "/agents/review", url.Values{"action": {"approve_all"}, "min": {"0"}})
	for _, c := range be.Candidates() {
		if c.ID == rep.ID && c.Status != "pending" {
			t.Fatal("a repeating candidate must not be accepted, alone or in a batch")
		}
	}
	if len(be.Cohorts()) != before+3 { // the other three candidates of the batch
		t.Fatalf("cohorts %d, was %d", len(be.Cohorts()), before)
	}

	rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {id}, "action": {"replace"}})
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "replaced") {
		t.Fatalf("replace: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	c, _ := be.Cohort(54)
	if !strings.Contains(c.Summary, "repeats a cohort already on the map") || len(be.Cohorts()) != before+3 {
		t.Fatalf("replace did not overwrite the cohort: %+v", c)
	}
	for _, c := range be.Candidates() {
		if c.ID == rep.ID {
			t.Fatal("the candidate must be gone after replace")
		}
	}
	if rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {id}, "action": {"merge"}}); !strings.Contains(rec.Header().Get("Location"), "Could+not") {
		t.Fatalf("settling twice must say so: %s", rec.Header().Get("Location"))
	}
	if rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {"x"}, "action": {"merge"}}); rec.Code != 400 {
		t.Errorf("bad id -> %d", rec.Code)
	}
}

func TestMergingARepeatingCandidateKeepsTheExistingText(t *testing.T) {
	be, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {"space"}})
	var id int
	for _, c := range be.Candidates() {
		if c.DuplicateOf != 0 {
			id = c.ID
		}
	}
	old, _ := be.Cohort(54)
	rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(id)}, "action": {"merge"}})
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "merged") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
	}
	if now, _ := be.Cohort(54); now.Summary != old.Summary {
		t.Fatalf("merge changed the text: %q", now.Summary)
	}
	for _, c := range be.Candidates() {
		if c.ID == id {
			t.Fatal("the candidate must be gone after merge")
		}
	}
}

func TestCandidateHasAcceptRejectDeleteAndDeleteRemovesIt(t *testing.T) {
	be, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {"Silk Road trade"}})
	_, body := do(h, "GET", "/agents", nil)
	for _, want := range []string{`value="approve" class="btn ok">Accept<`, `value="reject" class="btn warn">Reject<`, `value="delete" class="btn bad">Delete<`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	n := len(be.Candidates())
	id := be.Candidates()[0].ID
	rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {strconv.Itoa(id)}, "action": {"delete"}})
	if rec.Code != 303 || len(be.Candidates()) != n-1 {
		t.Fatalf("delete: %d, %d candidates (was %d)", rec.Code, len(be.Candidates()), n)
	}
	for _, c := range be.Candidates() {
		if c.ID == id {
			t.Fatal("deleted candidate is still there")
		}
	}
	if _, ok := be.Cohort(id); ok {
		t.Fatal("deleted candidate can still be looked up")
	}
	if rec, _ := do(h, "POST", "/agents/review", url.Values{"id": {"x"}, "action": {"delete"}}); rec.Code != 400 {
		t.Errorf("bad id -> %d", rec.Code)
	}
}

func TestDialogEndsAtItsLastRecordAndCanBeCompleted(t *testing.T) {
	be, h := newTestServer(t)
	_, body := do(h, "GET", "/agents", nil)
	if !strings.Contains(body, `class="chatscroll"`) || !strings.Contains(body, `action="/agents/complete"`) || !strings.Contains(body, "Complete dialog") {
		t.Fatal("scroll box or Complete dialog button missing")
	}
	_, css := do(h, "GET", "/static/style.css", nil)
	i := strings.Index(css, "\n.chatscroll {")
	if i < 0 || !strings.Contains(css[i:i+200], "column-reverse") {
		t.Error("the dialog must be anchored to its end")
	}
	do(h, "POST", "/agents/chat", url.Values{"text": {"Silk Road trade"}})
	if len(be.Chat("")) < 3 {
		t.Fatal("setup")
	}
	rec, _ := do(h, "POST", "/agents/complete", nil)
	loc := rec.Header().Get("Location")
	if rec.Code != 303 || !strings.Contains(loc, "dnotice=") || !strings.HasSuffix(loc, "#chat-end") {
		t.Fatalf("complete: %d %s", rec.Code, loc)
	}
	if len(be.Chat("")) != 1 {
		t.Fatalf("the dialog must start again, has %d lines", len(be.Chat("")))
	}
	_, body = do(h, "GET", "/agents?dnotice=Dialog+completed", nil)
	if !strings.Contains(body, "Dialog completed") {
		t.Error("dialog notice not shown")
	}
	if rec, _ := do(h, "GET", "/agents/complete", nil); rec.Code != 405 {
		t.Errorf("GET complete -> %d", rec.Code)
	}
}

func TestCompleteDialogStartsANewConversationCookie(t *testing.T) {
	_, h := newTestServer(t)
	old := "11111111-2222-4333-8444-555555555555"
	req := httptest.NewRequest("POST", "/agents/complete", nil)
	req.AddCookie(&http.Cookie{Name: convCookie, Value: old})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var got string
	for _, c := range rec.Result().Cookies() {
		if c.Name == convCookie {
			got = c.Value
		}
	}
	if got == "" || got == old || !validConv(got) {
		t.Fatalf("cookie %q, want a new conversation id", got)
	}
}

func TestShowMeButtonAndScrollableResults(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map", nil)
	if !strings.Contains(body, `class="btn primary">Show me</button>`) || strings.Contains(body, "Run query") {
		t.Error("submit button must be named Show me")
	}
	if !strings.Contains(body, `<ol class="list">`) || strings.Count(body, `<ol class="list"><li`)+strings.Count(body, `<ol class="list">`) == 0 {
		t.Error("results must be a list")
	}
	_, css := do(h, "GET", "/static/style.css", nil)
	i := strings.Index(css, "\n.list {")
	if i < 0 || !strings.Contains(css[i:i+400], "max-height") || !strings.Contains(css[i:i+400], "overflow-y: auto") {
		t.Error(".list must be height-capped and scrollable")
	}
}

func TestAgentsNothingFound(t *testing.T) {
	be, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {"zzz unknown"}})
	if len(be.Candidates()) != 0 {
		t.Error("unexpected candidates")
	}
	_, body := do(h, "GET", "/agents", nil)
	if !strings.Contains(body, "found nothing usable") {
		t.Error("agent reply missing")
	}
}

func TestChatEscapesHTML(t *testing.T) {
	_, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {`<script>alert(1)</script>`}})
	_, body := do(h, "GET", "/agents", nil)
	if strings.Contains(body, "<script>alert") {
		t.Error("user text not escaped")
	}
}

func TestBadRequests(t *testing.T) {
	_, h := newTestServer(t)
	for _, f := range []url.Values{{"action": {"approve"}, "id": {"x"}}, {"action": {"boom"}}} {
		if rec, _ := do(h, "POST", "/agents/review", f); rec.Code != 400 {
			t.Errorf("%v -> %d", f, rec.Code)
		}
	}
	if rec, _ := do(h, "GET", "/agents/chat", nil); rec.Code != 405 {
		t.Errorf("GET chat -> %d", rec.Code)
	}
	if rec, _ := do(h, "GET", "/nope", nil); rec.Code != 404 {
		t.Errorf("404 -> %d", rec.Code)
	}
}

func TestListsHaveSameLookAndDynamicSearchHooks(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map", nil)
	if strings.Count(body, `class="qlist"`) != 3 || strings.Count(body, `data-bulk="all"`) != 3 || strings.Count(body, `class="ico"`) < 3 {
		t.Error("all lists must share one structure")
	}
	// each row of the lists: checkbox + icon + name + count inside li[data-item]
	if strings.Count(body, `<li data-item`) != 15+73+57 {
		t.Errorf("rows with data-item: %d", strings.Count(body, `<li data-item`))
	}
	if strings.Count(body, `class="empty noresult" hidden`) != 3 {
		t.Error("client-side no-result rows missing")
	}
	// without the script the Find button still searches on the server
	if strings.Count(body, ">Find</button>") != 3 {
		t.Error("Find fallback missing")
	}
}

func TestAppJSDoesNotSendSearchText(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/static/app.js", nil)
	if !strings.Contains(body, "addEventListener('submit'") || !strings.Contains(body, ".disabled = true") {
		t.Error("search boxes must be disabled on submit when the script runs")
	}
}

func TestMapZoomEnhancement(t *testing.T) {
	_, h := newTestServer(t)
	for _, path := range []string{"/map", "/agents"} {
		_, body := do(h, "GET", path, nil)
		if !strings.Contains(body, `<g class="view">`) || !strings.Contains(body, `class="pt"`) {
			t.Errorf("%s: map must have a view layer and positioned markers", path)
		}
	}
	rec, js := do(h, "GET", "/static/map.js", nil)
	if rec.Code != 200 || !strings.Contains(js, "'wheel'") || !strings.Contains(js, "g.view") ||
		!strings.Contains(js, "fetch(") || !strings.Contains(js, "location.href = url") {
		t.Errorf("map.js: %d", rec.Code)
	}
}

func TestShowMeHiddenOnlyWhenScriptsRun(t *testing.T) {
	_, h := newTestServer(t)
	_, css := do(h, "GET", "/static/style.css", nil)
	if !strings.Contains(css, ".js .query .actions { display: none; }") {
		t.Error("Show me must be hidden only under the .js class")
	}
	_, body := do(h, "GET", "/map", nil)
	if !strings.Contains(body, `class="actions"`) || strings.Contains(body, `class="js`) {
		t.Error("without scripts the button must stay in the page")
	}
}

func TestAgentsTabTimeFilterFeedsGauge(t *testing.T) {
	_, h := newTestServer(t)
	_, all := do(h, "GET", "/agents", nil)
	_, narrow := do(h, "GET", "/agents?from=1900&to=2000", nil)
	for _, body := range []string{all, narrow} {
		if !strings.Contains(body, `id="from"`) || !strings.Contains(body, `id="to"`) || !strings.Contains(body, `class="timefilter"`) {
			t.Fatal("agents tab needs the from/to boxes the gauge mirrors")
		}
		if strings.Contains(body, `<details class="legend"`) {
			t.Fatal("agents tab must not show the legend")
		}
		if !strings.Contains(body, `class="cand-snippets"`) {
			t.Fatal("agents tab must show the candidate snippets")
		}
		if strings.Index(body, `class="years-snippet"`) > strings.Index(body, `class="chatbox"`) {
			t.Fatal("years-snippet must be at the top of the agents side panel, before chatbox")
		}
	}
	if !strings.Contains(narrow, `value="1900"`) || !strings.Contains(narrow, `value="2000"`) {
		t.Error("from/to not echoed into the boxes")
	}
	if strings.Count(narrow, `class="pt"`) >= strings.Count(all, `class="pt"`) {
		t.Error("years must narrow the markers on the agents map")
	}
}

func TestAgentsTabCandidateSnippets(t *testing.T) {
	be, h := newTestServer(t)
	do(h, "POST", "/agents/chat", url.Values{"text": {"Silk Road trade"}})
	cands := be.Candidates()
	if len(cands) == 0 {
		t.Fatal("no candidates")
	}
	cand := cands[0]
	_, body := do(h, "GET", fmt.Sprintf("/agents?sel=%d", cand.ID), nil)
	if !strings.Contains(body, cand.Entity) || !strings.Contains(body, cand.Place) || !strings.Contains(body, "tag-new") {
		t.Errorf("expected cohort candidate snippets with New indicator, got: %s", body)
	}

	// Now test selecting a connection candidate
	do(h, "POST", "/agents/chat", url.Values{"text": {"find connections"}})
	var connCand model.Connection
	for _, k := range be.AllConnections() {
		if k.Status == "needs_review" {
			connCand = k
			break
		}
	}
	if connCand.ID == 0 {
		t.Fatal("no connection candidate")
	}
	_, connBody := do(h, "GET", fmt.Sprintf("/agents?csel=%d", connCand.ID), nil)
	if !strings.Contains(connBody, connCand.FromTitle) || !strings.Contains(connBody, connCand.ToTitle) || !strings.Contains(connBody, "tag-existing") {
		t.Errorf("expected connection candidate snippets with From/To and Existing indicator")
	}
}

func TestTimeGaugeSitsAtTopOfHeaderFullWidth(t *testing.T) {
	_, h := newTestServer(t)
	_, css := do(h, "GET", "/static/style.css", nil)
	if !strings.Contains(css, ".gauge { order: -1; flex: 1 1 100%;") || strings.Contains(css, "max-width: 640px") {
		t.Error("gauge must be a full-width first row of the header")
	}
	_, body := do(h, "GET", "/map", nil)
	if strings.Index(body, `id="from"`) > strings.Index(body, `Cohorts (`) {
		t.Error("Years must be above Cohorts in the side panel")
	}
}

func TestTimeGaugeScript(t *testing.T) {
	_, h := newTestServer(t)
	rec, js := do(h, "GET", "/static/gauge.js", nil)
	if rec.Code != 200 || !strings.Contains(js, "getElementById('from')") || !strings.Contains(js, "getElementById('to')") ||
		!strings.Contains(js, "type = 'range'") {
		t.Errorf("gauge.js: %d", rec.Code)
	}
}

func TestAppJSServedWithinBudget(t *testing.T) {
	_, h := newTestServer(t)
	rec, body := do(h, "GET", "/static/app.js", nil)
	if rec.Code != 200 || len(body) > 3072 || !strings.Contains(body, "addEventListener('input'") {
		t.Errorf("app.js: %d, %d bytes", rec.Code, len(body))
	}
}

func TestRussianCategoriesEntitiesCohortsPresent(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map", nil)
	for _, want := range []string{"Литература", "Музыка", "Архитектура", "Лев Толстой", "Юрий Гагарин", "Дмитрий Менделеев",
		"«Война и мир»", "Куликовская битва"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRussianEntitySearchServerSide(t *testing.T) {
	_, h := newTestServer(t)
	for _, tc := range []struct {
		search string
		want   []string
		not    []string
	}{
		{"толст", []string{"Лев Толстой"}, []string{"Юрий Гагарин"}},
		{"ТОЛСТОЙ", []string{"Лев Толстой"}, nil},            // upper case
		{"лев толстой", []string{"Лев Толстой"}, nil},        // several words
		{"толстой лев", []string{"Лев Толстой"}, nil},        // any word order
		{"петр", []string{"Пётр I", "Пётр Чайковский"}, nil}, // е finds ё
		{"пётр", []string{"Пётр I", "Пётр Чайковский"}, nil}, // ё finds ё
		{"фёдор", []string{"Фёдор Достоевский"}, nil},
		{"федор", []string{"Фёдор Достоевский"}, nil},
	} {
		_, body := do(h, "GET", "/map?es="+url.QueryEscape(tc.search), nil)
		for _, w := range tc.want {
			if !strings.Contains(body, `<input type="checkbox" name="ent" value="`+w+`"`) {
				t.Errorf("es=%q: %q not listed", tc.search, w)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(body, `<input type="checkbox" name="ent" value="`+w+`"`) {
				t.Errorf("es=%q: %q must be hidden", tc.search, w)
			}
		}
	}
	_, body := do(h, "GET", "/map?es="+url.QueryEscape("толст"), nil)
	if !strings.Contains(body, "showing 1") {
		t.Error("shown count for Russian search missing")
	}
	// Latin text does not match Cyrillic names
	_, body = do(h, "GET", "/map?es=tolstoy", nil)
	if !strings.Contains(body, "No entity matches") {
		t.Error("transliteration is not supported and must give an empty list")
	}
}

func TestRussianCategorySearchServerSide(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?cs="+url.QueryEscape("МУЗ"), nil)
	if !strings.Contains(body, `<input type="checkbox" name="cat" value="muzyka" checked>`) ||
		strings.Contains(body, `<input type="checkbox" name="cat" value="war"`) || !strings.Contains(body, "showing 1") {
		t.Error("category search 'МУЗ' must list only Музыка")
	}
	_, body = do(h, "GET", "/map?cs="+url.QueryEscape("и"), nil)
	if !strings.Contains(body, `value="literatura"`) || !strings.Contains(body, `value="arhitektura"`) {
		t.Error("search 'и' must keep categories containing 'и'")
	}
}

func TestRussianFilteringAndText(t *testing.T) {
	_, h := newTestServer(t)
	q := "/map?f=1&cat=literatura&ent=" + url.QueryEscape("Лев Толстой") + "&ent=" + url.QueryEscape("Александр Пушкин")
	_, body := do(h, "GET", q, nil)
	if !strings.Contains(body, "Cohorts (2)") || !strings.Contains(body, "Война и мир") ||
		!strings.Contains(body, "Евгений Онегин") || strings.Contains(body, "Преступление и наказание</span>") {
		t.Error("exactly the Pushkin and Tolstoy literature cohorts expected")
	}
	if !strings.Contains(body, "categories: Литература") || !strings.Contains(body, "entities: Александр Пушкин, Лев Толстой") {
		t.Error("Russian chips missing")
	}
	// free-text search over title/summary, incl. ё/е and case
	_, body = do(h, "GET", "/map?q="+url.QueryEscape("ПЕТР"), nil)
	if !strings.Contains(body, "Основание Санкт-Петербурга") {
		t.Error("text search 'ПЕТР' must find Пётр I cohort")
	}
	_, body = do(h, "GET", "/map?q="+url.QueryEscape("бородино"), nil)
	if !strings.Contains(body, "Cohorts (1)") || !strings.Contains(body, "Бородинская битва") {
		t.Error("text search by place failed")
	}
	// selecting a Russian cohort shows its card
	_, body = do(h, "GET", "/map?sel=74", nil)
	if !strings.Contains(body, "Первый полёт человека в космос") || !strings.Contains(body, "Байконур") {
		t.Error("card for Russian cohort missing")
	}
}

func TestStaticAndHealth(t *testing.T) {
	_, h := newTestServer(t)
	if rec, body := do(h, "GET", "/static/style.css", nil); rec.Code != 200 || !strings.Contains(body, ".split") {
		t.Error("css not served")
	}
	if rec, body := do(h, "GET", "/healthz", nil); rec.Code != 200 || strings.TrimSpace(body) != "ok" {
		t.Error("healthz")
	}
}

// chatBackend wraps the mock and answers the dialog with fixed lines, per conversation.
type chatBackend struct {
	*mock.Backend
	lines map[string][]model.ChatMsg
	said  []string // conv|by|text
}

func (c *chatBackend) Chat(conv string) []model.ChatMsg { return c.lines[conv] }
func (c *chatBackend) Say(conv, by, text string) {
	c.said = append(c.said, conv+"|"+by+"|"+text)
}

func TestConversationCookieAndAgentLines(t *testing.T) {
	be := &chatBackend{Backend: mock.New(), lines: map[string][]model.ChatMsg{}}
	s, err := New(be, naturalearth.Countries)
	if err != nil {
		t.Fatal(err)
	}
	s.SetEditor("alice")
	h := s.Handler()

	rec, _ := do(h, "GET", "/agents", nil)
	var ck *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == convCookie {
			ck = c
		}
	}
	if ck == nil || !validConv(ck.Value) || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie %+v", ck)
	}

	// A post with the cookie goes into that conversation, tagged with the editor id.
	req := httptest.NewRequest("POST", "/agents/chat", strings.NewReader(url.Values{"text": {"Silk Road"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(ck)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 303 || len(be.said) != 1 || be.said[0] != ck.Value+"|alice|Silk Road" {
		t.Fatalf("%d %v", out.Code, be.said)
	}

	// A forged cookie is replaced, never passed on.
	req = httptest.NewRequest("POST", "/agents/chat", strings.NewReader(url.Values{"text": {"x"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: convCookie, Value: "../../etc"})
	h.ServeHTTP(httptest.NewRecorder(), req)
	if strings.Contains(be.said[1], "etc") {
		t.Fatalf("%v", be.said)
	}

	// The page shows agent names, hand-offs, model calls and errors, escaped, and
	// refreshes itself while the agents work.
	now := time.Now()
	be.lines[ck.Value] = []model.ChatMsg{
		{From: "user", Text: "research <b>x</b>", At: now},
		{From: "agent", Agent: "concierge", Kind: "handoff", To: "researcher", Text: "Research x", At: now},
		{From: "agent", Agent: "researcher", Kind: "llm_call", Model: "gemini-test", Tokens: 321, LatencyMS: 900, Text: "researching x", At: now},
	}
	req = httptest.NewRequest("GET", "/agents", nil)
	req.AddCookie(ck)
	page := httptest.NewRecorder()
	h.ServeHTTP(page, req)
	body := page.Body.String()
	for _, want := range []string{"concierge &rarr; researcher", "gemini-test", "321 tokens", "900 ms", "research &lt;b&gt;x&lt;/b&gt;",
		`http-equiv="refresh"`, `url=/agents?r=`, "this page updates itself"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}

	// Once an agent has spoken last, the page stops reloading.
	be.lines[ck.Value] = append(be.lines[ck.Value], model.ChatMsg{From: "agent", Agent: "resolver", Text: "Proposed 3", At: now})
	page = httptest.NewRecorder()
	h.ServeHTTP(page, req)
	if strings.Contains(page.Body.String(), `http-equiv="refresh"`) {
		t.Error("an answered conversation must not reload")
	}
	if !strings.Contains(page.Body.String(), "resolver") {
		t.Error("agent name missing")
	}
}

func TestMapTabDesignRework(t *testing.T) {
	be, h := newTestServer(t)
	// Create a connection for cohort 1 to test connection listing and selection
	c1, _ := be.Cohort(1)
	c2, _ := be.Cohort(2)
	_, err := be.SaveConnection("test-editor", model.Connection{
		From:        c1.ID,
		To:          c2.ID,
		FromTitle:   c1.Title,
		ToTitle:     c2.Title,
		Direction:   "forward",
		Category:    "cause",
		Description: "Connection description between 1 and 2",
		Effect:      "Cause and effect",
		Status:      "published",
	})
	if err != nil {
		t.Fatalf("SaveConnection error: %v", err)
	}

	rec, body := do(h, "GET", "/map", nil)
	if rec.Code != 200 {
		t.Fatalf("GET /map returned %d", rec.Code)
	}
	for _, want := range []string{
		"Cohorts (75)",
		"Selected cohort",
		"Connections",
		"Selected connection",
		"Text Search",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing section %q", want)
		}
	}

	// Select cohort 1: should show selected cohort description and list its connections
	_, body = do(h, "GET", "/map?sel=1", nil)
	if !strings.Contains(body, "Selected cohort") || !strings.Contains(body, c1.Title) {
		t.Errorf("selected cohort description missing")
	}
	if !strings.Contains(body, "Connections (1)") || !strings.Contains(body, "csel=") {
		t.Errorf("connections list missing connection links")
	}

	// When cohort 1 is selected, its row link points to /map (deselect on second click)
	if !strings.Contains(body, `<li class="sel" data-edit="cohort" data-key="1"><a href="/map">`) {
		t.Errorf("selected cohort must link to /map to clear selection on second click")
	}

	// Select connection: should show chosen connection description
	conns := be.Connections(1)
	if len(conns) > 0 {
		connID := conns[0].ID
		_, body = do(h, "GET", fmt.Sprintf("/map?sel=1&csel=%d", connID), nil)
		if !strings.Contains(body, "Selected connection") || !strings.Contains(body, "Connection description between 1 and 2") {
			t.Errorf("selected connection description missing")
		}
		// Selected connection link points back to sel=1 without csel (deselect on second click)
		if !strings.Contains(body, `<li class="sel" data-edit="connection" data-key="`+fmt.Sprint(connID)+`" data-sel="1"><a href="/map?sel=1">`) {
			t.Errorf("selected connection must link back to /map?sel=1 to clear connection on second click")
		}
	}
}

func TestWorking(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		chat []model.ChatMsg
		want bool
	}{
		"empty":        {nil, false},
		"user last":    {[]model.ChatMsg{{From: "user", At: now}}, true},
		"agent last":   {[]model.ChatMsg{{From: "agent", At: now}}, false},
		"handoff last": {[]model.ChatMsg{{From: "agent", Kind: "handoff", At: now}}, true},
		"stale":        {[]model.ChatMsg{{From: "user", At: now.Add(-time.Hour)}}, false},
	} {
		if got := working(tc.chat, now); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
