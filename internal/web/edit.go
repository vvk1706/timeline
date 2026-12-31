package web

// The Edit tab (v0.5): the Map layout (map, query panel, results) with forms
// that create, change and delete cohorts, entities, locations and connections.
// It works without JavaScript: every form is a plain POST, a delete asks for a
// ticked confirmation box, and a refused write re-renders the form with the
// reason and the values the person typed.

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"chronomap/internal/mapsvg"
	"chronomap/internal/model"
)

const maxEditBody = 64 << 10

type subTab struct {
	Label  string
	Href   string
	Active bool
}

// cohortForm is the cohort form: the cohort and the picked links. Main is the
// first entity or place, which the map and the lists show.
type cohortForm struct {
	model.Cohort
	MainEnt, MainLoc int
	MoreEnts         map[int]bool
	MoreLocs         map[int]bool
	Exists           bool
}

type pair struct{ K, V string }

// dictRow is one line of the entity or location list.
type dictRow struct {
	ID       int
	Name     string
	Kind     string
	Cohorts  int
	EditedBy string
	EditedAt time.Time
	Href     string
	Sel      bool
}

type editView struct {
	Editor string
	Mode   string // cohort | new | entity | location | connection
	Err    string
	Back   string // the query to come back to, as hidden form input
	Subs   []subTab

	// cohort and connection modes
	Form     cohortForm
	Cats     []model.Category
	Ents     []model.Entity // pickers
	Locs     []model.Location
	Conns    []connRow
	Conn     model.Connection
	ConnEdit bool
	ConnCats []model.ConnCategory
	Others   []model.Cohort
	Role     string // from | to: which end the selected cohort is
	Usage    model.Usage
	NewConn  string // link to the new connection form
	// dictionary modes
	DQ      string
	Hidden  []pair // the query, kept by the dictionary search form
	Dict    []dictRow
	Ent     model.Entity
	Loc     model.Location
	Shown   int
	Total   int
	Kinds   []string
	Precs   []string
	Row     bool // the form edits an existing row
	NewHref string
	// delete
	CanDelete bool
	WhyNot    string
}

// editOverride re-renders a form with what the person typed and why the store
// refused it.
type editOverride struct {
	Err    string
	Cohort *cohortForm
	Entity *model.Entity
	Loc    *model.Location
	Conn   *model.Connection
	Role   string
}

// editHref builds an /edit URL from a query, replacing the given key/value
// pairs (an empty value removes the key). A notice never carries over.
func editHref(qv url.Values, kv ...string) string {
	v := url.Values{}
	for k, vals := range qv {
		if k != "notice" {
			v[k] = vals
		}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			v.Del(kv[i])
		} else {
			v.Set(kv[i], kv[i+1])
		}
	}
	if len(v) == 0 {
		return "/edit"
	}
	return "/edit?" + v.Encode()
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func status(c model.Cohort) string {
	if c.Status == "" || c.Status == "published" {
		return ""
	}
	return strings.ReplaceAll(c.Status, "_", " ")
}

func (s *Server) editPage(w http.ResponseWriter, r *http.Request) {
	s.renderEdit(w, http.StatusOK, r.URL.Query(), nil)
}

