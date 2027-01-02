// Package model holds the shared types: categories, cohorts and the query.
package model

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Category is an editable class of cohorts (spec D12). Colour and Glyph drive
// how the marker is drawn on the map.
type Category struct {
	Slug        string
	Name        string
	Colour      string
	Glyph       string // circle | square | diamond | triangle | cross | star
	Description string // shown to the extractor in its prompt (v0.7: editable from the Map tab)
	SortOrder   int
}

// StarterCategories is the starter set from spec section 6.2 / 12.4.
func StarterCategories() []Category {
	return []Category{
		{Slug: "politics", Name: "Politics", Colour: "#3b6fd4", Glyph: "square"},
		{Slug: "war", Name: "War", Colour: "#d03b3b", Glyph: "cross"},
		{Slug: "science", Name: "Science", Colour: "#1c9a9a", Glyph: "star"},
		{Slug: "technology", Name: "Technology", Colour: "#e8892b", Glyph: "diamond"},
		{Slug: "art", Name: "Art", Colour: "#8e5cc4", Glyph: "circle"},
		{Slug: "religion", Name: "Religion", Colour: "#c9a227", Glyph: "star"},
		{Slug: "economy", Name: "Economy", Colour: "#3f9d4f", Glyph: "square"},
		{Slug: "exploration", Name: "Exploration", Colour: "#2ab3d6", Glyph: "triangle"},
		{Slug: "migration", Name: "Migration", Colour: "#8a5a3b", Glyph: "triangle"},
		{Slug: "disaster", Name: "Disaster", Colour: "#8b1a1a", Glyph: "diamond"},
		{Slug: "society", Name: "Society", Colour: "#d65fa0", Glyph: "circle"},
		{Slug: "other", Name: "Other", Colour: "#7a7f87", Glyph: "circle"},
	}
}

// Cohort is one source-backed statement: who, what, where, when (spec 3.2).
// The fields below Source are filled by the Edit tab: the end year, the status,
// the human edit tag (spec: manual editing) and, for a single cohort, every
// entity and location it links to.
type Cohort struct {
	ID           int
	Title        string
	Entity       string
	Place        string
	Summary      string
	Category     string // category slug
	Lon, Lat     float64
	Year         int // signed, 1 BCE = -1
	Significance int // 0..100
	Source       string

	YearTo    int    // 0 = same as Year
	Status    string // published | needs_review | draft | rejected; empty = published
	EditedBy  string // person who last changed it by hand; empty = never
	EditedAt  time.Time
	Entities  []Ref
	Locations []Ref
}

// Ref links a cohort to an entity or a location by id.
type Ref struct {
	ID   int
	Role string // empty = actor / where
}

// Entity is a dictionary row: a person, a country, a work, ...
type Entity struct {
	ID           int
	Kind         string
	Name         string
	Description  string
	StartYear    *int
	EndYear      *int
	Significance int
	Cohorts      int    // cohorts that use it
	Status       string // verified | auto | disputed
	EditedBy     string
	EditedAt     time.Time
}

// Location is a dictionary row: a city, a region, a route, ...
type Location struct {
	ID           int
	Kind         string
	Name         string
	Lon, Lat     float64
	HasGeo       bool
	Precision    string // exact | approximate | area
	Significance int
	Cohorts      int
	Status       string // verified | auto | disputed
	EditedBy     string
	EditedAt     time.Time
}

// Connection links two cohorts (data model, 5).
type Connection struct {
	ID            int
	From, To      int // cohort ids
	FromTitle     string
	ToTitle       string
	Direction     string // forward | both
	Category      string // connection category slug
	Description   string
	Effect        string
	EffectReverse string
	Status        string
	Confidence    float64 // v0.7: how sure the agent was; 0 for a connection typed by a person
	Generated     bool    // v0.7: proposed by an agent
	DuplicateOf   int     // v0.7: published connection id this candidate repeats (0 if none)
	EditedBy      string
	EditedAt      time.Time
}

// ConnCategory is a class of connections (cause, response, influence, following, ...).
type ConnCategory struct {
	Slug        string
	Name        string
	Description string // shown to the connection builder agent
	Colour      string // #rrggbb, the colour of the line on the map
	Directed    bool
}

// Usage counts what still points at a row: the numbers a delete is checked
// against.
type Usage struct {
	Cohorts     int
	Connections int
	Children    int
}

// Entity and location kinds the store accepts (migrations/0001_init.sql).
var (
	EntityKinds   = []string{"person", "country", "empire", "dynasty", "organisation", "people", "religion", "work", "other"}
	LocationKinds = []string{"city", "site", "region", "country_area", "sea", "river", "mountain", "island", "route", "other"}
	Precisions    = []string{"exact", "approximate", "area"}
)

