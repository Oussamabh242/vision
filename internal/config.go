package internal

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Oussamabh242/vision/internal/datasource"
	"github.com/jmoiron/sqlx"
)

type Config struct {
	Logger *slog.Logger
	DB     *sqlx.DB
}

func NewConfig() Config {
	return Config{
		Logger: NewLogger(),
		DB:     datasource.NewSQLiteDB("internal/datasource/data.db", NewLogger()),
	}
}

func NewLogger() *slog.Logger {
	return slog.New(
		slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		}),
	)
}

func NewServer(port string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":3000",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
