package datasource

import (
	"log/slog"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"

	"github.com/jmoiron/sqlx"
)

// NewSQLiteDB opens the app database and brings its schema up to date.
func NewSQLiteDB(path string, log *slog.Logger) *sqlx.DB {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			log.Error("failed to create data dir", "dir", dir, "error", err)
			os.Exit(1)
		}
	}
	db, err := sqlx.Connect("sqlite3", path)
	if err != nil {
		log.Error("failed to connect to sqlite", "error", slog.Any("error", err))
		os.Exit(1)
	}

	// sane defaults for real apps
	db.MustExec("PRAGMA journal_mode=WAL;")
	db.MustExec("PRAGMA foreign_keys=ON;")
	db.MustExec("PRAGMA synchronous=NORMAL;")

	if err := migrate(db); err != nil {
		log.Error("failed to migrate app database", "error", err)
		os.Exit(1)
	}
	return db
}

// migrations run in order once each; append new ones at the end.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS database_connections (
		connection_name VARCHAR(255) PRIMARY KEY,
		connection_slug VARCHAR(255) NOT NULL UNIQUE,
		db_type VARCHAR(50) NOT NULL,
		host VARCHAR(255),
		port INT,
		username VARCHAR(255),
		password VARCHAR(255),
		db_name VARCHAR(255),
		CHECK (port > 0 AND port < 65535)
	);`,
	`ALTER TABLE database_connections ADD COLUMN ssl_mode TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE database_connections ADD COLUMN env TEXT NOT NULL DEFAULT 'local';`,
	`ALTER TABLE database_connections ADD COLUMN read_only BOOLEAN NOT NULL DEFAULT 0;`,
	`ALTER TABLE database_connections ADD COLUMN color TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE database_connections ADD COLUMN created_at TIMESTAMP;`,
	`CREATE TABLE IF NOT EXISTS query_history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		connection_slug TEXT NOT NULL,
		query TEXT NOT NULL,
		source TEXT NOT NULL DEFAULT 'editor',
		status TEXT NOT NULL,
		rows INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE INDEX IF NOT EXISTS query_history_slug ON query_history (connection_slug, id DESC);`,
	`CREATE TABLE IF NOT EXISTS saved_queries (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		connection_slug TEXT NOT NULL,
		name TEXT NOT NULL,
		query TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS dashboard_widgets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		connection_slug TEXT NOT NULL,
		title TEXT NOT NULL,
		query TEXT NOT NULL,
		viz TEXT NOT NULL DEFAULT 'table',
		x_col TEXT NOT NULL DEFAULT '',
		y_cols TEXT NOT NULL DEFAULT '[]',
		width INTEGER NOT NULL DEFAULT 1,
		position INTEGER NOT NULL DEFAULT 0,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,
}

func migrate(db *sqlx.DB) error {
	db.MustExec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`)
	var current int
	if err := db.Get(&current, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); err != nil {
		return err
	}
	// Databases created before schema_migrations existed already have the
	// connections table (migration 1).
	if current == 0 {
		var n int
		_ = db.Get(&n, `SELECT count(*) FROM sqlite_master WHERE name = 'database_connections'`)
		if n > 0 {
			current = 1
			db.MustExec(`INSERT INTO schema_migrations (version) VALUES (1)`)
		}
	}
	for i := current; i < len(migrations); i++ {
		tx, err := db.Beginx()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
