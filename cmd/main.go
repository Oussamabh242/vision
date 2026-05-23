package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Oussamabh242/vision/internal"
	"github.com/Oussamabh242/vision/internal/server"
	"github.com/Oussamabh242/vision/views"
)

func main() {

	cfg := internal.NewConfig()

	server := server.NewServer(cfg.Logger)

	server.Mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		component := views.Hello("templ + stdlib + slog")

		if err := component.Render(r.Context(), w); err != nil {
			cfg.Logger.Error("render error", "err", err)

			http.Error(
				w,
				"internal server error",
				http.StatusInternalServerError,
			)

			return
		}
	})

	go func() {
		server.Run()
	}()

	// graceful shutdown
	stop := make(chan os.Signal, 1)

	signal.Notify(
		stop,
		syscall.SIGINT,
		syscall.SIGTERM,
	)

	<-stop

	cfg.Logger.Info("shutting down")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)

	defer cancel()

	server.Shutdown(ctx)

	cfg.Logger.Info("server stopped")
}