func (s *Server) renderEdit(w http.ResponseWriter, code int, qv url.Values, ov *editOverride) {
	q := model.ParseQuery(qv)
	all := s.be.AllCohorts()
	matches := q.Filter(all)
	sel := atoi(qv.Get("sel"))

	d := pageData{Tab: "edit", Base: "/edit", Q: q, Total: len(matches), Legend: s.legend(), Notice: qv.Get("notice"), EditOn: s.be.EditEnabled()}
	s.buildLists(&d, q, all)
	d.Chips = s.chips(d.Base, qv, q)

	var markers []mapsvg.Marker
	byDraw := append([]model.Cohort(nil), matches...)
	sort.SliceStable(byDraw, func(i, j int) bool { return byDraw[i].Significance > byDraw[j].Significance })
	for _, c := range byDraw {
		if c.Place != "" {
			markers = append(markers, s.marker(c, q.LinkTo("/edit", c.ID), status(c) != "", c.ID == sel))
		}
	}
	d.Map = template.HTML(mapsvg.Render(s.base, markers, fmt.Sprintf("Map with %d cohorts", len(matches))))
	for i, c := range matches {
		if i >= 200 {
			break
		}
		d.Rows = append(d.Rows, cohortRow{Cohort: c, CatName: s.catName(c.Category), Swatch: s.swatch(c.Category),
			Href: q.LinkTo("/edit", c.ID), Sel: c.ID == sel, Flag: status(c)})
	}

	back := url.Values{}
	for k, vals := range qv {
		if k != "notice" && k != "do" && k != "id" && k != "err" {
			back[k] = vals
		}
	}
	mode := qv.Get("do")
	switch mode {
	case "new", "entity", "location", "connection":
	default:
		mode = "cohort"
	}
	ev := &editView{Editor: s.editor, Mode: mode, Back: back.Encode(), Cats: s.be.Categories(),
		Kinds: model.EntityKinds, Precs: model.Precisions}
	if ov != nil {
		ev.Err = ov.Err
	}
	for k, vals := range back {
		if k != "sel" && k != "dq" {
			for _, v := range vals {
				ev.Hidden = append(ev.Hidden, pair{k, v})
			}
		}
	}
	sort.Slice(ev.Hidden, func(i, j int) bool {
		if ev.Hidden[i].K != ev.Hidden[j].K {
			return ev.Hidden[i].K < ev.Hidden[j].K
		}
		return ev.Hidden[i].V < ev.Hidden[j].V
	})
	ev.Subs = []subTab{
		{"Cohort", editHref(back, "sel", qv.Get("sel")), mode == "cohort"},
		{"New cohort", editHref(back, "do", "new", "sel", ""), mode == "new"},
		{"Entities", editHref(back, "do", "entity", "sel", ""), mode == "entity"},
		{"Locations", editHref(back, "do", "location", "sel", ""), mode == "location"},
	}
	d.Ed = ev

	switch mode {
	case "cohort", "new", "connection":
		s.cohortMode(&d, ev, back, qv, sel, ov)
	case "entity":
		s.entityMode(ev, back, qv, ov)
	case "location":
		s.locationMode(ev, back, qv, ov)
	}
	s.renderStatus(w, code, "edit", d)
}

// cohortMode fills the cohort form and, for a selected cohort, its connections.
func (s *Server) cohortMode(d *pageData, ev *editView, back, qv url.Values, sel int, ov *editOverride) {
	ev.Ents, ev.Locs = s.be.Entities(), s.be.Locations()
	if ov != nil && ov.Cohort != nil {
		ev.Form = *ov.Cohort
		if ev.Form.ID > 0 {
			sel = ev.Form.ID
		}
	} else if ev.Mode != "new" && sel > 0 {
		if c, ok := s.be.Cohort(sel); ok {
			ev.Form = newCohortForm(c)
		}
	}
	if ev.Mode == "new" && ov == nil {
		ev.Form = cohortForm{MoreEnts: map[int]bool{}, MoreLocs: map[int]bool{}}
	}
	if ev.Form.MoreEnts == nil {
		ev.Form.MoreEnts, ev.Form.MoreLocs = map[int]bool{}, map[int]bool{}
	}
	if ev.Form.ID == 0 || ev.Mode == "new" {
		return
	}
	cid := ev.Form.ID
	ev.Usage = s.be.Usage("cohort", cid)
	ev.CanDelete = true
	ev.NewConn = editHref(back, "sel", strconv.Itoa(cid), "do", "connection")
	for _, k := range s.be.Connections(cid) {
		ev.Conns = append(ev.Conns, connRow{k, editHref(back, "sel", strconv.Itoa(cid), "do", "connection", "id", strconv.Itoa(k.ID)), k.ID == atoi(qv.Get("id"))})
	}
	if ev.Mode != "connection" {
		return
	}
	ev.ConnCats = s.be.ConnCategories()
	for _, c := range s.be.AllCohorts() {
		if c.ID != cid && c.Status != "rejected" {
			ev.Others = append(ev.Others, c)
		}
	}
	sort.Slice(ev.Others, func(i, j int) bool { return model.Fold(ev.Others[i].Title) < model.Fold(ev.Others[j].Title) })
	ev.Role = "from"
	switch {
	case ov != nil && ov.Conn != nil:
		ev.Conn, ev.Role, ev.ConnEdit = *ov.Conn, ov.Role, ov.Conn.ID > 0
	case atoi(qv.Get("id")) > 0:
		for _, k := range ev.Conns {
			if k.ID == atoi(qv.Get("id")) {
				ev.Conn, ev.ConnEdit = k.Connection, true
			}
		}
	default:
		ev.Conn = model.Connection{Direction: "forward"}
	}
	if ev.ConnEdit && ev.Conn.To == cid {
		ev.Role = "to"
	}
}