// FormatYear renders a signed year, e.g. -44 -> "44 BCE".
func FormatYear(y int) string {
	if y < 0 {
		return fmt.Sprintf("%d BCE", -y)
	}
	return strconv.Itoa(y)
}

// Candidate is a cohort proposed by an agent that waits for review.
type Candidate struct {
	Cohort
	Confidence float64
	Status     string // pending | approved | rejected
	Job        int
	// DuplicateOf is the id of the cohort in the database that this candidate
	// repeats (v0.7), 0 for an ordinary candidate. Such a candidate is not
	// accepted: a person replaces or merges it into that cohort, rejects it or
	// deletes it.
	DuplicateOf int
}

// ChatMsg is one line of the dialog with the AI agents.
type ChatMsg struct {
	From string // user | agent
	Text string
	At   time.Time
	Job  int // job id the message refers to, 0 if none

	// Set for messages that come from the agents container (v0.6); empty in the mock.
	Agent     string // which agent spoke: concierge, researcher, resolver
	Kind      string // message (default) | handoff | llm_call | error
	To        string // handoff: the agent that gets the work
	JobID     string // the job the message belongs to
	Model     string // llm_call: the model that answered
	Tokens    int    // llm_call: prompt plus completion tokens
	LatencyMS int    // llm_call
}

// Query is the state of the query panel. It lives in the URL (spec 11.2).
type Query struct {
	Submitted bool            // false = panel untouched = every category selected
	Cats      map[string]bool // selected category slugs (when Submitted)
	Ents      map[string]bool // selected entity names; empty = no entity filter
	Locs      map[string]bool // selected place names; empty = no place filter
	CatSearch string          // text typed into the category list search
	EntSearch string          // text typed into the entity list search
	LocSearch string          // text typed into the location list search
	From, To  int
	HasFrom   bool
	HasTo     bool
	Text      string

	// Connection lines (v0.7). HideAll hides every line. HideConns holds the
	// connections whose state is the opposite of HideAll: hidden while HideAll
	// is off, shown while it is on. The state lives in the URL (hall, hc) so it
	// works without JavaScript and survives clicks on markers and rows.
	HideAll   bool
	HideConns map[int]bool
}

// ConnHidden reports whether the line of connection id is hidden.
func (q Query) ConnHidden(id int) bool { return q.HideAll != q.HideConns[id] }

