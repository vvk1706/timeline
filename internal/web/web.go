// Package web is the presentation layer: server-rendered HTML pages with two
// tabs (Map and Agents). Every page works without JavaScript (spec section 13,
// rule R1); static/app.js and static/map.js only enhance it.
package web

import (
	"crypto/rand"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"chronomap/internal/mapsvg"
	"chronomap/internal/model"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Backend is the seam between the pages and the data (spec D16). The in-memory
// mock and the Kafka-backed remote backend both implement it.
type Backend interface {
	Categories() []model.Category
	Cohorts() []model.Cohort
	Cohort(id int) (model.Cohort, bool)
	Candidates() []model.Candidate
	// Chat returns the dialog of conversation conv (v0.6); Say sends the person's
	// message by into it. A conversation belongs to one browser (cookie).
	Chat(conv string) []model.ChatMsg
	Say(conv, by, text string)
	// CompleteDialog ends conversation conv as the person by: the store keeps the
	// whole dialog for review (Command Centre) and the next Chat starts empty
	// under a new conversation id. A refused or failed completion returns the reason.
	CompleteDialog(conv, by string) error
	Review(id int, approve bool)
	// ResolveDuplicate settles a candidate that repeats an existing cohort (v0.7):
	// replace overwrites the cohort with the candidate, otherwise they are merged.
	ResolveDuplicate(id int, replace bool) error
	// ResolveDuplicateConnection settles a connection candidate that repeats a
	// published connection (v0.7): replace overwrites it, otherwise they are merged.
	ResolveDuplicateConnection(id int, replace bool) error
	ApproveAbove(min float64) int

	// Manual edits (v0.5/v0.7). Every write carries the id of the person (by); the store
	// tags the row with it and the time. A refused write returns the reason.
	AllCohorts() []model.Cohort
	Entities() []model.Entity
	Locations() []model.Location
	ConnCategories() []model.ConnCategory
	Connections(cohortID int) []model.Connection
	// Connection candidates (v0.7). AllConnections lists every connection of every
	// status; ReviewConnection accepts or rejects a candidate; FindConnections asks the
	// connection builder agent to look for connections among the cohorts ids, or among
	// all published cohorts; SaveConnCategory adds a connection category.
	AllConnections() []model.Connection
	ReviewConnection(id int, approve bool) error
	FindConnections(conv, by string, ids []int, all bool) error
	SaveConnCategory(by string, c model.ConnCategory) error
	Usage(target string, id int) model.Usage
	SaveEntity(by string, e model.Entity) (int, error)
	SaveLocation(by string, l model.Location) (int, error)
	SaveCohort(by string, c model.Cohort) (int, error)
	SaveConnection(by string, k model.Connection) (int, error)
	Delete(by, target string, id int, withConnections bool) error

	// v0.7: the Command Centre switch that allows editing in web, and the
	// category rows that the edit window of the Map tab changes.
	EditEnabled() bool
	SaveCategory(by string, c model.Category) error
	DeleteCategory(by, slug string) error

	// v0.7: snapshots of the Map tab filters. SaveSnapshot stores the filters q under a
	// name (empty = the timestamp of the save) as the person by; Snapshots lists them,
	// newest first.
	SaveSnapshot(by, name, description string, q model.Query) (int, error)
	Snapshots() []model.Snapshot
}

// Server wires the pages to a backend.
type Server struct {
	be    Backend
	tpl   *template.Template
	base  string // base map SVG path
	mux   *http.ServeMux
	ready bool

	editor string // id of the person who edits (spec D11: no login, a configured id)
}

// DefaultEditor is the user id on manual edits when none is configured.
const DefaultEditor = "local-editor"

// SetEditor sets the user id stamped on manual edits.
func (s *Server) SetEditor(id string) {
	if id = strings.TrimSpace(id); id != "" {
		s.editor = id
	}
}

// New builds the server. geojson is the Natural Earth country layer.
func New(be Backend, geojson []byte) (*Server, error) {
	base, err := mapsvg.BasePath(geojson)
	if err != nil {
		return nil, fmt.Errorf("base map: %w", err)
	}
	s := &Server{be: be, base: base, editor: DefaultEditor}
	s.tpl, err = template.New("").Funcs(template.FuncMap{
		"year":  model.FormatYear,
		"pct":   func(f float64) string { return strconv.Itoa(int(f*100 + 0.5)) },
		"time":  func(t interface{ Format(string) string }) string { return t.Format("15:04") },
		"stamp": func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") },
	}).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/map", http.StatusSeeOther)
	})
	s.mux.HandleFunc("GET /map", s.mapPage)
	s.mux.HandleFunc("GET /agents", s.agentsPage)
	s.mux.HandleFunc("POST /agents/chat", s.chat)
	s.mux.HandleFunc("POST /agents/review", s.review)
	s.mux.HandleFunc("POST /agents/connections", s.findConnections)
	s.mux.HandleFunc("POST /agents/connection-review", s.reviewConnection)
	s.mux.HandleFunc("POST /agents/connection-category", s.connCategory)
	s.mux.HandleFunc("POST /agents/complete", s.completeDialog)
	s.mux.HandleFunc("GET /map/edit", s.mapEditForm)
	s.mux.HandleFunc("POST /map/edit/{kind}/save", s.mapEditSave)
	s.mux.HandleFunc("POST /map/edit/{kind}/delete", s.mapEditDelete)
	s.mux.HandleFunc("GET /map/snapshot/save", s.snapshotForm)
	s.mux.HandleFunc("POST /map/snapshot/save", s.snapshotSave)
	s.mux.HandleFunc("GET /map/snapshot/load", s.snapshotLoad)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "ok")
	})
	s.mux.Handle("GET /static/", http.FileServerFS(assets))
	return s, nil
}