func newCohortForm(c model.Cohort) cohortForm {
	f := cohortForm{Cohort: c, MoreEnts: map[int]bool{}, MoreLocs: map[int]bool{}, Exists: true}
	for i, e := range c.Entities {
		if i == 0 {
			f.MainEnt = e.ID
		} else {
			f.MoreEnts[e.ID] = true
		}
	}
	for i, l := range c.Locations {
		if i == 0 {
			f.MainLoc = l.ID
		} else {
			f.MoreLocs[l.ID] = true
		}
	}
	if f.YearTo == f.Year {
		f.YearTo = 0 // a single year: show the end year as empty
	}
	return f
}

func (s *Server) entityMode(ev *editView, back, qv url.Values, ov *editOverride) {
	ev.DQ = strings.TrimSpace(qv.Get("dq"))
	all := s.be.Entities()
	ev.Total = len(all)
	id := atoi(qv.Get("id"))
	for _, e := range all {
		if model.NameMatch(e.Name, ev.DQ) && ev.Shown < 100 {
			ev.Dict = append(ev.Dict, dictRow{e.ID, e.Name, e.Kind, e.Cohorts, e.EditedBy, e.EditedAt,
				editHref(back, "do", "entity", "id", strconv.Itoa(e.ID), "dq", ev.DQ), e.ID == id})
			ev.Shown++
		}
	}
	ev.NewHref = editHref(back, "do", "entity", "id", "", "dq", ev.DQ)
	switch {
	case ov != nil && ov.Entity != nil:
		ev.Ent, ev.Row = *ov.Entity, ov.Entity.ID > 0
	case id > 0:
		for _, e := range all {
			if e.ID == id {
				ev.Ent, ev.Row = e, true
			}
		}
	default:
		ev.Ent = model.Entity{Kind: "person"}
	}
	if ev.Row {
		ev.Usage = s.be.Usage("entity", ev.Ent.ID)
		ev.CanDelete = ev.Usage.Cohorts == 0 && ev.Usage.Children == 0
		if !ev.CanDelete {
			ev.WhyNot = fmt.Sprintf("Used by %d cohorts and %d other rows: change or delete those first.", ev.Usage.Cohorts, ev.Usage.Children)
		}
	}
}

func (s *Server) locationMode(ev *editView, back, qv url.Values, ov *editOverride) {
	ev.DQ = strings.TrimSpace(qv.Get("dq"))
	all := s.be.Locations()
	ev.Total = len(all)
	id := atoi(qv.Get("id"))
	for _, l := range all {
		if model.NameMatch(l.Name, ev.DQ) && ev.Shown < 100 {
			ev.Dict = append(ev.Dict, dictRow{l.ID, l.Name, l.Kind, l.Cohorts, l.EditedBy, l.EditedAt,
				editHref(back, "do", "location", "id", strconv.Itoa(l.ID), "dq", ev.DQ), l.ID == id})
			ev.Shown++
		}
	}
	ev.Kinds = model.LocationKinds
	ev.NewHref = editHref(back, "do", "location", "id", "", "dq", ev.DQ)
	switch {
	case ov != nil && ov.Loc != nil:
		ev.Loc, ev.Row = *ov.Loc, ov.Loc.ID > 0
	case id > 0:
		for _, l := range all {
			if l.ID == id {
				ev.Loc, ev.Row = l, true
			}
		}
	default:
		ev.Loc = model.Location{Kind: "city", Precision: "approximate"}
	}
	if ev.Row {
		ev.Usage = s.be.Usage("location", ev.Loc.ID)
		ev.CanDelete = ev.Usage.Cohorts == 0 && ev.Usage.Children == 0
		if !ev.CanDelete {
			ev.WhyNot = fmt.Sprintf("Used by %d cohorts and %d other rows: change or delete those first.", ev.Usage.Cohorts, ev.Usage.Children)
		}
	}
}

// ---------- writes ----------

// sameOrigin refuses a form posted from another site: there is no login (D11),
// so the browser's Origin header is what keeps a stranger's page from editing.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// errEditOff is what a write gets while the Command Centre has editing switched off.
const errEditOff = "editing is disabled in the Command Centre (Controls tab, Edit Enabled)"

