package home

import (
	"log/slog"
	"net/http"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/views/home"
	"github.com/jmoiron/sqlx"
)

type HomeHandler struct {
	Logger  *slog.Logger
	DB      *sqlx.DB
	Mux     *http.ServeMux
	Manager *manager.Manager
}

func NewHomeHandler(
	logger *slog.Logger,
	db *sqlx.DB,
	mux *http.ServeMux,
	mgr *manager.Manager,
) *HomeHandler {
	return &HomeHandler{
		Logger:  logger,
		DB:      db,
		Mux:     mux,
		Manager: mgr,
	}

}

func (hh *HomeHandler) HandleHome() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		connections, err := getAllConnections(hh.DB)
		if err != nil {
			connections = []shared.DatabaseConn{}
			// hh.Logger.Error("Error Fetching Connections", "error", err)
			// http.Error(w, "Failed to fetch connections", http.StatusInternalServerError)
			// return
		}

		component := home.Home(connections)
		if err := component.Render(r.Context(), w); err != nil {
			hh.Logger.Error("render error", "err", err)

			http.Error(
				w,
				"internal server error",
				http.StatusInternalServerError,
			)

			return
		}
	}
}

func (hh *HomeHandler) HandleTest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}

		db, err := shared.FromFormData(r.Form)
		if err != nil {
			hh.Logger.Error("Error Parsing DB", "error", err)
			w.Write([]byte("bad"))
		}

		err = hh.Manager.TestConn(db)
		err_str := "Helathy Connection"
		isgood := true
		if err != nil {
			hh.Logger.Error("Something Went Wrong Connecting to DB", "error", err)

			isgood = false
			err_str = err.Error()
		}

		component := home.Feedback(isgood, err_str)
		if err := component.Render(r.Context(), w); err != nil {
			hh.Logger.Error("render error", "err", err)
			http.Error(
				w,
				"internal server error",
				http.StatusInternalServerError,
			)
			return
		}
	}
}

func (hh *HomeHandler) HandleConnect() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}

		conn, err := shared.FromFormData(r.Form)
		if err != nil {
			hh.Logger.Error("Error Parsing DB", "error", err)
			w.Write([]byte("bad"))
		}
		conn.Slug = shared.GenerateSlug(conn.ConnectionName)

		err = hh.Manager.Connect(conn)
		if err != nil {
			hh.Logger.Error("Error Parsing DB", "error", err)
			w.Write([]byte("bad"))
			return
		}

		err = insertConnection(conn, hh.DB)
		if err != nil {
			hh.Logger.Error("Error Inserting DB Connection", "error", err)
			w.Write([]byte("bad"))
			return
		}

		w.Write([]byte("good"))

	}
}

func (hh *HomeHandler) Register() {
	hh.Mux.Handle("GET /", hh.HandleHome())
	hh.Mux.Handle("POST /connections/test", hh.HandleTest())
	hh.Mux.Handle("POST /connections/connect", hh.HandleConnect())
}
