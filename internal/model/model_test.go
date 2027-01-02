package model

import (
	"net/url"
	"strings"
	"testing"
)

func TestFormatYear(t *testing.T) {
	for in, want := range map[int]string{-44: "44 BCE", 1969: "1969", -17000: "17000 BCE"} {
		if got := FormatYear(in); got != want {
			t.Errorf("FormatYear(%d) = %q, want %q", in, got, want)
		}
	}
}

var sample = []Cohort{
	{ID: 1, Title: "Battle of Marathon", Category: "war", Year: -490, Significance: 70},
	{ID: 2, Title: "Code of Hammurabi", Category: "politics", Year: -1754, Significance: 75},
	{ID: 3, Title: "Last Supper", Category: "art", Entity: "Leonardo", Year: 1495, Significance: 80},
	{ID: 4, Title: "Battle of Hastings", Category: "war", Year: 1066, Significance: 80},
}

func TestQueryUntouchedSelectsAll(t *testing.T) {
	q := ParseQuery(url.Values{})
	if q.Active() || len(q.Filter(sample)) != len(sample) {
		t.Fatal("untouched panel must show everything")
	}
}

func TestQueryCategoriesAreOR(t *testing.T) {
	q := ParseQuery(url.Values{"f": {"1"}, "cat": {"war", "art"}})
	got := q.Filter(sample)
	if len(got) != 3 {
		t.Fatalf("got %d cohorts, want 3", len(got))
	}
	if got[0].ID != 1 || got[2].ID != 3 {
		t.Errorf("not ordered by year: %+v", got)
	}
}

func TestQueryDeselectAllShowsNothing(t *testing.T) {
	q := ParseQuery(url.Values{"f": {"1"}})
	if n := len(q.Filter(sample)); n != 0 {
		t.Fatalf("got %d, want 0", n)
	}
}

func TestQueryFieldsAreAND(t *testing.T) {
	q := ParseQuery(url.Values{"f": {"1"}, "cat": {"war"}, "from": {"0"}, "to": {"2000"}})
	got := q.Filter(sample)
	if len(got) != 1 || got[0].ID != 4 {
		t.Fatalf("got %+v", got)
	}
}

func TestQueryText(t *testing.T) {
	q := ParseQuery(url.Values{"q": {"leonardo supper"}})
	if got := q.Filter(sample); len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("got %+v", got)
	}
	// Test text search across all available fields
	c := Cohort{
		ID: 10, Title: "Magna Carta", Category: "politics",
		Source: "https://example.org/source-10", Status: "published",
		EditedBy: "charlie", Year: 1215, Significance: 95,
	}
	for _, term := range []string{"example.org", "politics", "charlie", "1215", "95", "published"} {
		qt := ParseQuery(url.Values{"q": {term}})
		if !qt.Match(c, 0) {
			t.Errorf("term %q should match cohort across all fields", term)
		}
	}
}

func TestMatchIgnoreCatForFacets(t *testing.T) {
	q := ParseQuery(url.Values{"f": {"1"}, "cat": {"art"}, "to": {"0"}})
	if q.Match(sample[0], 0) {
		t.Error("war cohort must not match art filter")
	}
	if !q.Match(sample[0], SkipCats) {
		t.Error("facet counting must ignore the category filter")
	}
	if q.Match(sample[2], SkipCats) {
		t.Error("year filter must still apply")
	}
}

func TestQueryRoundTrip(t *testing.T) {
	in := url.Values{"f": {"1"}, "cat": {"war", "art"}, "from": {"-500"}, "to": {"1500"}, "q": {"battle"}}
	q := ParseQuery(in)
	q2 := ParseQuery(q.Values())
	if q2.From != -500 || q2.To != 1500 || !q2.Cats["war"] || !q2.Cats["art"] || q2.Text != "battle" {
		t.Fatalf("round trip lost data: %+v", q2)
	}
	if got := q.Link(7); got == "" || got[:5] != "/map?" {
		t.Errorf("Link = %q", got)
	}
	if got := ParseQuery(url.Values{}).Link(0); got != "/map" {
		t.Errorf("empty Link = %q", got)
	}
}

