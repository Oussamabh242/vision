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
	"github.com/jmoiron/sqlx"
	"github.com/tmc/langchaingo/agents"
)

type Server struct {
	Logger *slog.Logger
	Server *http.Server
	Mux    *http.ServeMux
	DB     *sqlx.DB
	Agent  *agents.Executor
	Env    *env.Env
}

func NewServer(logger *slog.Logger, db *sqlx.DB, env *env.Env) *Server {
	srv := Server{}

	mux := http.NewServeMux()

	mux.Handle(
		"GET /assets/",
		http.StripPrefix(
			"/assets/",
			http.FileServer(http.Dir("./assets")),
		),
	)

	handler := middlewares.LoggingMiddleware(logger)(mux)
	internal.NewServer(":3000", handler)

	srv.Logger = logger
	srv.Server = internal.NewServer(":3000", handler)
	srv.Mux = mux
	srv.DB = db

	mgr := manager.NewManager(logger, db)

	llm, _ := ai.ConnectToLLM(
		env.BaseURL,
		env.ApiKey,
		env.Version,
		env.Model,
	)

	// if err != nil {
	// 	logger.Error("failed to connect to LLM", "err", err)
	// 	os.Exit(1)
	// }

	srv.Agent = ai.NewAgent(llm, mgr)

	handlers.NewHandlerEntryPoint(srv.Logger, srv.DB, srv.Mux, mgr, srv.Agent).Init()

	return &srv
}

func (s *Server) Run() {

	s.Logger.Info("server starting", "addr", s.Server.Addr)

	if err := s.Server.ListenAndServe(); err != nil &&
		err != http.ErrServerClosed {

		s.Logger.Error("server error", "err", err)
		os.Exit(1)
	}
}

func (s *Server) Shutdown(ctx context.Context) {

	if err := s.Server.Shutdown(ctx); err != nil {
		s.Logger.Error("shutdown error", "err", err)
		os.Exit(1)
	}

	s.Logger.Info("server stopped")
}