// Handler returns the HTTP handler with security headers (spec section 9).
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if r.URL.Path == "/map" || strings.HasPrefix(r.URL.Path, "/map/edit") || strings.HasPrefix(r.URL.Path, "/map/snapshot") || r.URL.Path == "/agents" {
			h.Set("Cache-Control", "no-store")
		}
		s.mux.ServeHTTP(w, r)
	})
}

// ---------- view models ----------

type facet struct {
	Category model.Category
	Count    int
	Checked  bool
	Swatch   template.HTML
}

// entFacet is one row of a name list (entities or locations).
type entFacet struct {
	Name    string
	Count   int
	Checked bool
	ID      int // dictionary row of the name, 0 when there is none; the edit window opens on it (v0.7)
}

// listView is one query list (categories or entities): the rows that pass the
// list search, the selections the search hides (kept as hidden inputs so a
// search never drops them) and the bulk-select links.
type listView struct {
	Search   string
	Shown    int
	Total    int
	Selected int
	AllHref  string // select everything shown
	NoneHref string // deselect everything shown
}

type chip struct {
	Label string
	Href  string // link that removes this filter
}

type legendItem struct {
	Name   string
	Swatch template.HTML
}

type cohortRow struct {
	model.Cohort
	CatName string
	Swatch  template.HTML
	Href    string
	Sel     bool
	Flag    string // status of a cohort that is not published
}

type candRow struct {
	model.Candidate
	IsConnection bool
	FromTitle    string
	ToTitle      string
	Direction    string
	Effect       string
	CatName      string
	Swatch       template.HTML
	Href         string
	Sel          bool
	Existing     string // link to the cohort in the database that this candidate repeats ("" if none)
}

type connRow struct {
	model.Connection
	Href       string
	Sel        bool
	Hidden     bool   // its line is hidden on the map
	ToggleHref string // hides or shows its line
	CatName    string
	Swatch     template.HTML // colour of its line
}

// pickRow is one cohort in the chooser of the Find connections form.
type pickRow struct {
	ID    int
	Label string
}

type snippetItem struct {
	Name   string
	Swatch template.HTML
	IsNew  bool
}

type agentSnippets struct {
	Category  *snippetItem
	Locations []snippetItem
	Entities  []snippetItem
	From      *snippetItem
	To        *snippetItem
}

type pageData struct {
	Tab          string
	Map          template.HTML
	Q            model.Query
	Facets       []facet
	Ents         []entFacet
	Locs         []entFacet
	CatList      listView
	EntList      listView
	LocList      listView
	HidCats      []string // selected categories hidden by the list search
	HidEnts      []string // selected entities hidden by the list search
	HidLocs      []string // selected locations hidden by the list search
	Chips        []chip
	Rows         []cohortRow
	Total        int
	Selected     *cohortRow
	Conns        []connRow
	SelectedConn *connRow
	Legend       []legendItem
	Years        string
	// connection lines (v0.7)
	LinesShown, LinesTotal int
	HideAllHref            string
	ShowAllHref            string
	// agents tab: connection candidates, the chooser and the categories of the Find connections form
	ConnCands []connRow
	Pick      []pickRow
	ConnCats  []model.ConnCategory
	// agents tab
	Chat          []model.ChatMsg
	Refresh       int // seconds until the page reloads itself, 0 = never
	RefreshURL    string
	Cands         []candRow
	AgentSnippets agentSnippets
	SelID         int
	CselID        int
	Pending       int
	Notice        string
	ConnNotice    string // result of the last Find connections / review of a connection candidate
	EditOn        bool   // editing is switched on in the Command Centre (v0.7)
	DialogNote    string // result of Complete dialog, shown in the dialog panel
	QueryRaw      string
	SnapNote      string    // result of the last Snapshot save (v0.7)
	Snap          *snapView // the snapshot window as a page, for browsers without JavaScript
	Base          string    // path of the page; the query form and its links use it
}

// cat finds a category by slug in the backend's current list.
func (s *Server) cat(slug string) (model.Category, bool) {
	for _, c := range s.be.Categories() {
		if c.Slug == slug {
			return c, true
		}
	}
	return model.Category{}, false
}