func TestQueryEntitiesMultiSelect(t *testing.T) {
	q := ParseQuery(url.Values{"ent": {"Leonardo", "William the Conqueror"}})
	if q.Submitted || !q.Active() {
		t.Fatal("entity filter alone must be active without the category flag")
	}
	sample2 := append([]Cohort(nil), sample...)
	sample2[3].Entity = "William the Conqueror"
	sample2[0].Entity = "Athens"
	got := q.Filter(sample2)
	if len(got) != 2 || got[0].ID != 4 || got[1].ID != 3 {
		t.Fatalf("got %+v", got)
	}
	if !q.Match(sample2[0], SkipEnts) || q.Match(sample2[0], 0) {
		t.Error("SkipEnts must ignore only the entity filter")
	}
	if !ParseQuery(url.Values{}).EntSelected("anyone") {
		t.Error("no entity selected must mean every entity")
	}
}

func TestQueryListSearchRoundTripAndClone(t *testing.T) {
	q := ParseQuery(url.Values{"f": {"1"}, "cat": {"war"}, "ent": {"Athens"}, "cs": {"wa"}, "es": {"ath"}})
	q2 := ParseQuery(q.Values())
	if q2.CatSearch != "wa" || q2.EntSearch != "ath" || !q2.Ents["Athens"] {
		t.Fatalf("round trip: %+v", q2)
	}
	c := q.Clone()
	c.Ents["Rome"] = true
	c.Cats["art"] = true
	if q.Ents["Rome"] || q.Cats["art"] {
		t.Error("Clone shares maps")
	}
}

func TestQueryLocationsFilterAndRoundTrip(t *testing.T) {
	q := ParseQuery(url.Values{"loc": {"Milan", " "}, "ls": {"mi"}})
	if q.Submitted || !q.Active() || len(q.Locs) != 1 {
		t.Fatalf("loc filter alone must be active: %+v", q)
	}
	a, b := Cohort{ID: 1, Place: "Milan"}, Cohort{ID: 2, Place: "Rome"}
	if !q.Match(a, 0) || q.Match(b, 0) || !q.Match(b, SkipLocs) {
		t.Error("place filter or SkipLocs wrong")
	}
	if !ParseQuery(url.Values{}).LocSelected("anywhere") {
		t.Error("no place selected must mean every place")
	}
	q2 := ParseQuery(q.Values())
	if q2.LocSearch != "mi" || !q2.Locs["Milan"] {
		t.Fatalf("round trip: %+v", q2)
	}
	c := q.Clone()
	c.Locs["Rome"] = true
	if q.Locs["Rome"] {
		t.Error("Clone shares the place map")
	}
}

func TestNameMatch(t *testing.T) {
	for _, tc := range []struct {
		name, search string
		want         bool
	}{
		{"Leonardo da Vinci", "", true}, {"Leonardo da Vinci", "VINCI", true},
		{"Leonardo da Vinci", "da leo", true}, {"Leonardo da Vinci", "rome", false},
	} {
		if got := NameMatch(tc.name, tc.search); got != tc.want {
			t.Errorf("NameMatch(%q,%q)=%v", tc.name, tc.search, got)
		}
	}
}

func TestFoldAndRussianNameMatch(t *testing.T) {
	if Fold("ПЁТР Ёж") != "петр еж" {
		t.Errorf("Fold = %q", Fold("ПЁТР Ёж"))
	}
	for _, tc := range []struct {
		name, search string
		want         bool
	}{
		{"Пётр I", "петр", true}, {"Пётр I", "ПЁТР", true}, {"Лев Толстой", "толстой лев", true},
		{"Лев Толстой", "гагарин", false}, {"Литература", "лит", true}, {"Литература", "tolstoy", false},
	} {
		if got := NameMatch(tc.name, tc.search); got != tc.want {
			t.Errorf("NameMatch(%q,%q)=%v", tc.name, tc.search, got)
		}
	}
}