// editForm reads a posted form and the query it came from. It refuses the write
// while editing is switched off.
func (s *Server) editForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return nil, false
	}
	if !s.be.EditEnabled() {
		http.Error(w, errEditOff, http.StatusForbidden)
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEditBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return nil, false
	}
	back, _ := url.ParseQuery(r.PostFormValue("back"))
	return back, true
}

func refs(main int, more []string, old []model.Ref) []model.Ref {
	role := map[int]string{}
	for _, o := range old {
		role[o.ID] = o.Role
	}
	var out []model.Ref
	seen := map[int]bool{}
	for _, id := range append([]int{main}, atoiAll(more)...) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, model.Ref{ID: id, Role: role[id]})
		}
	}
	return out
}

func atoiAll(ss []string) []int {
	out := make([]int, 0, len(ss))
	for _, s := range ss {
		out = append(out, atoi(s))
	}
	return out
}

// savedRow is the outcome of saving one posted row.
type savedRow struct {
	what string       // names the row in the notice
	id   int          // id of the row that was created or changed
	ov   editOverride // what the form shows again when the save is refused
	err  error
}

// saveRow reads the posted form of a cohort, connection, entity or location
// and stores it as the editor. ok is false for any other kind. The Edit tab and
// the edit window of the Map tab both save through it.
func (s *Server) saveRow(kind string, f url.Values) (r savedRow, ok bool) {
	id := atoi(f.Get("id"))
	switch kind {
	case "entity":
		e := model.Entity{ID: id, Kind: f.Get("kind"), Name: strings.TrimSpace(f.Get("name")), Description: strings.TrimSpace(f.Get("description")),
			Significance: atoi(f.Get("significance"))}
		e.StartYear, e.EndYear = optYear(f.Get("start_year")), optYear(f.Get("end_year"))
		r.ov.Entity, r.what = &e, "entity "+e.Name
		r.id, r.err = s.be.SaveEntity(s.editor, e)
	case "location":
		l := model.Location{ID: id, Kind: f.Get("kind"), Name: strings.TrimSpace(f.Get("name")), Precision: f.Get("precision"),
			Significance: atoi(f.Get("significance"))}
		lon, e1 := strconv.ParseFloat(strings.TrimSpace(f.Get("lon")), 64)
		lat, e2 := strconv.ParseFloat(strings.TrimSpace(f.Get("lat")), 64)
		switch {
		case strings.TrimSpace(f.Get("lon")) == "" && strings.TrimSpace(f.Get("lat")) == "":
		case e1 != nil || e2 != nil:
			r.err = fmt.Errorf("longitude and latitude must be numbers, or both empty")
		default:
			l.Lon, l.Lat, l.HasGeo = lon, lat, true
		}
		r.ov.Loc, r.what = &l, "location "+l.Name
		if r.err == nil {
			r.id, r.err = s.be.SaveLocation(s.editor, l)
		}
	case "cohort":
		c := model.Cohort{ID: id, Title: strings.TrimSpace(f.Get("title")), Summary: strings.TrimSpace(f.Get("summary")),
			Category: f.Get("category"), Source: strings.TrimSpace(f.Get("source")), Significance: atoi(f.Get("significance")),
			Year: atoi(f.Get("year")), YearTo: atoi(f.Get("year_to"))}
		var old model.Cohort
		if id > 0 {
			old, _ = s.be.Cohort(id)
		}
		c.Entities = refs(atoi(f.Get("ent")), f["ents"], old.Entities)
		c.Locations = refs(atoi(f.Get("loc")), f["locs"], old.Locations)
		cf := newCohortForm(c)
		cf.MainEnt, cf.MainLoc = atoi(f.Get("ent")), atoi(f.Get("loc"))
		cf.MoreEnts, cf.MoreLocs = map[int]bool{}, map[int]bool{}
		for _, v := range atoiAll(f["ents"]) {
			cf.MoreEnts[v] = true
		}
		for _, v := range atoiAll(f["locs"]) {
			cf.MoreLocs[v] = true
		}
		cf.YearTo, cf.Exists = c.YearTo, id > 0
		r.ov.Cohort, r.what = &cf, "cohort "+c.Title
		switch {
		case c.Year == 0:
			r.err = fmt.Errorf("the year must be a whole number (BCE is negative, there is no year 0)")
		case cf.MainEnt == 0 || cf.MainLoc == 0:
			r.err = fmt.Errorf("choose the main entity and the main location")
		default:
			r.id, r.err = s.be.SaveCohort(s.editor, c)
		}
	case "connection":
		sel := atoi(f.Get("sel"))
		other := atoi(f.Get("other"))
		k := model.Connection{ID: id, Direction: f.Get("direction"), Category: f.Get("category"),
			Description: strings.TrimSpace(f.Get("description")), Effect: strings.TrimSpace(f.Get("effect")),
			EffectReverse: strings.TrimSpace(f.Get("effect_reverse"))}
		role := f.Get("role")
		if role == "to" {
			k.From, k.To = other, sel
		} else {
			role, k.From, k.To = "from", sel, other
		}
		r.ov.Conn, r.ov.Role, r.what = &k, role, "connection"
		if other == 0 {
			r.err = fmt.Errorf("choose the cohort at the other end")
		} else {
			r.id, r.err = s.be.SaveConnection(s.editor, k)
		}
	default:
		return r, false
	}
	return r, true
}