func (s *Server) swatch(slug string) template.HTML {
	c, ok := s.cat(slug)
	if !ok {
		c, _ = s.cat("other")
	}
	return template.HTML(mapsvg.Swatch(c.Glyph, c.Colour))
}

func (s *Server) catName(slug string) string {
	if c, ok := s.cat(slug); ok {
		return c.Name
	}
	return slug
}

func (s *Server) marker(c model.Cohort, href string, pending, selected bool) mapsvg.Marker {
	cat, ok := s.cat(c.Category)
	if !ok {
		cat, _ = s.cat("other")
	}
	size := 4 + float64(c.Significance)/25
	return mapsvg.Marker{
		Lon: c.Lon, Lat: c.Lat, Colour: cat.Colour, Glyph: cat.Glyph,
		Title:   fmt.Sprintf("%s - %s, %s (%s)", c.Title, c.Place, model.FormatYear(c.Year), cat.Name),
		Href:    href,
		Pending: pending, Selected: selected, Size: size,
	}
}

func (s *Server) legend() []legendItem {
	out := make([]legendItem, 0, len(s.be.Categories()))
	for _, c := range s.be.Categories() {
		out = append(out, legendItem{c.Name, template.HTML(mapsvg.Swatch(c.Glyph, c.Colour))})
	}
	for _, c := range s.be.ConnCategories() {
		out = append(out, legendItem{c.Name + " (connection)", template.HTML(mapsvg.LineSwatch(connColour(c)))})
	}
	return out
}

// connColour is the colour of the lines of a connection category.
func connColour(c model.ConnCategory) string {
	if c.Colour == "" {
		return "#888888"
	}
	return c.Colour
}

// connLine is the line of connection k between its two cohorts.
func connLine(k model.Connection, from, to model.Cohort, colour, href string, pending, selected bool) mapsvg.Line {
	arrow := "\u2192"
	if k.Direction == "both" {
		arrow = "\u2194"
	}
	return mapsvg.Line{
		Lon1: from.Lon, Lat1: from.Lat, Lon2: to.Lon, Lat2: to.Lat, Colour: colour,
		Title: fmt.Sprintf("%s %s %s (%s)", from.Title, arrow, to.Title, k.Category),
		Href:  href, Both: k.Direction == "both", Pending: pending, Selected: selected,
	}
}

func (s *Server) render(w http.ResponseWriter, name string, d pageData) {
	s.renderStatus(w, http.StatusOK, name, d)
}

func (s *Server) renderStatus(w http.ResponseWriter, status int, name string, d pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.tpl.ExecuteTemplate(w, name, d); err != nil {
		slog.Error("render", "template", name, "err", err)
	}
}

func selID(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("sel"))
	return n
}

func cselID(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("csel"))
	return n
}

// ---------- Map tab ----------

func (s *Server) mapPage(w http.ResponseWriter, r *http.Request) {
	q := model.ParseQuery(r.URL.Query())
	all := s.be.Cohorts()
	matches := q.Filter(all)
	sel := selID(r)
	csel := cselID(r)

	d := pageData{Tab: "map", Base: "/map", SnapNote: r.URL.Query().Get("snote"), Q: q, Total: len(matches), Legend: s.legend(), EditOn: s.be.EditEnabled()}
	s.buildLists(&d, q, all)

	var markers []mapsvg.Marker
	// draw big significance last so small markers stay clickable
	byDraw := append([]model.Cohort(nil), matches...)
	sort.SliceStable(byDraw, func(i, j int) bool { return byDraw[i].Significance > byDraw[j].Significance })
	for _, c := range byDraw {
		href := q.Link(c.ID)
		if c.ID == sel {
			href = q.Link(0) // a second click on the selected marker clears the selection
		}
		m := s.marker(c, href, false, c.ID == sel)
		if d.EditOn {
			m.EditID = c.ID
		}
		markers = append(markers, m)
	}
	conns := s.be.AllConnections()
	connCats := map[string]model.ConnCategory{}
	for _, c := range s.be.ConnCategories() {
		connCats[c.Slug] = c
	}
	onMap := make(map[int]model.Cohort, len(matches))
	for _, c := range matches {
		onMap[c.ID] = c
	}
	var lines []mapsvg.Line
	for _, k := range conns {
		from, ok1 := onMap[k.From]
		to, ok2 := onMap[k.To]
		if k.Status != "published" || !ok1 || !ok2 {
			continue
		}
		d.LinesTotal++
		if q.ConnHidden(k.ID) {
			continue
		}
		d.LinesShown++
		href := q.LinkConn(d.Base, sel, k.ID)
		if k.ID == csel {
			href = q.LinkConn(d.Base, sel, 0)
		}
		lines = append(lines, connLine(k, from, to, connColour(connCats[k.Category]), href, false, k.ID == csel))
	}
	d.HideAllHref = q.WithAllHidden(true).LinkConn(d.Base, sel, csel)
	d.ShowAllHref = q.WithAllHidden(false).LinkConn(d.Base, sel, csel)
	d.Map = template.HTML(mapsvg.RenderLines(s.base, lines, markers, fmt.Sprintf("Map with %d cohorts and %d connections", len(matches), d.LinesShown)))

	d.Chips = s.chips(d.Base, r.URL.Query(), q)
	for i, c := range matches {
		if i >= 200 {
			break
		}
		href := q.Link(c.ID)
		if c.ID == sel {
			href = q.Link(0)
		}
		row := cohortRow{Cohort: c, CatName: s.catName(c.Category), Swatch: s.swatch(c.Category), Href: href, Sel: c.ID == sel}
		d.Rows = append(d.Rows, row)
		if row.Sel {
			rc := row
			d.Selected = &rc
		}
	}
	if d.Selected == nil && sel > 0 {
		if c, ok := s.be.Cohort(sel); ok {
			d.Selected = &cohortRow{Cohort: c, CatName: s.catName(c.Category), Swatch: s.swatch(c.Category), Href: q.Link(0), Sel: true}
		}
	}
	// The Connections list: the connections of the selected cohort, or every connection
	// while no cohort is selected - only those available on the map (published, both
	// cohorts among the cohorts presented).
	var list []model.Connection
	if d.Selected != nil {
		list = s.be.Connections(d.Selected.ID)
	} else {
		list = conns
	}
	for _, k := range list {
		_, ok1 := onMap[k.From]
		_, ok2 := onMap[k.To]
		if k.Status != "published" || !ok1 || !ok2 {
			continue
		}
		href := q.LinkConn(d.Base, sel, k.ID)
		if k.ID == csel {
			href = q.LinkConn(d.Base, sel, 0)
		}
		cat, known := connCats[k.Category]
		row := connRow{
			Connection: k,
			Href:       href,
			Sel:        k.ID == csel,
			Hidden:     q.ConnHidden(k.ID),
			CatName:    k.Category,
			Swatch:     template.HTML(mapsvg.LineSwatch(connColour(cat))),
		}
		if known {
			row.CatName = cat.Name
		}
		row.ToggleHref = q.WithHidden(k.ID, !row.Hidden).LinkConn(d.Base, sel, csel)
		d.Conns = append(d.Conns, row)
		if row.Sel {
			rc := row
			d.SelectedConn = &rc
		}
	}
	s.render(w, "map", d)
}

