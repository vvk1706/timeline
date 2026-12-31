package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"chronomap/internal/model"
)

// The edit window of the Map tab (v0.7). Double-clicking a line of the
// Categories, Entities, Locations, Cohorts or Connections list opens a window
// with every data component of that row and three options: Save, Cancel and
// Delete. The window is a server-rendered form that map.js fetches and posts;
// saving and deleting go through the same code as the Edit tab. While the
// Command Centre has editing switched off, every route here answers 403.

// glyphs is the glyph library the store accepts for a category.
var glyphs = []string{"circle", "square", "diamond", "triangle", "cross", "star", "swords", "arrow", "book"}

type popupView struct {
	Kind    string // category | entity | location | cohort | connection
	Title   string
	Err     string
	Editor  string
	Confirm string // the question Delete asks

	// the row
	Slug    string
	ID      int
	EditBy  string
	EditAt  time.Time
	Cat     model.Category
	Ent     model.Entity
	Loc     model.Location
	Form    cohortForm
	Conn    model.Connection
	Role    string // from | to: which end the selected cohort is
	Sel     int    // the cohort whose connection it is
	SelName string

	// pickers
	Cats     []model.Category
	Ents     []model.Entity
	Locs     []model.Location
	Others   []model.Cohort
	ConnCats []model.ConnCategory
	Kinds    []string
	Precs    []string
	Glyphs   []string
	WithConn bool // deleting a cohort also deletes its connections
}

// refuseIfOff answers 403 and reports true while editing is switched off.
func (s *Server) refuseIfOff(w http.ResponseWriter) bool {
	if s.be.EditEnabled() {
		return false
	}
	http.Error(w, errEditOff, http.StatusForbidden)
	return true
}

// mapEditForm renders the window of one row.
func (s *Server) mapEditForm(w http.ResponseWriter, r *http.Request) {
	if s.refuseIfOff(w) {
		return
	}
	q := r.URL.Query()
	v, ok := s.popupFor(q.Get("kind"), q.Get("id"), atoi(q.Get("sel")))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.renderPopup(w, http.StatusOK, v)
}

func (s *Server) renderPopup(w http.ResponseWriter, code int, v popupView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := s.tpl.ExecuteTemplate(w, "popup", v); err != nil {
		slog.Error("render", "template", "popup", "err", err)
	}
}

// popupFor loads the row and the pickers its form needs. key is the slug of a
// category, the id of anything else. sel is the cohort a connection belongs to.
func (s *Server) popupFor(kind, key string, sel int) (popupView, bool) {
	v := popupView{Kind: kind, Editor: s.editor, Kinds: model.EntityKinds, Precs: model.Precisions}
	id := atoi(key)
	switch kind {
	case "category":
		for _, c := range s.be.Categories() {
			if c.Slug == key {
				v.setCategory(c)
				return v, true
			}
		}
	case "entity":
		for _, e := range s.be.Entities() {
			if e.ID == id {
				v.setEntity(e)
				u := s.be.Usage("entity", id)
				v.Confirm = fmt.Sprintf(`Delete entity "%s"? It is used by %d cohorts.`, e.Name, u.Cohorts)
				return v, true
			}
		}
	case "location":
		for _, l := range s.be.Locations() {
			if l.ID == id {
				v.setLocation(l)
				u := s.be.Usage("location", id)
				v.Confirm = fmt.Sprintf(`Delete location "%s"? It is used by %d cohorts.`, l.Name, u.Cohorts)
				return v, true
			}
		}
	case "cohort":
		if c, ok := s.be.Cohort(id); ok {
			v.setCohort(s, newCohortForm(c))
			u := s.be.Usage("cohort", id)
			v.WithConn = u.Connections > 0
			v.Confirm = fmt.Sprintf(`Delete cohort "%s"?`, c.Title)
			if v.WithConn {
				v.Confirm = fmt.Sprintf(`Delete cohort "%s" and its %d connections?`, c.Title, u.Connections)
			}
			return v, true
		}
	case "connection":
		for _, k := range s.be.Connections(sel) {
			if k.ID == id {
				v.setConnection(s, sel, k, "")
				return v, true
			}
		}
	}
	return v, false
}

func (v *popupView) setCategory(c model.Category) {
	v.Title = "Edit category " + c.Name
	v.Slug, v.Cat = c.Slug, c
	v.Glyphs = glyphs
	if c.Glyph != "" && !contains(glyphs, c.Glyph) {
		v.Glyphs = append(append([]string(nil), glyphs...), c.Glyph)
	}
	v.Confirm = fmt.Sprintf(`Delete category "%s"?`, c.Name)
}