func TestLinkToKeepsTheQueryOnAnotherPage(t *testing.T) {
	q := ParseQuery(url.Values{"q": {"rome"}})
	if got := q.LinkTo("/edit", 7); got != "/edit?q=rome&sel=7" {
		t.Errorf("%s", got)
	}
	if got := ParseQuery(url.Values{}).LinkTo("/edit", 0); got != "/edit" {
		t.Errorf("%s", got)
	}
}

func TestHiddenConnectionsRoundTripAndToggle(t *testing.T) {
	q := ParseQuery(url.Values{})
	if q.ConnHidden(5) {
		t.Fatal("every line is shown by default")
	}
	q = q.WithHidden(5, true).WithHidden(3, true)
	if !q.ConnHidden(5) || !q.ConnHidden(3) || q.ConnHidden(4) {
		t.Fatalf("%+v", q.HideConns)
	}
	back := ParseQuery(q.Values())
	if !back.ConnHidden(3) || !back.ConnHidden(5) || back.HideAll {
		t.Fatalf("hc must survive the URL: %v", q.Values())
	}
	if ids := back.HideIDs(); len(ids) != 2 || ids[0] != 3 || ids[1] != 5 {
		t.Fatalf("%v", ids)
	}
	if q.WithHidden(5, false).ConnHidden(5) {
		t.Fatal("show again")
	}
	all := q.WithAllHidden(true)
	if !all.ConnHidden(4) || len(all.HideConns) != 0 || !ParseQuery(all.Values()).HideAll {
		t.Fatalf("hide all: %+v %v", all, all.Values())
	}
	if all.WithHidden(4, false).ConnHidden(4) || !all.WithHidden(4, false).ConnHidden(2) {
		t.Fatal("one line shown while all others stay hidden")
	}
	if q.WithAllHidden(false).ConnHidden(5) {
		t.Fatal("show all drops the single choices")
	}
	if q.WithHidden(9, true); q.ConnHidden(9) {
		t.Fatal("WithHidden must not change the receiver")
	}
}

func TestSnapshotRestoresTheQueryAndSummarises(t *testing.T) {
	v := url.Values{"f": {"1"}, "cat": {"war", "trade"}, "ent": {"Rome"}, "from": {"-500"}, "to": {"200"}, "q": {"silk"},
		"hall": {"1"}, "hc": {"7"}, "cs": {"search text"}, "sel": {"3"}}
	s := SnapshotOf(ParseQuery(v), "Rome", "", "me")
	if s.Filters.Get("cs") != "" || s.Filters.Get("sel") != "" {
		t.Fatalf("list searches and the selection are not filters: %v", s.Filters)
	}
	q := s.Query()
	if !q.Submitted || !q.Cats["war"] || !q.Cats["trade"] || !q.Ents["Rome"] || q.From != -500 || q.To != 200 || q.Text != "silk" || !q.HideAll || !q.HideConns[7] {
		t.Fatalf("the restored query differs: %+v", q)
	}
	if got := ParseQuery(mustQuery(t, s.Href())).Values().Encode(); got != s.Filters.Encode() {
		t.Fatalf("Href does not restore the same filters: %q vs %q", got, s.Filters.Encode())
	}
	sum := s.Summary()
	for _, want := range []string{"categories: trade, war", "entities: Rome", "time: 500 BCE - 200", "text: silk", "all hidden except 1"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary %q lacks %q", sum, want)
		}
	}
	if got := SnapshotOf(ParseQuery(url.Values{}), "x", "", "").Summary(); got != "no filters (everything shown)" {
		t.Errorf("empty summary = %q", got)
	}
}

func mustQuery(t *testing.T, href string) url.Values {
	t.Helper()
	u, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}