// buildLists fills the three query lists. Each list's counts ignore that list's
// own filter, so the other values keep meaningful numbers (faceted search).
func (s *Server) buildLists(d *pageData, q model.Query, all []model.Cohort) {
	catCount := map[string]int{}
	entCount := map[string]int{}
	locCount := map[string]int{}
	for _, c := range all {
		if q.Match(c, model.SkipCats) {
			catCount[c.Category]++
		}
		if q.Match(c, model.SkipEnts) {
			entCount[c.Entity]++
		}
		if _, ok := entCount[c.Entity]; !ok {
			entCount[c.Entity] = 0 // entity exists but is filtered out by other fields
		}
		if q.Match(c, model.SkipLocs) {
			locCount[c.Place]++
		}
		if _, ok := locCount[c.Place]; !ok {
			locCount[c.Place] = 0
		}
	}

	// categories
	var shownCats []string
	d.CatList = listView{Search: q.CatSearch, Total: len(s.be.Categories())}
	for _, cat := range s.be.Categories() {
		checked := q.CatSelected(cat.Slug)
		if checked {
			d.CatList.Selected++
		}
		if !model.NameMatch(cat.Name, q.CatSearch) {
			if checked {
				d.HidCats = append(d.HidCats, cat.Slug)
			}
			continue
		}
		shownCats = append(shownCats, cat.Slug)
		d.Facets = append(d.Facets, facet{cat, catCount[cat.Slug], checked,
			template.HTML(mapsvg.Swatch(cat.Glyph, cat.Colour))})
	}
	d.CatList.Shown = len(shownCats)
	all1, none1 := q.Clone(), q.Clone()
	// materialise the implicit "everything selected" before changing it
	for _, cat := range s.be.Categories() {
		if q.CatSelected(cat.Slug) {
			all1.Cats[cat.Slug], none1.Cats[cat.Slug] = true, true
		}
	}
	all1.Submitted, none1.Submitted = true, true
	for _, slug := range shownCats {
		all1.Cats[slug] = true
		delete(none1.Cats, slug)
	}
	d.CatList.AllHref, d.CatList.NoneHref = all1.LinkTo(d.Base, 0), none1.LinkTo(d.Base, 0)

	d.Ents, d.EntList, d.HidEnts = nameList(entCount, q.Ents, q.EntSearch, func(on bool, names []string) string {
		c := q.Clone()
		for _, n := range names {
			if on {
				c.Ents[n] = true
			} else {
				delete(c.Ents, n)
			}
		}
		return c.LinkTo(d.Base, 0)
	})
	d.Locs, d.LocList, d.HidLocs = nameList(locCount, q.Locs, q.LocSearch, func(on bool, names []string) string {
		c := q.Clone()
		for _, n := range names {
			if on {
				c.Locs[n] = true
			} else {
				delete(c.Locs, n)
			}
		}
		return c.LinkTo(d.Base, 0)
	})
	if !s.be.EditEnabled() {
		return
	}
	entID, locID := map[string]int{}, map[string]int{}
	for _, e := range s.be.Entities() {
		if entID[e.Name] == 0 {
			entID[e.Name] = e.ID
		}
	}
	for _, l := range s.be.Locations() {
		if locID[l.Name] == 0 {
			locID[l.Name] = l.ID
		}
	}
	for i := range d.Ents {
		d.Ents[i].ID = entID[d.Ents[i].Name]
	}
	for i := range d.Locs {
		d.Locs[i].ID = locID[d.Locs[i].Name]
	}
}