func (s *Server) editSave(w http.ResponseWriter, r *http.Request) {
	back, ok := s.editForm(w, r)
	if !ok {
		return
	}
	f := r.PostForm
	kind := r.PathValue("kind")
	id := atoi(f.Get("id"))
	res, known := s.saveRow(kind, f)
	if !known {
		http.NotFound(w, r)
		return
	}
	switch kind {
	case "entity", "location":
		back.Set("do", kind)
	case "cohort":
		if id == 0 {
			back.Set("do", "new")
		}
	case "connection":
		back.Set("sel", strconv.Itoa(atoi(f.Get("sel"))))
		back.Set("do", "connection")
		if id > 0 {
			back.Set("id", strconv.Itoa(id))
		}
	}
	if res.err != nil {
		res.ov.Err = cleanErr(res.err).Error()
		s.renderEdit(w, http.StatusUnprocessableEntity, back, &res.ov)
		return
	}
	newID := res.id
	notice := fmt.Sprintf("Saved %s (by %s).", strings.TrimSpace(res.what), s.editor)
	switch kind {
	case "cohort":
		back.Set("sel", strconv.Itoa(newID))
		back.Del("do")
	case "connection":
		back.Del("do")
		back.Del("id")
	default:
		back.Set("id", strconv.Itoa(newID))
	}
	back.Set("notice", notice)
	http.Redirect(w, r, "/edit?"+back.Encode(), http.StatusSeeOther)
}

func optYear(s string) *int {
	if n := atoi(s); n != 0 {
		return &n
	}
	return nil
}

// cleanErr drops the command name the bus puts before the store's words.
func cleanErr(err error) error {
	m := err.Error()
	if i := strings.Index(m, ": "); i > 0 && strings.Contains(m[:i], ".v1") {
		m = m[i+2:]
	}
	return fmt.Errorf("%s", m)
}

func (s *Server) editDelete(w http.ResponseWriter, r *http.Request) {
	back, ok := s.editForm(w, r)
	if !ok {
		return
	}
	f := r.PostForm
	kind := r.PathValue("kind")
	id := atoi(f.Get("id"))
	if id == 0 || (kind != "entity" && kind != "location" && kind != "cohort" && kind != "connection") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var err error
	if f.Get("confirm") != "yes" {
		err = fmt.Errorf("tick the confirmation box to delete")
	} else {
		err = s.be.Delete(s.editor, kind, id, kind == "cohort" && f.Get("with_connections") == "yes")
	}
	switch kind {
	case "entity", "location":
		back.Set("do", kind)
		back.Set("id", strconv.Itoa(id))
	case "cohort":
		back.Set("sel", strconv.Itoa(id))
	case "connection":
		back.Set("do", "connection")
		back.Set("id", strconv.Itoa(id))
	}
	if err != nil {
		back.Set("err", cleanErr(err).Error())
		// show the refusal on the form of the row that was to be deleted
		s.renderEdit(w, http.StatusConflict, back, &editOverride{Err: cleanErr(err).Error()})
		return
	}
	back.Del("err")
	back.Del("id")
	switch kind {
	case "cohort":
		back.Del("sel")
	case "connection":
		back.Del("do")
	}
	back.Set("notice", fmt.Sprintf("Deleted %s %d (by %s).", kind, id, s.editor))
	http.Redirect(w, r, "/edit?"+back.Encode(), http.StatusSeeOther)
}
