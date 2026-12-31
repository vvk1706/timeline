package web

// Shared helpers for the edit window on the Map tab (v0.7).

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"chronomap/internal/model"
)

const maxEditBody = 64 << 10

// cohortForm is the cohort form: the cohort and the picked links. Main is the
// first entity or place, which the map and the lists show.
type cohortForm struct {
	model.Cohort
	MainEnt, MainLoc int
	MoreEnts         map[int]bool
	MoreLocs         map[int]bool
	Exists           bool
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

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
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
// and stores it as the editor. ok is false for any other kind.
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

