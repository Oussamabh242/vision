package handlers

import (
	"log/slog"
	"net/http"

	"github.com/Oussamabh242/vision/handlers/home"
	"github.com/Oussamabh242/vision/handlers/tables"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/jmoiron/sqlx"
)

type HandlersEntryPoint struct {
	Logger  *slog.Logger
	DB      *sqlx.DB
	Mux     *http.ServeMux
	Manager *manager.Manager
}

func NewHandlerEntryPoint(
	logger *slog.Logger,
	db *sqlx.DB,
	mux *http.ServeMux,
	mgr *manager.Manager,
) *HandlersEntryPoint {
	return &HandlersEntryPoint{
		Logger:  logger,
		DB:      db,
		Mux:     mux,
		Manager: mgr,
	}

}

func (hep *HandlersEntryPoint) Init() {
	homeHandler := home.NewHomeHandler(hep.Logger, hep.DB, hep.Mux, hep.Manager)
	homeHandler.Register()

	tablesHandler := tables.NewTablesHandler(hep.Logger, hep.DB, hep.Mux, hep.Manager)
	tablesHandler.Register()
}

