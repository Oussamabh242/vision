package home

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/Oussamabh242/vision/handlers/web"
	"github.com/Oussamabh242/vision/internal/store"
	"github.com/Oussamabh242/vision/views/home"
)

type HomeHandler struct {
	web.Deps
}

func NewHomeHandler(deps web.Deps) *HomeHandler {
	return &HomeHandler{Deps: deps}
}

func (hh *HomeHandler) Register() {
	hh.Mux.Handle("GET /{$}", hh.HandleHome())
	hh.Mux.Handle("POST /connections/test", hh.HandleTest())
	hh.Mux.Handle("POST /connections", hh.HandleCreate())
	hh.Mux.Handle("POST /connections/{slug}/edit", hh.HandleUpdate())
	hh.Mux.Handle("POST /connections/{slug}/delete", hh.HandleDelete())
	hh.Mux.Handle("GET /connections/{slug}/status", hh.HandleStatus())
}

func (hh *HomeHandler) HandleHome() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		connections, err := hh.Store.ListConnections(r.Context())
		if err != nil {
			hh.Logger.Error("Error Fetching Connections", "error", err)
			http.Error(w, "failed to load saved connections", http.StatusInternalServerError)
			return
		}

		m := home.HomeModel{Conns: connections, OpenForm: r.URL.Query().Get("new") != "" || len(connections) == 0, AIEnabled: hh.AI.Enabled()}
		if hh.AI.Enabled() {
			m.AIInfo = hh.AI.Provider + " · " + hh.AI.Model
		}
		if slug := r.URL.Query().Get("edit"); slug != "" {
			c, err := hh.Store.GetConnection(r.Context(), slug)
			if err == nil {
				m.Editing = c
				m.OpenForm = true
			}
		}
		hh.Render(w, r, home.Home(m))
	}
}

func (hh *HomeHandler) feedback(w http.ResponseWriter, r *http.Request, ok bool, msg string) {
	hh.Render(w, r, home.Feedback(ok, msg))
}

func (hh *HomeHandler) HandleTest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			hh.feedback(w, r, false, "Failed to parse form")
			return
		}

		db, err := shared.FromFormData(r.Form)
		if err != nil {
			hh.feedback(w, r, false, err.Error())
			return
		}
		// When editing, an empty password means "use the saved one".
		if db.Password == "" {
			if slug := r.Form.Get("slug"); slug != "" {
				if old, err := hh.Store.GetConnection(r.Context(), slug); err == nil {
					db.Password = old.Password
				}
			}
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		start := time.Now()
		if err := hh.Manager.TestConn(ctx, db); err != nil {
			hh.Logger.Warn("connection test failed", "name", db.ConnectionName, "error", err)
			hh.feedback(w, r, false, err.Error())
			return
		}
		hh.feedback(w, r, true, fmt.Sprintf("Connection works (%d ms).", time.Since(start).Milliseconds()))
	}
}

func (hh *HomeHandler) HandleCreate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			hh.feedback(w, r, false, "Failed to parse form")
			return
		}
		conn, err := shared.FromFormData(r.Form)
		if err != nil {
			hh.feedback(w, r, false, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := hh.Manager.TestConn(ctx, conn); err != nil {
			hh.feedback(w, r, false, "Could not connect: "+err.Error())
			return
		}

		saved, err := hh.Store.CreateConnection(r.Context(), conn)
		if err != nil {
			hh.Logger.Error("Error Inserting DB Connection", "error", err)
			hh.feedback(w, r, false, err.Error())
			return
		}
		w.Header().Set("HX-Redirect", "/connections/"+saved.Slug)
		hh.feedback(w, r, true, "Saved. Opening…")
	}
}

func (hh *HomeHandler) HandleUpdate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if err := r.ParseForm(); err != nil {
			hh.feedback(w, r, false, "Failed to parse form")
			return
		}
		conn, err := shared.FromFormData(r.Form)
		if err != nil {
			hh.feedback(w, r, false, err.Error())
			return
		}
		saved, err := hh.Store.UpdateConnection(r.Context(), slug, conn)
		if errors.Is(err, store.ErrNotFound) {
			hh.feedback(w, r, false, "This connection no longer exists.")
			return
		}
		if err != nil {
			hh.feedback(w, r, false, err.Error())
			return
		}
		hh.Manager.Drop(slug)
		w.Header().Set("HX-Redirect", "/connections/"+saved.Slug)
		hh.feedback(w, r, true, "Saved.")
	}
}

func (hh *HomeHandler) HandleDelete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if err := hh.Store.DeleteConnection(r.Context(), slug); err != nil {
			web.FailText(w, http.StatusInternalServerError, err.Error())
			return
		}
		hh.Manager.Drop(slug)
		w.Header().Set("HX-Redirect", "/")
	}
}

// HandleStatus pings the connection for the status dot on the home cards.
func (hh *HomeHandler) HandleStatus() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		start := time.Now()
		port, _, err := hh.Manager.Get(ctx, r.PathValue("slug"))
		if err == nil {
			err = port.Ping(ctx)
		}
		if err != nil {
			hh.Render(w, r, home.Status(false, err.Error()))
			return
		}
		hh.Render(w, r, home.Status(true, fmt.Sprintf("%d ms", time.Since(start).Milliseconds())))
	}
}
