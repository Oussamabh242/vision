package web

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/Oussamabh242/vision/internal/ai"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/internal/store"
)

// Deps is what every handler group needs.
type Deps struct {
	Logger       *slog.Logger
	Mux          *http.ServeMux
	Store        *store.Store
	Manager      *manager.Manager
	AI           *ai.Assistant
	QueryTimeout time.Duration
}

// QueryContext bounds a request's database work by the configured timeout.
func (d Deps) QueryContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d.QueryTimeout)
}

func (d Deps) Render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	if err := c.Render(r.Context(), w); err != nil {
		d.Logger.Error("render error", "path", r.URL.Path, "err", err)
	}
}

func IsHTMX(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("HX-Request"), "true")
}

// Trigger adds an HTMX client event, merging with any already set.
func Trigger(w http.ResponseWriter, event string, detail any) {
	events := map[string]any{}
	if cur := w.Header().Get("HX-Trigger"); cur != "" {
		_ = json.Unmarshal([]byte(cur), &events)
	}
	events[event] = detail
	b, _ := json.Marshal(events)
	w.Header().Set("HX-Trigger", string(b))
}

// Toast shows a notification in the browser. kind is success, error or info.
func Toast(w http.ResponseWriter, kind, message string) {
	Trigger(w, "toast", map[string]string{"kind": kind, "message": message})
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// FailText answers an HTMX request with a plain error and a toast.
func FailText(w http.ResponseWriter, status int, msg string) {
	Toast(w, "error", msg)
	http.Error(w, msg, status)
}
