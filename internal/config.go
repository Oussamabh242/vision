package internal

import (
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Oussamabh242/vision/internal/datasource"
	"github.com/Oussamabh242/vision/internal/env"
	"github.com/jmoiron/sqlx"
)

type Config struct {
	Logger *slog.Logger
	DB     *sqlx.DB
}

// legacyDBPath is where the app database lived when it was kept in the repo.
const legacyDBPath = "internal/datasource/data.db"

func NewConfig(e *env.Env) Config {
	logger := NewLogger()
	importLegacyDB(e.DBPath, logger)
	logger.Info("app database", "path", e.DBPath)
	return Config{
		Logger: logger,
		DB:     datasource.NewSQLiteDB(e.DBPath, logger),
	}
}

// importLegacyDB copies the old in-repo database to the new location once, so
// saved connections survive the move out of the git tree.
func importLegacyDB(target string, logger *slog.Logger) {
	if _, err := os.Stat(target); err == nil {
		return
	}
	if _, err := os.Stat(legacyDBPath); err != nil {
		return
	}
	// Fold the WAL into the main file first so the copy is complete.
	if db, err := sqlx.Connect("sqlite3", legacyDBPath); err == nil {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		_ = db.Close()
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return
	}
	src, err := os.Open(legacyDBPath)
	if err != nil {
		return
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		logger.Error("could not import legacy database", "err", err)
		return
	}
	logger.Info("imported saved connections from legacy database", "from", legacyDBPath, "to", target)
}

func NewLogger() *slog.Logger {
	return slog.New(
		slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		}),
	)
}

func NewServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Long enough for big exports and slow queries; queries have their own
		// timeout (VISION_QUERY_TIMEOUT).
		WriteTimeout: 10 * time.Minute,
		IdleTimeout:  60 * time.Second,
	}
}
