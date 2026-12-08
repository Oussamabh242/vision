// Package store reads and writes Vision's own data: saved connections, query
// history and saved queries.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/jmoiron/sqlx"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	DB *sqlx.DB
}

func New(db *sqlx.DB) *Store { return &Store{DB: db} }

const connColumns = `connection_name, connection_slug, db_type, host, port, username, password, db_name, ssl_mode, env, read_only, color`

func (s *Store) ListConnections(ctx context.Context) ([]shared.DatabaseConn, error) {
	out := []shared.DatabaseConn{}
	err := s.DB.SelectContext(ctx, &out, `SELECT `+connColumns+` FROM database_connections ORDER BY created_at IS NOT NULL, created_at, connection_name`)
	return out, err
}

func (s *Store) GetConnection(ctx context.Context, slug string) (shared.DatabaseConn, error) {
	var c shared.DatabaseConn
	err := s.DB.GetContext(ctx, &c, `SELECT `+connColumns+` FROM database_connections WHERE connection_slug = ?`, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// uniqueSlug appends -2, -3, ... until the slug is free (ignoring except).
func (s *Store) uniqueSlug(ctx context.Context, name, except string) (string, error) {
	base := shared.GenerateSlug(name)
	slug := base
	for i := 2; ; i++ {
		var n int
		if err := s.DB.GetContext(ctx, &n, `SELECT count(*) FROM database_connections WHERE connection_slug = ? AND connection_slug <> ?`, slug, except); err != nil {
			return "", err
		}
		if n == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
}

func (s *Store) CreateConnection(ctx context.Context, c shared.DatabaseConn) (shared.DatabaseConn, error) {
	slug, err := s.uniqueSlug(ctx, c.ConnectionName, "")
	if err != nil {
		return c, err
	}
	c.Slug = slug
	_, err = s.DB.ExecContext(ctx, `INSERT INTO database_connections (`+connColumns+`, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ConnectionName, c.Slug, c.DbType, c.Host, c.Port, c.Username, c.Password, c.DbName, c.SSLMode, c.Env, c.ReadOnly, c.Color, time.Now().UTC())
	if err != nil {
		return c, fmt.Errorf("could not save connection (is the name already used?): %w", err)
	}
	return c, nil
}

// UpdateConnection rewrites a connection. An empty password keeps the old one.
func (s *Store) UpdateConnection(ctx context.Context, slug string, c shared.DatabaseConn) (shared.DatabaseConn, error) {
	old, err := s.GetConnection(ctx, slug)
	if err != nil {
		return c, err
	}
	if c.Password == "" {
		c.Password = old.Password
	}
	c.Slug = slug
	if c.ConnectionName != old.ConnectionName {
		if c.Slug, err = s.uniqueSlug(ctx, c.ConnectionName, slug); err != nil {
			return c, err
		}
	}
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE database_connections SET connection_name = ?, connection_slug = ?, db_type = ?, host = ?, port = ?,
		username = ?, password = ?, db_name = ?, ssl_mode = ?, env = ?, read_only = ?, color = ? WHERE connection_slug = ?`,
		c.ConnectionName, c.Slug, c.DbType, c.Host, c.Port, c.Username, c.Password, c.DbName, c.SSLMode, c.Env, c.ReadOnly, c.Color, slug)
	if err != nil {
		return c, err
	}
	for _, t := range []string{"query_history", "saved_queries", "dashboard_widgets"} {
		if _, err := tx.ExecContext(ctx, `UPDATE `+t+` SET connection_slug = ? WHERE connection_slug = ?`, c.Slug, slug); err != nil {
			return c, err
		}
	}
	return c, tx.Commit()
}

func (s *Store) DeleteConnection(ctx context.Context, slug string) error {
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM query_history WHERE connection_slug = ?`,
		`DELETE FROM saved_queries WHERE connection_slug = ?`,
		`DELETE FROM dashboard_widgets WHERE connection_slug = ?`,
		`DELETE FROM database_connections WHERE connection_slug = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, slug); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type HistoryEntry struct {
	ID         int64     `db:"id"`
	Slug       string    `db:"connection_slug"`
	Query      string    `db:"query"`
	Source     string    `db:"source"`
	Status     string    `db:"status"`
	Rows       int64     `db:"rows"`
	DurationMS int64     `db:"duration_ms"`
	Error      string    `db:"error"`
	CreatedAt  time.Time `db:"created_at"`
}

func (s *Store) AddHistory(ctx context.Context, h HistoryEntry) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO query_history (connection_slug, query, source, status, rows, duration_ms, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, h.Slug, h.Query, h.Source, h.Status, h.Rows, h.DurationMS, h.Error, time.Now().UTC())
	if err != nil {
		return err
	}
	// Keep the most recent 500 entries per connection.
	_, err = s.DB.ExecContext(ctx, `DELETE FROM query_history WHERE connection_slug = ? AND id NOT IN (
		SELECT id FROM query_history WHERE connection_slug = ? ORDER BY id DESC LIMIT 500)`, h.Slug, h.Slug)
	return err
}

func (s *Store) ListHistory(ctx context.Context, slug, search string, limit int) ([]HistoryEntry, error) {
	out := []HistoryEntry{}
	err := s.DB.SelectContext(ctx, &out, `SELECT id, connection_slug, query, source, status, rows, duration_ms, error, created_at
		FROM query_history WHERE connection_slug = ? AND (? = '' OR query LIKE '%' || ? || '%')
		ORDER BY id DESC LIMIT ?`, slug, search, search, limit)
	return out, err
}

func (s *Store) ClearHistory(ctx context.Context, slug string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM query_history WHERE connection_slug = ?`, slug)
	return err
}

type SavedQuery struct {
	ID        int64     `db:"id"`
	Slug      string    `db:"connection_slug"`
	Name      string    `db:"name"`
	Query     string    `db:"query"`
	CreatedAt time.Time `db:"created_at"`
}

func (s *Store) SaveQuery(ctx context.Context, slug, name, query string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO saved_queries (connection_slug, name, query, created_at) VALUES (?, ?, ?, ?)`,
		slug, name, query, time.Now().UTC())
	return err
}

func (s *Store) ListSaved(ctx context.Context, slug string) ([]SavedQuery, error) {
	out := []SavedQuery{}
	err := s.DB.SelectContext(ctx, &out, `SELECT id, connection_slug, name, query, created_at FROM saved_queries WHERE connection_slug = ? ORDER BY name`, slug)
	return out, err
}

func (s *Store) DeleteSaved(ctx context.Context, slug string, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM saved_queries WHERE connection_slug = ? AND id = ?`, slug, id)
	return err
}

// Widget is a query pinned to a connection's dashboard.
type Widget struct {
	ID    int64  `db:"id"`
	Slug  string `db:"connection_slug"`
	Title string `db:"title"`
	Query string `db:"query"`
	// Viz is table, number, bar, line, pie or scatter.
	Viz      string    `db:"viz"`
	XCol     string    `db:"x_col"`
	YCols    string    `db:"y_cols"` // JSON array
	Width    int       `db:"width"`  // 1 or 2 grid columns
	Position int       `db:"position"`
	Created  time.Time `db:"created_at"`
}

func (s *Store) AddWidget(ctx context.Context, w Widget) (int64, error) {
	var pos int
	_ = s.DB.GetContext(ctx, &pos, `SELECT COALESCE(MAX(position), 0) + 1 FROM dashboard_widgets WHERE connection_slug = ?`, w.Slug)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO dashboard_widgets (connection_slug, title, query, viz, x_col, y_cols, width, position, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, w.Slug, w.Title, w.Query, w.Viz, w.XCol, w.YCols, w.Width, pos, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ListWidgets(ctx context.Context, slug string) ([]Widget, error) {
	out := []Widget{}
	err := s.DB.SelectContext(ctx, &out, `SELECT id, connection_slug, title, query, viz, x_col, y_cols, width, position, created_at
		FROM dashboard_widgets WHERE connection_slug = ? ORDER BY position, id`, slug)
	return out, err
}

func (s *Store) GetWidget(ctx context.Context, slug string, id int64) (Widget, error) {
	var w Widget
	err := s.DB.GetContext(ctx, &w, `SELECT id, connection_slug, title, query, viz, x_col, y_cols, width, position, created_at
		FROM dashboard_widgets WHERE connection_slug = ? AND id = ?`, slug, id)
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

// UpdateWidget changes how a widget looks; the query stays fixed.
func (s *Store) UpdateWidget(ctx context.Context, w Widget) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE dashboard_widgets SET title = ?, viz = ?, x_col = ?, y_cols = ?, width = ?
		WHERE connection_slug = ? AND id = ?`, w.Title, w.Viz, w.XCol, w.YCols, w.Width, w.Slug, w.ID)
	return err
}

func (s *Store) DeleteWidget(ctx context.Context, slug string, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM dashboard_widgets WHERE connection_slug = ? AND id = ?`, slug, id)
	return err
}

// MoveWidget swaps a widget with its neighbour (dir -1 = earlier, +1 = later).
func (s *Store) MoveWidget(ctx context.Context, slug string, id int64, dir int) error {
	ws, err := s.ListWidgets(ctx, slug)
	if err != nil {
		return err
	}
	for i := range ws {
		if ws[i].ID != id {
			continue
		}
		j := i + dir
		if j < 0 || j >= len(ws) {
			return nil
		}
		ws[i], ws[j] = ws[j], ws[i]
		tx, err := s.DB.BeginTxx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for k, w := range ws {
			if _, err := tx.ExecContext(ctx, `UPDATE dashboard_widgets SET position = ? WHERE id = ?`, k, w.ID); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	return ErrNotFound
}