// HideIDs lists the connections whose state differs from HideAll, in order. The query
// form carries them as hidden inputs so that "Show me" keeps the hidden lines.
func (q Query) HideIDs() []int {
	ids := make([]int, 0, len(q.HideConns))
	for id, on := range q.HideConns {
		if on {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids
}

// WithHidden returns the query with the line of connection id hidden (hide) or shown.
func (q Query) WithHidden(id int, hide bool) Query {
	c := q.Clone()
	if hide == c.HideAll {
		delete(c.HideConns, id) // the default state of every line
	} else {
		c.HideConns[id] = true
	}
	return c
}

// WithAllHidden returns the query with every line hidden (hide) or shown; the single
// choices made before are dropped.
func (q Query) WithAllHidden(hide bool) Query {
	c := q.Clone()
	c.HideAll, c.HideConns = hide, map[int]bool{}
	return c
}

// Skip names filters that Match leaves out. Facet counts of a list must ignore
// that list's own filter, otherwise the other values would all show 0.
type Skip int

// Filters that can be skipped.
const (
	SkipCats Skip = 1 << iota
	SkipEnts
	SkipLocs
)

// ParseQuery reads the query panel parameters.
func ParseQuery(v url.Values) Query {
	q := Query{Cats: map[string]bool{}, Ents: map[string]bool{}, Locs: map[string]bool{},
		Text:      strings.TrimSpace(v.Get("q")),
		CatSearch: strings.TrimSpace(v.Get("cs")),
		EntSearch: strings.TrimSpace(v.Get("es")),
		LocSearch: strings.TrimSpace(v.Get("ls"))}
	q.Submitted = v.Get("f") == "1"
	q.HideAll = v.Get("hall") == "1"
	q.HideConns = map[int]bool{}
	for _, s := range v["hc"] {
		if id, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && id > 0 {
			q.HideConns[id] = true
		}
	}
	for _, c := range v["cat"] {
		q.Cats[c] = true
	}
	for _, e := range v["ent"] {
		if e = strings.TrimSpace(e); e != "" {
			q.Ents[e] = true
		}
	}
	for _, l := range v["loc"] {
		if l = strings.TrimSpace(l); l != "" {
			q.Locs[l] = true
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v.Get("from"))); err == nil {
		q.From, q.HasFrom = n, true
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v.Get("to"))); err == nil {
		q.To, q.HasTo = n, true
	}
	return q
}

// CatSelected reports whether a category passes the category filter.
func (q Query) CatSelected(slug string) bool {
	return !q.Submitted || q.Cats[slug]
}

// EntSelected reports whether an entity passes the entity filter: with no
// entity selected every entity passes.
func (q Query) EntSelected(name string) bool {
	return len(q.Ents) == 0 || q.Ents[name]
}

// LocSelected reports whether a place passes the location filter: with no
// place selected every place passes.
func (q Query) LocSelected(name string) bool {
	return len(q.Locs) == 0 || q.Locs[name]
}

// Fold lower-cases text for searching and treats "ё" as "е", because people
// usually type "Петр" for "Пётр". static/app.js applies the same rule.
func Fold(s string) string {
	return strings.NewReplacer("ё", "е", "Ё", "е").Replace(strings.ToLower(s))
}

// NameMatch is the list search: every word must occur in the name, ignoring
// case (also for Cyrillic) and the ё/е difference.
func NameMatch(name, search string) bool {
	n := Fold(name)
	for _, w := range strings.Fields(Fold(search)) {
		if !strings.Contains(n, w) {
			return false
		}
	}
	return true
}

// Clone returns a deep copy, so callers can change the selections.
func (q Query) Clone() Query {
	c := q
	c.Cats = make(map[string]bool, len(q.Cats))
	for k, v := range q.Cats {
		c.Cats[k] = v
	}
	c.Ents = make(map[string]bool, len(q.Ents))
	for k, v := range q.Ents {
		c.Ents[k] = v
	}
	c.Locs = make(map[string]bool, len(q.Locs))
	for k, v := range q.Locs {
		c.Locs[k] = v
	}
	c.HideConns = make(map[int]bool, len(q.HideConns))
	for k, v := range q.HideConns {
		c.HideConns[k] = v
	}
	return c
}

// Match applies the query. Values within a field are OR, fields are AND
// (spec 11.2). Skip leaves out the named filters, which is what the facet
// counts of each list need.
func (q Query) Match(c Cohort, skip Skip) bool {
	if skip&SkipCats == 0 && !q.CatSelected(c.Category) {
		return false
	}
	if skip&SkipEnts == 0 && !q.EntSelected(c.Entity) {
		return false
	}
	if skip&SkipLocs == 0 && !q.LocSelected(c.Place) {
		return false
	}
	if q.HasFrom && c.Year < q.From {
		return false
	}
	if q.HasTo && c.Year > q.To {
		return false
	}
	if q.Text != "" {
		parts := []string{
			c.Title,
			c.Entity,
			c.Place,
			c.Summary,
			c.Category,
			c.Source,
			c.Status,
			c.EditedBy,
			strconv.Itoa(c.Year),
			FormatYear(c.Year),
		}
		if c.YearTo != 0 {
			parts = append(parts, strconv.Itoa(c.YearTo), FormatYear(c.YearTo))
		}
		if c.Significance != 0 {
			parts = append(parts, strconv.Itoa(c.Significance))
		}
		for _, r := range c.Entities {
			if r.Role != "" {
				parts = append(parts, r.Role)
			}
		}
		for _, r := range c.Locations {
			if r.Role != "" {
				parts = append(parts, r.Role)
			}
		}
		hay := Fold(strings.Join(parts, " "))
		for _, w := range strings.Fields(Fold(q.Text)) {
			if !strings.Contains(hay, w) {
				return false
			}
		}
	}
	return true
}

// Filter returns the matching cohorts ordered by year, then significance.
func (q Query) Filter(all []Cohort) []Cohort {
	var out []Cohort
	for _, c := range all {
		if q.Match(c, 0) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Year != out[j].Year {
			return out[i].Year < out[j].Year
		}
		return out[i].Significance > out[j].Significance
	})
	return out
}

