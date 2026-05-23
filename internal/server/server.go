package server

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/Oussamabh242/vision/internal"
	"github.com/Oussamabh242/vision/internal/middlewares"
)

type Server struct {
	Logger *slog.Logger
	Server *http.Server
	Mux    *http.ServeMux
}

func NewServer(logger *slog.Logger) *Server {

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
