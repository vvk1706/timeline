package web

import (
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"chronomap/internal/model"
)

// Snapshots (v0.7). A snapshot is the set of filters applied on the Map tab at one moment.
// The Snapshot button opens a save window (name, optional description; the default name is
// the timestamp), the Load Snapshot button a window that lists the saved snapshots, each
// with a link that restores its filters. Both windows are server-rendered; map.js fetches
// them into a dialog. Without JavaScript the same forms are pages of their own.

// snapTimeFormat is the default name of a snapshot: the time of the save (UTC).
const snapTimeFormat = "2006-01-02 15:04:05"

type kv struct{ Key, Val string }

type snapItem struct {
	ID          int
	Name        string
	Description string
	By          string
	At          time.Time
	Summary     string
	Href        string // the Map tab with the filters of the snapshot
}

type snapView struct {
	Kind        string // save | load
	Name        string
	Description string
	Err         string
	Editor      string
	Summary     string // the filters to be saved, in words
	Hidden      []kv   // the filters to be saved, carried by the form
	Back        string // the Map tab as it was
	Items       []snapItem
}

// fetched reports whether map.js asked: it wants a fragment, not a page.
func fetched(r *http.Request) bool { return r.Header.Get("X-Requested-With") == "fetch" }

func (s *Server) renderSnap(w http.ResponseWriter, r *http.Request, status int, v snapView) {
	if fetched(r) {
		name := "snapsave"
		if v.Kind == "load" {
			name = "snapload"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if err := s.tpl.ExecuteTemplate(w, name, v); err != nil {
			slog.Error("render", "template", name, "err", err)
		}
		return
	}
	s.renderStatus(w, status, "snapshot_page", pageData{Tab: "map", Snap: &v})
}

// snapHidden lists the filters of a snapshot as form fields.
func snapHidden(f url.Values) []kv {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []kv
	for _, k := range keys {
		for _, v := range f[k] {
			out = append(out, kv{k, v})
		}
	}
	return out
}

// snapshotForm renders the save window for the filters in the query string.
func (s *Server) snapshotForm(w http.ResponseWriter, r *http.Request) {
	q := model.ParseQuery(r.URL.Query())
	snap := model.SnapshotOf(q, "", "", "")
	s.renderSnap(w, r, http.StatusOK, snapView{Kind: "save", Name: time.Now().UTC().Format(snapTimeFormat), Editor: s.editor,
		Summary: snap.Summary(), Hidden: snapHidden(snap.Filters), Back: q.Link(0)})
}

// snapshotSave stores the posted window. Success is 204 for map.js and a redirect to the
// Map tab otherwise; a refusal shows the window again with the reason (422).
func (s *Server) snapshotSave(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEditBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f := r.PostForm
	q := model.ParseQuery(f)
	name, desc := strings.TrimSpace(f.Get("name")), strings.TrimSpace(f.Get("description"))
	if _, err := s.be.SaveSnapshot(s.editor, name, desc, q); err != nil {
		snap := model.SnapshotOf(q, "", "", "")
		s.renderSnap(w, r, http.StatusUnprocessableEntity, snapView{Kind: "save", Name: name, Description: desc, Editor: s.editor,
			Err: cleanErr(err).Error(), Summary: snap.Summary(), Hidden: snapHidden(snap.Filters), Back: q.Link(0)})
		return
	}
	if fetched(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	v := model.SnapshotOf(q, "", "", "").Filters
	v.Set("snote", "Snapshot saved.")
	http.Redirect(w, r, "/map?"+v.Encode(), http.StatusSeeOther)
}

// snapshotLoad renders the window that lists the snapshots.
func (s *Server) snapshotLoad(w http.ResponseWriter, r *http.Request) {
	q := model.ParseQuery(r.URL.Query())
	v := snapView{Kind: "load", Back: q.Link(0)}
	for _, sn := range s.be.Snapshots() {
		v.Items = append(v.Items, snapItem{ID: sn.ID, Name: sn.Name, Description: sn.Description, By: sn.CreatedBy,
			At: sn.CreatedAt, Summary: sn.Summary(), Href: sn.Href()})
	}
	s.renderSnap(w, r, http.StatusOK, v)
}