// nameList builds a list of free names (entities, places): most cohorts first,
// then by name. Only names that pass the list search are returned as rows; the
// selected ones the search hides are returned separately. link gives the URL
// that selects (on) or deselects every shown name.
func nameList(counts map[string]int, sel map[string]bool, search string, link func(on bool, names []string) string) ([]entFacet, listView, []string) {
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	lv := listView{Search: search, Total: len(names), Selected: len(sel)}
	var rows []entFacet
	var shownNames []string
	shown := map[string]bool{}
	for _, n := range names {
		if !model.NameMatch(n, search) {
			continue
		}
		shown[n] = true
		shownNames = append(shownNames, n)
		rows = append(rows, entFacet{Name: n, Count: counts[n], Checked: sel[n]})
	}
	lv.Shown = len(rows)
	lv.AllHref, lv.NoneHref = link(true, shownNames), link(false, shownNames)
	hid := make([]string, 0)
	for n := range sel {
		if !shown[n] {
			hid = append(hid, n)
		}
	}
	sort.Strings(hid)
	return rows, lv, hid
}

// chips builds the active-filter chips; each removes one filter (spec 11.3 a).
func (s *Server) chips(base string, v url.Values, q model.Query) []chip {
	var out []chip
	without := func(keys ...string) string {
		n := url.Values{}
		for k, vals := range v {
			skip := false
			for _, x := range keys {
				if k == x {
					skip = true
				}
			}
			if !skip && k != "sel" && k != "do" && k != "id" && k != "notice" && k != "dnotice" && k != "snote" {
				n[k] = vals
			}
		}
		if len(n) == 0 {
			return base
		}
		return base + "?" + n.Encode()
	}
	if q.Submitted {
		if len(q.Cats) == len(s.be.Categories()) {
			// all selected: no narrowing, no chip
		} else {
			names := make([]string, 0, len(q.Cats))
			for _, c := range s.be.Categories() {
				if q.Cats[c.Slug] {
					names = append(names, c.Name)
				}
			}
			label := "categories: " + strings.Join(names, ", ")
			if len(names) == 0 {
				label = "categories: none"
			}
			out = append(out, chip{label, without("f", "cat")})
		}
	}
	if len(q.Ents) > 0 {
		names := make([]string, 0, len(q.Ents))
		for e := range q.Ents {
			names = append(names, e)
		}
		sort.Strings(names)
		out = append(out, chip{"entities: " + strings.Join(names, ", "), without("ent")})
	}
	if len(q.Locs) > 0 {
		names := make([]string, 0, len(q.Locs))
		for l := range q.Locs {
			names = append(names, l)
		}
		sort.Strings(names)
		out = append(out, chip{"locations: " + strings.Join(names, ", "), without("loc")})
	}
	if q.HasFrom || q.HasTo {
		from, to := "...", "..."
		if q.HasFrom {
			from = model.FormatYear(q.From)
		}
		if q.HasTo {
			to = model.FormatYear(q.To)
		}
		out = append(out, chip{"time: " + from + " - " + to, without("from", "to")})
	}
	if q.Text != "" {
		out = append(out, chip{"text: " + q.Text, without("q")})
	}
	return out
}

// ---------- Agents tab ----------

