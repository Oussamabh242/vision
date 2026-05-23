package datasource

import (
	"log/slog"
	"os"

	_ "github.com/mattn/go-sqlite3"

	"github.com/jmoiron/sqlx"
)

func NewSQLiteDB(path string, log *slog.Logger) *sqlx.DB {
	db, err := sqlx.Connect("sqlite3", path)
	if err != nil {
		log.Error("failed to connect to sqlite", "error", slog.Any("error", err))
		os.Exit(1)
	}

	// sane defaults for real apps
	db.MustExec("PRAGMA journal_mode=WAL;")
	db.MustExec("PRAGMA foreign_keys=ON;")
	db.MustExec("PRAGMA synchronous=NORMAL;")

	return db
}