func (v *popupView) setEntity(e model.Entity) {
	v.Title = fmt.Sprintf("Edit entity #%d", e.ID)
	v.ID, v.Ent, v.EditBy, v.EditAt = e.ID, e, e.EditedBy, e.EditedAt
}

func (v *popupView) setLocation(l model.Location) {
	v.Title = fmt.Sprintf("Edit location #%d", l.ID)
	v.ID, v.Loc, v.EditBy, v.EditAt = l.ID, l, l.EditedBy, l.EditedAt
	v.Kinds = model.LocationKinds
}

func (v *popupView) setCohort(s *Server, f cohortForm) {
	v.Title = fmt.Sprintf("Edit cohort #%d", f.ID)
	v.ID, v.Form, v.EditBy, v.EditAt = f.ID, f, f.EditedBy, f.EditedAt
	v.Cats, v.Ents, v.Locs = s.be.Categories(), s.be.Entities(), s.be.Locations()
}

// setConnection fills the window of connection k of cohort sel. role is "from"
// or "to"; empty works it out from k.
func (v *popupView) setConnection(s *Server, sel int, k model.Connection, role string) {
	v.Title = fmt.Sprintf("Edit connection #%d", k.ID)
	v.ID, v.Conn, v.Sel, v.EditBy, v.EditAt = k.ID, k, sel, k.EditedBy, k.EditedAt
	if role == "" {
		role = "from"
		if k.To == sel {
			role = "to"
		}
	}
	v.Role = role
	v.ConnCats = s.be.ConnCategories()
	for _, c := range s.be.AllCohorts() {
		if c.ID == sel {
			v.SelName = c.Title
		} else if c.Status != "rejected" {
			v.Others = append(v.Others, c)
		}
	}
	sort.Slice(v.Others, func(i, j int) bool { return model.Fold(v.Others[i].Title) < model.Fold(v.Others[j].Title) })
	v.Confirm = "Delete this connection?"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// mapEditSave stores the posted window. Success is 204; a refusal is 422 with
// the window again, holding what was typed and the reason.
func (s *Server) mapEditSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.editForm(w, r); !ok {
		return
	}
	f := r.PostForm
	kind := r.PathValue("kind")
	if kind == "category" {
		s.saveCategory(w, r)
		return
	}
	res, known := s.saveRow(kind, f)
	if !known {
		http.NotFound(w, r)
		return
	}
	if res.err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	v := popupView{Kind: kind, Editor: s.editor, Err: cleanErr(res.err).Error(), Kinds: model.EntityKinds, Precs: model.Precisions}
	switch {
	case res.ov.Entity != nil:
		v.setEntity(*res.ov.Entity)
		v.Confirm = fmt.Sprintf(`Delete entity "%s"?`, v.Ent.Name)
	case res.ov.Loc != nil:
		v.setLocation(*res.ov.Loc)
		v.Confirm = fmt.Sprintf(`Delete location "%s"?`, v.Loc.Name)
	case res.ov.Cohort != nil:
		v.setCohort(s, *res.ov.Cohort)
		v.Confirm = fmt.Sprintf(`Delete cohort "%s"?`, v.Form.Title)
		v.WithConn = s.be.Usage("cohort", v.ID).Connections > 0
	case res.ov.Conn != nil:
		sel := atoi(f.Get("sel"))
		v.setConnection(s, sel, *res.ov.Conn, res.ov.Role)
	}
	s.renderPopup(w, http.StatusUnprocessableEntity, v)
}

func (s *Server) saveCategory(w http.ResponseWriter, r *http.Request) {
	f := r.PostForm
	c := model.Category{Slug: f.Get("slug"), Name: strings.TrimSpace(f.Get("name")), Description: strings.TrimSpace(f.Get("description")),
		Colour: strings.TrimSpace(f.Get("colour")), Glyph: f.Get("glyph"), SortOrder: atoi(f.Get("sort_order"))}
	err := s.be.SaveCategory(s.editor, c)
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	v := popupView{Kind: "category", Editor: s.editor, Err: cleanErr(err).Error()}
	v.setCategory(c)
	s.renderPopup(w, http.StatusUnprocessableEntity, v)
}

// mapEditDelete deletes the row of the window. Success is 204; a refusal is 409
// with the reason as plain text.
func (s *Server) mapEditDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.editForm(w, r); !ok {
		return
	}
	f := r.PostForm
	kind := r.PathValue("kind")
	var err error
	switch kind {
	case "category":
		err = s.be.DeleteCategory(s.editor, f.Get("slug"))
	case "entity", "location", "cohort", "connection":
		id := atoi(f.Get("id"))
		if id == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		err = s.be.Delete(s.editor, kind, id, kind == "cohort" && f.Get("with_connections") == "yes")
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Not deleted: "+cleanErr(err).Error(), http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