func (s *Server) agentsPage(w http.ResponseWriter, r *http.Request) {
	sel := selID(r)
	csel := cselID(r)
	if sel != 0 && csel != 0 {
		csel = 0
	}
	// from/to come from the time gauge and only narrow the map; only the year part of the query is used
	q := model.ParseQuery(r.URL.Query())
	conv := s.conversation(w, r)
	d := pageData{Tab: "agents", Q: q, Chat: s.be.Chat(conv), SelID: sel, CselID: csel}
	if working(d.Chat, time.Now()) {
		// No JavaScript needed (R1): the page reloads itself while the agents work.
		// The URL must differ from the current one by more than its fragment: the form
		// post redirects to /agents#chat-end, and a refresh to the same URL plus
		// fragment is only a scroll to the anchor, never a reload. The changing "r"
		// makes it a real navigation; #chat-end keeps the dialog scrolled to the end.
		v := r.URL.Query()
		v.Set("r", strconv.FormatInt(time.Now().Unix(), 10))
		d.Refresh = refreshSeconds
		d.RefreshURL = "/agents?" + v.Encode() + "#chat-end"
	}
	candHref := func(param string, id int, current int) string {
		v := url.Values{}
		if id != current {
			v.Set(param, strconv.Itoa(id))
		}
		if q.HasFrom {
			v.Set("from", strconv.Itoa(q.From))
		}
		if q.HasTo {
			v.Set("to", strconv.Itoa(q.To))
		}
		if len(v) == 0 {
			return "/agents#review"
		}
		return "/agents?" + v.Encode() + "#review"
	}

	entsByID := map[int]model.Entity{}
	entsByName := map[string]model.Entity{}
	for _, e := range s.be.Entities() {
		entsByID[e.ID] = e
		entsByName[strings.ToLower(strings.TrimSpace(e.Name))] = e
	}
	locsByID := map[int]model.Location{}
	locsByName := map[string]model.Location{}
	for _, l := range s.be.Locations() {
		locsByID[l.ID] = l
		locsByName[strings.ToLower(strings.TrimSpace(l.Name))] = l
	}

	var markers []mapsvg.Marker
	for _, c := range s.be.Cohorts() {
		if q.Match(c, 0) {
			markers = append(markers, s.marker(c, "", false, false))
		}
	}
	for _, c := range s.be.Candidates() {
		if c.Status != "pending" {
			continue
		}
		d.Pending++
		if q.Match(c.Cohort, 0) {
			markers = append(markers, s.marker(c.Cohort, candHref("sel", c.ID, sel), true, c.ID == sel))
		}
	}
	for _, c := range s.be.Candidates() {
		if c.Status != "pending" {
			continue // approved and rejected candidates are decided: they leave the review list
		}
		row := candRow{Candidate: c, CatName: s.catName(c.Category), Swatch: s.swatch(c.Category),
			Href: candHref("sel", c.ID, sel), Sel: c.ID == sel}
		if c.DuplicateOf != 0 {
			row.Existing = "/map?sel=" + strconv.Itoa(c.DuplicateOf)
		}
		d.Cands = append(d.Cands, row)
		if c.ID == sel {
			d.AgentSnippets.Category = &snippetItem{
				Name:   row.CatName,
				Swatch: row.Swatch,
				IsNew:  false,
			}
			d.AgentSnippets.Locations = buildLocSnippets(c.Cohort, locsByID, locsByName)
			d.AgentSnippets.Entities = buildEntSnippets(c.Cohort, entsByID, entsByName)
		}
	}
	// connection candidates: dashed lines between published cohorts, and the review list
	connCats := map[string]model.ConnCategory{}
	d.ConnCats = s.be.ConnCategories()
	for _, c := range d.ConnCats {
		connCats[c.Slug] = c
	}
	onMap := map[int]model.Cohort{}
	for _, c := range s.be.Cohorts() {
		onMap[c.ID] = c
		d.Pick = append(d.Pick, pickRow{ID: c.ID, Label: fmt.Sprintf("%s - %s", c.Title, model.FormatYear(c.Year))})
	}
	var lines []mapsvg.Line
	for _, k := range s.be.AllConnections() {
		if k.Status != "needs_review" {
			continue
		}
		d.Pending++
		cat, known := connCats[k.Category]
		catName := k.Category
		if known {
			catName = cat.Name
		}
		swatch := template.HTML(mapsvg.LineSwatch(connColour(cat)))
		row := connRow{Connection: k, CatName: catName, Swatch: swatch}
		d.ConnCands = append(d.ConnCands, row)
		cRow := candRow{
			Candidate: model.Candidate{
				Cohort: model.Cohort{
					ID:       k.ID,
					Category: k.Category,
					Summary:  k.Description,
				},
				Confidence:  k.Confidence,
				Status:      "pending",
				DuplicateOf: k.DuplicateOf,
			},
			IsConnection: true,
			FromTitle:    k.FromTitle,
			ToTitle:      k.ToTitle,
			Direction:    k.Direction,
			Effect:       k.Effect,
			CatName:      catName,
			Swatch:       swatch,
			Href:         candHref("csel", k.ID, csel),
			Sel:          k.ID == csel,
		}
		if k.DuplicateOf != 0 {
			cRow.Existing = fmt.Sprintf("/map?sel=%d&csel=%d", k.From, k.DuplicateOf)
		}
		d.Cands = append(d.Cands, cRow)
		if k.ID == csel {
			d.AgentSnippets.Category = &snippetItem{
				Name:   catName,
				Swatch: swatch,
				IsNew:  false,
			}
			d.AgentSnippets.From = s.cohortSnippet(k.From, k.FromTitle, onMap)
			d.AgentSnippets.To = s.cohortSnippet(k.To, k.ToTitle, onMap)
		}
		from, ok1 := onMap[k.From]
		to, ok2 := onMap[k.To]
		if ok1 && ok2 && q.Match(from, 0) && q.Match(to, 0) {
			lines = append(lines, connLine(k, from, to, connColour(cat), candHref("csel", k.ID, csel), true, k.ID == csel))
		}
	}
	d.Map = template.HTML(mapsvg.RenderLines(s.base, lines, markers, fmt.Sprintf("Map with published cohorts, %d pending candidates", d.Pending)))
	d.Notice = r.URL.Query().Get("notice")
	d.ConnNotice = r.URL.Query().Get("cnotice")
	d.DialogNote = r.URL.Query().Get("dnotice")
	s.render(w, "agents", d)
}

