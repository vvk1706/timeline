package cc

import (
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/model"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Server is the HTTP server for the Command Centre.
type Server struct {
	be  Backend
	tpl *template.Template
	mux *http.ServeMux
}

// NewServer builds the Command Centre HTTP server.
func NewServer(be Backend) (*Server, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		"year":  model.FormatYear,
		"stamp": func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05 UTC") },
	}).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("templates: %w", err)
	}

	s := &Server{
		be:  be,
		tpl: tpl,
		mux: http.NewServeMux(),
	}

	s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/data", http.StatusSeeOther)
	})
	s.mux.HandleFunc("GET /data", s.dataPage)
	s.mux.HandleFunc("GET /events", s.eventsPage)
	s.mux.HandleFunc("GET /agents", s.agentsPage)
	s.mux.HandleFunc("GET /controls", s.controlsPage)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "ok")
	})
	s.mux.Handle("GET /static/", http.FileServerFS(assets))

	return s, nil
}

// Handler returns the HTTP handler with standard security headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		s.mux.ServeHTTP(w, r)
	})
}

type dataPageData struct {
	Tab                string
	Entities           []model.Entity
	Locations          []model.Location
	Cohorts            []model.Cohort
	Connections        []model.Connection
	SelType            string
	SelID              int
	SelectedEntity     *model.Entity
	SelectedLocation   *model.Location
	SelectedCohort     *model.Cohort
	SelectedConnection *model.Connection
}

func (s *Server) dataPage(w http.ResponseWriter, r *http.Request) {
	selType := r.URL.Query().Get("sel_type")
	selID, _ := strconv.Atoi(r.URL.Query().Get("sel_id"))

	entities := s.be.Entities()
	locations := s.be.Locations()
	cohorts := s.be.Cohorts()
	connections := s.be.Connections()

	d := dataPageData{
		Tab:         "data",
		Entities:    entities,
		Locations:   locations,
		Cohorts:     cohorts,
		Connections: connections,
		SelType:     selType,
		SelID:       selID,
	}

	if selID > 0 {
		switch selType {
		case "entity":
			for i := range entities {
				if entities[i].ID == selID {
					d.SelectedEntity = &entities[i]
					break
				}
			}
		case "location":
			for i := range locations {
				if locations[i].ID == selID {
					d.SelectedLocation = &locations[i]
					break
				}
			}
		case "cohort":
			for i := range cohorts {
				if cohorts[i].ID == selID {
					d.SelectedCohort = &cohorts[i]
					break
				}
			}
		case "connection":
			for i := range connections {
				if connections[i].ID == selID {
					d.SelectedConnection = &connections[i]
					break
				}
			}
		}
	}

	s.render(w, "layout.html", d)
}

type eventsPageData struct {
	Tab           string
	Events        []EventRecord
	SelEventID    string
	SelectedEvent *EventRecord
}

func (s *Server) eventsPage(w http.ResponseWriter, r *http.Request) {
	selEventID := r.URL.Query().Get("sel")
	events := s.be.Events()

	d := eventsPageData{
		Tab:        "events",
		Events:     events,
		SelEventID: selEventID,
	}

	if selEventID != "" {
		for i := range events {
			if events[i].ID == selEventID {
				d.SelectedEvent = &events[i]
				break
			}
		}
	}

	s.render(w, "layout.html", d)
}

type agentsPageData struct {
	Tab           string
	Agents        []AgentStatus
	Dialogs       []DialogRecord
	SelDialogID   string
	SelDialog     *DialogRecord
	Messages      []DialogMessage
	Conversations []bus.ConversationRow
	ChatMessages  []bus.MessageRow
	AgentLogs     []bus.AgentLogRow
}

func (s *Server) agentsPage(w http.ResponseWriter, r *http.Request) {
	d := agentsPageData{Tab: "agents", Agents: s.be.Agents(), Dialogs: s.be.Dialogs(), SelDialogID: r.URL.Query().Get("sel"),
		Conversations: s.be.Conversations(), ChatMessages: s.be.Messages(), AgentLogs: s.be.AgentLogs()}
	for i := range d.Dialogs {
		if d.Dialogs[i].ID == d.SelDialogID {
			d.SelDialog = &d.Dialogs[i]
			d.Messages = s.be.Dialog(d.SelDialogID)
			break
		}
	}
	s.render(w, "layout.html", d)
}

func (s *Server) controlsPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "layout.html", map[string]any{"Tab": "controls"})
}

func (s *Server) render(w http.ResponseWriter, name string, d any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := s.tpl.ExecuteTemplate(w, name, d); err != nil {
		slog.Error("render template", "name", name, "err", err)
	}
}
