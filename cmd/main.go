package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Envek/godotenv"
	"github.com/Oussamabh242/vision/internal"
	"github.com/Oussamabh242/vision/internal/env"
	"github.com/Oussamabh242/vision/internal/server"
)

func main() {

	godotenv.Load()

	env := env.NewEnv()
	cfg := internal.NewConfig(env)

	server := server.NewServer(cfg.Logger, cfg.DB, env)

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