func buildEntSnippets(c model.Cohort, byID map[int]model.Entity, byName map[string]model.Entity) []snippetItem {
	var out []snippetItem
	seen := map[int]bool{}
	for _, ref := range c.Entities {
		if seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if e, ok := byID[ref.ID]; ok {
			isNew := e.Cohorts <= 1 && (e.Status == "" || e.Status == "auto") && e.EditedBy == ""
			out = append(out, snippetItem{Name: e.Name, IsNew: isNew})
		}
	}
	if len(out) == 0 && strings.TrimSpace(c.Entity) != "" {
		if e, ok := byName[strings.ToLower(strings.TrimSpace(c.Entity))]; ok {
			isNew := e.Cohorts == 0 && (e.Status == "" || e.Status == "auto") && e.EditedBy == ""
			out = append(out, snippetItem{Name: e.Name, IsNew: isNew})
		} else {
			out = append(out, snippetItem{Name: c.Entity, IsNew: true})
		}
	}
	return out
}

func buildLocSnippets(c model.Cohort, byID map[int]model.Location, byName map[string]model.Location) []snippetItem {
	var out []snippetItem
	seen := map[int]bool{}
	for _, ref := range c.Locations {
		if seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if l, ok := byID[ref.ID]; ok {
			isNew := l.Cohorts <= 1 && (l.Status == "" || l.Status == "auto") && l.EditedBy == ""
			out = append(out, snippetItem{Name: l.Name, IsNew: isNew})
		}
	}
	if len(out) == 0 && strings.TrimSpace(c.Place) != "" {
		if l, ok := byName[strings.ToLower(strings.TrimSpace(c.Place))]; ok {
			isNew := l.Cohorts == 0 && (l.Status == "" || l.Status == "auto") && l.EditedBy == ""
			out = append(out, snippetItem{Name: l.Name, IsNew: isNew})
		} else {
			out = append(out, snippetItem{Name: c.Place, IsNew: true})
		}
	}
	return out
}

func (s *Server) cohortSnippet(id int, fallbackTitle string, onMap map[int]model.Cohort) *snippetItem {
	if c, ok := onMap[id]; ok {
		return &snippetItem{Name: c.Title, Swatch: s.swatch(c.Category), IsNew: false}
	}
	if c, ok := s.be.Cohort(id); ok {
		return &snippetItem{Name: c.Title, Swatch: s.swatch(c.Category), IsNew: c.Status != "published"}
	}
	if fallbackTitle != "" {
		return &snippetItem{Name: fallbackTitle, IsNew: false}
	}
	return nil
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.be.Say(s.conversation(w, r), s.editor, r.PostFormValue("text"))
	http.Redirect(w, r, "/agents#chat-end", http.StatusSeeOther)
}

// convCookie holds the id of the browser's conversation with the agents. There is
// no login (D11), so the cookie is the only thing that ties a browser to its dialog.
const convCookie = "chronomap_conversation"

const (
	refreshSeconds = 4
	workingWindow  = 3 * time.Minute // stop reloading when nothing has happened this long
)

// conversation returns the conversation id of the request and sets the cookie
// when the browser has none (or an invalid one).
func (s *Server) conversation(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(convCookie); err == nil && validConv(c.Value) {
		return c.Value
	}
	return setConversation(w, newConvID())
}

