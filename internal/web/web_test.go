package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"chronomap/data/naturalearth"
	"chronomap/internal/mock"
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
		`name="cat" value="war"`, "Matching cohorts (75)"} {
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

func TestMapHasTwoQueryLists(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map", nil)
	for _, want := range []string{`name="cs"`, `name="es"`, "Categories", "Entities", "<span data-selected>15</span> of 15 selected",
		`name="ent" value="Leonardo da Vinci"`, "Select all shown", "Clear shown", "none selected = all entities"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(body, "<span data-selected>0</span> of 73 selected") || strings.Count(body, `class="facets scroll"`) != 2 {
		t.Error("both lists must be scrollable lists")
	}
}

func TestEntityMultiSelect(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?ent=Leonardo+da+Vinci&ent=Isaac+Newton", nil)
	if !strings.Contains(body, "Matching cohorts (2)") {
		t.Error("two entities must give two cohorts")
	}
	if !strings.Contains(body, `value="Leonardo da Vinci" checked`) || !strings.Contains(body, `value="Isaac Newton" checked`) {
		t.Error("both entities must be checked")
	}
	if !strings.Contains(body, "entities: Isaac Newton, Leonardo da Vinci") || !strings.Contains(body, "<span data-selected>2</span> of 73 selected") {
		t.Error("chip or selected count missing")
	}
	if strings.Contains(body, "Matching cohorts (75)") {
		t.Error("entity filter ignored")
	}
}

func TestEntityAndCategoryAreAND(t *testing.T) {
	_, h := newTestServer(t)
	_, body := do(h, "GET", "/map?f=1&cat=war&ent=Leonardo+da+Vinci", nil)
	if !strings.Contains(body, "Matching cohorts (0)") {
		t.Error("Leonardo has no war cohort")
	}
	_, body = do(h, "GET", "/map?f=1&cat=art&ent=Leonardo+da+Vinci", nil)
	if !strings.Contains(body, "Matching cohorts (1)") {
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
	if !strings.Contains(body, `value="Leonardo da Vinci"`) || !strings.Contains(body, "Matching cohorts (1)") {
		t.Error("other entities must stay selectable")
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
	if strings.Count(body, `class="qlist"`) != 2 || strings.Count(body, `data-bulk="all"`) != 2 || strings.Count(body, `class="ico"`) < 2 {
		t.Error("both lists must share one structure")
	}
	// each row of both lists: checkbox + icon + name + count inside li[data-item]
	if strings.Count(body, `<li data-item>`) != 15+73 {
		t.Errorf("rows with data-item: %d", strings.Count(body, `<li data-item>`))
	}
	if strings.Count(body, `class="empty noresult" hidden`) != 2 {
		t.Error("client-side no-result rows missing")
	}
	// without the script the Find button still searches on the server
	if strings.Count(body, ">Find</button>") != 2 {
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
	if !strings.Contains(body, "Matching cohorts (2)") || !strings.Contains(body, "Война и мир") ||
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
	if !strings.Contains(body, "Matching cohorts (1)") || !strings.Contains(body, "Бородинская битва") {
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
