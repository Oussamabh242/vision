package server

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/Oussamabh242/vision/handlers"
	"github.com/Oussamabh242/vision/internal"
	"github.com/Oussamabh242/vision/internal/ai"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/internal/env"
	"github.com/Oussamabh242/vision/internal/middlewares"
	"github.com/Oussamabh242/vision/internal/store"
	"github.com/jmoiron/sqlx"
)

type Server struct {
	Logger  *slog.Logger
	Server  *http.Server
	Mux     *http.ServeMux
	DB      *sqlx.DB
	Manager *manager.Manager
	Env     *env.Env
}

func NewServer(logger *slog.Logger, db *sqlx.DB, e *env.Env) *Server {
	mux := http.NewServeMux()

	mux.Handle(
		"GET /assets/",
		http.StripPrefix(
			"/assets/",
			http.FileServer(http.Dir("./assets")),
		),
	)

	st := store.New(db)
	mgr := manager.NewManager(logger, st)

	assistant, err := ai.New(e)
	if err != nil {
		logger.Error("AI assistant disabled", "err", err)
	} else if assistant.Enabled() {
		logger.Info("AI assistant enabled", "provider", assistant.Provider, "model", assistant.Model)
	} else {
		logger.Info("AI assistant disabled: no provider configured")
	}

	handlers.NewHandlerEntryPoint(handlers.Deps{
		Logger:       logger,
		Mux:          mux,
		Store:        st,
		Manager:      mgr,
		AI:           assistant,
		QueryTimeout: e.QueryTimeout,
	}).Init()

	var handler http.Handler = mux
	handler = middlewares.CrossOrigin(logger)(handler)
	handler = middlewares.SecurityHeaders(handler)
	handler = middlewares.LoggingMiddleware(logger)(handler)

	return &Server{
		Logger:  logger,
		Server:  internal.NewServer(e.Addr, handler),
		Mux:     mux,
		DB:      db,
		Manager: mgr,
		Env:     e,
	}
}

func (s *Server) Run() {

	s.Logger.Info("server starting", "addr", "http://"+s.Server.Addr)

	if err := s.Server.ListenAndServe(); err != nil &&
		err != http.ErrServerClosed {

		s.Logger.Error("server error", "err", err)
		os.Exit(1)
	}
}

func (s *Server) Shutdown(ctx context.Context) {

	if err := s.Server.Shutdown(ctx); err != nil {
		s.Logger.Error("shutdown error", "err", err)
	}
	s.Manager.CloseAll()
	if err := s.DB.Close(); err != nil {
		s.Logger.Error("close app database", "err", err)
	}

	s.Logger.Info("server stopped")
}