// setConversation makes id the conversation of the browser.
func setConversation(w http.ResponseWriter, id string) string {
	http.SetCookie(w, &http.Cookie{Name: convCookie, Value: id, Path: "/", MaxAge: 30 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return id
}

// completeDialog is the Complete dialog button: the store keeps the dialog, and
// the browser gets a new, empty conversation. When the store refuses, the old
// conversation stays and the person is told why.
func (s *Server) completeDialog(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	target := "/agents"
	if err := s.be.CompleteDialog(s.conversation(w, r), s.editor); err != nil {
		target += "?dnotice=" + url.QueryEscape("The dialog could not be completed: "+err.Error())
	} else {
		setConversation(w, newConvID())
		target += "?dnotice=" + url.QueryEscape("Dialog completed and stored. A new dialog has started.")
	}
	http.Redirect(w, r, target+"#chat-end", http.StatusSeeOther)
}

// validConv reports whether v looks like a conversation id (a uuid); anything else
// in the cookie is replaced.
func validConv(v string) bool {
	if len(v) != 36 {
		return false
	}
	for i, r := range v {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if r != '-' {
				return false
			}
		case !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f'):
			return false
		}
	}
	return true
}

func newConvID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // the system random source failing is not recoverable
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// working reports whether the agents are probably still at work: the last line
// is the person's, or an agent's hand-off or model call, and it is recent.
func working(chat []model.ChatMsg, now time.Time) bool {
	if len(chat) == 0 {
		return false
	}
	last := chat[len(chat)-1]
	if now.Sub(last.At) > workingWindow {
		return false
	}
	return last.From == "user" || last.Kind == "handoff" || last.Kind == "llm_call"
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	notice := ""
	kind := r.PostFormValue("kind")
	switch r.PostFormValue("action") {
	case "replace", "merge":
		id, err := strconv.Atoi(r.PostFormValue("id"))
		if err != nil {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		replace := r.PostFormValue("action") == "replace"
		if kind == "connection" {
			if err := s.be.ResolveDuplicateConnection(id, replace); err != nil {
				notice = "Could not " + r.PostFormValue("action") + " the connection candidate: " + err.Error()
			} else if replace {
				notice = "The existing connection was replaced by the candidate."
			} else {
				notice = "The candidate was merged into the existing connection."
			}
		} else {
			if err := s.be.ResolveDuplicate(id, replace); err != nil {
				notice = "Could not " + r.PostFormValue("action") + " the candidate: " + err.Error()
			} else if replace {
				notice = "The existing cohort was replaced by the candidate."
			} else {
				notice = "The candidate was merged into the existing cohort."
			}
		}
	case "approve", "reject":
		id, err := strconv.Atoi(r.PostFormValue("id"))
		if err != nil {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		approve := r.PostFormValue("action") == "approve"
		if kind == "connection" {
			if err := s.be.ReviewConnection(id, approve); err != nil {
				notice = "Could not review the connection: " + err.Error()
			} else if approve {
				notice = "Connection accepted - it is drawn on the Map tab."
			} else {
				notice = "Connection rejected."
			}
		} else {
			s.be.Review(id, approve)
		}
	case "delete":
		// the candidate is removed from the database with its links and connections
		id, err := strconv.Atoi(r.PostFormValue("id"))
		if err != nil {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		target := "cohort"
		if kind == "connection" {
			target = "connection"
		}
		if err := s.be.Delete(s.editor, target, id, true); err != nil {
			notice = "Could not delete the candidate: " + err.Error()
		} else {
			notice = "Candidate deleted."
		}
	case "approve_all":
		min, err := strconv.ParseFloat(r.PostFormValue("min"), 64)
		if err != nil || min < 0 || min > 1 {
			min = 0.8
		}
		notice = fmt.Sprintf("Approved %d candidates with confidence of at least %.0f%%.", s.be.ApproveAbove(min), min*100)
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	target := "/agents"
	if notice != "" {
		target += "?notice=" + url.QueryEscape(notice)
	}
	http.Redirect(w, r, target+"#review", http.StatusSeeOther)
}

// connRedirect sends the browser back to the connection part of the Agents tab.
func connRedirect(w http.ResponseWriter, r *http.Request, notice, anchor string) {
	target := "/agents"
	if notice != "" {
		target += "?cnotice=" + url.QueryEscape(notice)
	}
	http.Redirect(w, r, target+anchor, http.StatusSeeOther)
}

// findConnections asks the connection builder to look for connections among the
// chosen cohorts, or among all of them.
func (s *Server) findConnections(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	all := r.PostFormValue("all") == "1"
	var ids []int
	for _, v := range r.PostForm["cohort"] {
		if id, err := strconv.Atoi(v); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if !all && len(ids) < 2 {
		connRedirect(w, r, "Choose at least two cohorts, or tick \"All cohorts\".", "#connections")
		return
	}
	if err := s.be.FindConnections(s.conversation(w, r), s.editor, ids, all); err != nil {
		connRedirect(w, r, "Could not start the search for connections: "+err.Error(), "#connections")
		return
	}
	http.Redirect(w, r, "/agents#chat-end", http.StatusSeeOther)
}

// reviewConnection accepts or rejects one connection candidate.
func (s *Server) reviewConnection(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id, err := strconv.Atoi(r.PostFormValue("id"))
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	action := r.PostFormValue("action")
	if action != "approve" && action != "reject" {
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	notice := "Connection accepted - it is drawn on the Map tab."
	if action == "reject" {
		notice = "Connection rejected."
	}
	if err := s.be.ReviewConnection(id, action == "approve"); err != nil {
		notice = "Could not " + action + " the connection: " + err.Error()
	}
	connRedirect(w, r, notice, "#review")
}

// connCategory adds a connection category.
func (s *Server) connCategory(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	c := model.ConnCategory{
		Slug:        strings.TrimSpace(r.PostFormValue("slug")),
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Description: strings.TrimSpace(r.PostFormValue("description")),
		Colour:      strings.TrimSpace(r.PostFormValue("colour")),
		Directed:    r.PostFormValue("directed") == "1",
	}
	notice := "Connection category \"" + c.Name + "\" added."
	if err := s.be.SaveConnCategory(s.editor, c); err != nil {
		notice = "Could not add the category: " + err.Error()
	}
	connRedirect(w, r, notice, "#review")
}