// Values encodes the query as URL parameters.
func (q Query) Values() url.Values {
	v := url.Values{}
	if q.Submitted {
		v.Set("f", "1")
		slugs := make([]string, 0, len(q.Cats))
		for s := range q.Cats {
			slugs = append(slugs, s)
		}
		sort.Strings(slugs)
		for _, s := range slugs {
			v.Add("cat", s)
		}
	}
	if len(q.Ents) > 0 {
		names := make([]string, 0, len(q.Ents))
		for e := range q.Ents {
			names = append(names, e)
		}
		sort.Strings(names)
		for _, e := range names {
			v.Add("ent", e)
		}
	}
	if len(q.Locs) > 0 {
		names := make([]string, 0, len(q.Locs))
		for l := range q.Locs {
			names = append(names, l)
		}
		sort.Strings(names)
		for _, l := range names {
			v.Add("loc", l)
		}
	}
	if q.CatSearch != "" {
		v.Set("cs", q.CatSearch)
	}
	if q.EntSearch != "" {
		v.Set("es", q.EntSearch)
	}
	if q.LocSearch != "" {
		v.Set("ls", q.LocSearch)
	}
	if q.HasFrom {
		v.Set("from", strconv.Itoa(q.From))
	}
	if q.HasTo {
		v.Set("to", strconv.Itoa(q.To))
	}
	if q.Text != "" {
		v.Set("q", q.Text)
	}
	if q.HideAll {
		v.Set("hall", "1")
	}
	ids := make([]int, 0, len(q.HideConns))
	for id, on := range q.HideConns {
		if on {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	for _, id := range ids {
		v.Add("hc", strconv.Itoa(id))
	}
	return v
}

// Link returns a /map URL that keeps the query and selects a cohort.
func (q Query) Link(sel int) string { return q.LinkTo("/map", sel) }

// LinkTo is Link for another page that shares the query panel (the Edit tab).
func (q Query) LinkTo(base string, sel int) string {
	v := q.Values()
	if sel > 0 {
		v.Set("sel", strconv.Itoa(sel))
	}
	if len(v) == 0 {
		return base
	}
	return base + "?" + v.Encode()
}

// LinkConn returns a URL that keeps the query and selects both a cohort and a connection.
func (q Query) LinkConn(base string, sel, csel int) string {
	v := q.Values()
	if sel > 0 {
		v.Set("sel", strconv.Itoa(sel))
	}
	if csel > 0 {
		v.Set("csel", strconv.Itoa(csel))
	}
	if len(v) == 0 {
		return base
	}
	return base + "?" + v.Encode()
}

// Active reports whether any filter narrows the full set.
func (q Query) Active() bool {
	return q.Submitted || len(q.Ents) > 0 || len(q.Locs) > 0 || q.HasFrom || q.HasTo || q.Text != ""
}

// Snapshot is the set of filters applied on the Map tab at one moment, saved under
// a name (v0.7). Filters is the query as URL parameters, the same ones the Map tab
// keeps in its address (f, cat, ent, loc, from, to, q, hall, hc); the list searches
// (cs, es, ls) and the selection (sel, csel) are not part of it.
type Snapshot struct {
	ID          int
	Name        string
	Description string
	Filters     url.Values
	CreatedBy   string
	CreatedAt   time.Time
}

// SnapshotOf takes a snapshot of the filters of q.
func SnapshotOf(q Query, name, description, by string) Snapshot {
	q.CatSearch, q.EntSearch, q.LocSearch = "", "", ""
	return Snapshot{Name: name, Description: description, Filters: q.Values(), CreatedBy: by}
}

// Query restores the filters of the snapshot.
func (s Snapshot) Query() Query { return ParseQuery(s.Filters) }

// Href is the Map tab address that restores the snapshot.
func (s Snapshot) Href() string { return s.Query().Link(0) }

// Summary describes the filters in one line, for lists.
func (s Snapshot) Summary() string {
	q := s.Query()
	var parts []string
	list := func(label string, m map[string]bool) {
		if len(m) == 0 {
			return
		}
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		parts = append(parts, label+": "+strings.Join(names, ", "))
	}
	if q.Submitted {
		if len(q.Cats) == 0 {
			parts = append(parts, "categories: none")
		} else {
			list("categories", q.Cats)
		}
	}
	list("entities", q.Ents)
	list("locations", q.Locs)
	if q.HasFrom || q.HasTo {
		from, to := "...", "..."
		if q.HasFrom {
			from = FormatYear(q.From)
		}
		if q.HasTo {
			to = FormatYear(q.To)
		}
		parts = append(parts, "time: "+from+" - "+to)
	}
	if q.Text != "" {
		parts = append(parts, "text: "+q.Text)
	}
	switch hc := len(q.HideConns); {
	case q.HideAll && hc == 0:
		parts = append(parts, "connection lines: all hidden")
	case q.HideAll:
		parts = append(parts, fmt.Sprintf("connection lines: all hidden except %d", hc))
	case hc > 0:
		parts = append(parts, fmt.Sprintf("connection lines: %d hidden", hc))
	}
	if len(parts) == 0 {
		return "no filters (everything shown)"
	}
	return strings.Join(parts, " · ")
}
