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

	// db.MustExec(`
	// 	CREATE TABLE IF NOT EXISTS database_connections (
	// 		connection_name VARCHAR(255) PRIMARY KEY,
	// 		connectoin_slug VARCHAR(255) NOT NULL UNIQUE,
	// 		db_type VARCHAR(50) NOT NULL,
	// 		host VARCHAR(255) NOT NULL,
	// 		port INT NOT NULL,
	// 		username VARCHAR(255) NOT NULL,
	// 		password VARCHAR(255) NOT NULL,
	// 		db_name VARCHAR(255) NOT NULL,
	// 		CHECK (port > 0 AND port < 65535)
	// 	);
	// `)

	return db
}
