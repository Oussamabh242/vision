package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/adapters/common"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"

	_ "github.com/mattn/go-sqlite3"
)

type SqliteAdapter struct {
	DB *sqlx.DB
}

func open(ctx context.Context, params ports.ConnectionParams) (*sqlx.DB, error) {
	path := strings.TrimSpace(params.Database)
	if path == "" {
		return nil, fmt.Errorf("sqlite database file path is required")
	}
	// The driver silently creates missing files; a typo should be an error.
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("sqlite file %q: %w", path, err)
		}
	}
	db, err := sqlx.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	for _, pragma := range []string{`PRAGMA foreign_keys=ON;`, `PRAGMA busy_timeout=5000;`} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return db, nil
}

func (s *SqliteAdapter) TestConnection(ctx context.Context, params ports.ConnectionParams) error {
	db, err := open(ctx, params)
	if err != nil {
		return err
	}
	defer db.Close()
	var n int
	return db.GetContext(ctx, &n, `SELECT count(*) FROM sqlite_master`)
}

func (s *SqliteAdapter) Connect(ctx context.Context, params ports.ConnectionParams) (ports.DatabasePort, error) {
	db, err := open(ctx, params)
	if err != nil {
		return nil, err
	}
	// One writer at a time keeps PRAGMAs per-connection consistent.
	db.SetMaxOpenConns(4)
	return &SqliteAdapter{DB: db}, nil
}

func (s *SqliteAdapter) Dialect() string { return "sqlite" }

func (s *SqliteAdapter) Close() error { return s.DB.Close() }

func (s *SqliteAdapter) Ping(ctx context.Context) error { return s.DB.PingContext(ctx) }

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (s *SqliteAdapter) Execute(ctx context.Context, query string, opts types.ExecOptions) (types.ResultSet, error) {
	return common.Run(ctx, s.DB, query, opts,
		func(bool) *sql.TxOptions { return nil },
		func(ctx context.Context, conn *sqlx.Conn) (func(), error) {
			if _, err := conn.ExecContext(ctx, `PRAGMA query_only=ON`); err != nil {
				return nil, err
			}
			return func() { _, _ = conn.ExecContext(context.Background(), `PRAGMA query_only=OFF`) }, nil
		})
}

func (s *SqliteAdapter) Explain(ctx context.Context, query string, _ bool) (string, error) {
	query = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	var steps []struct {
		ID     int    `db:"id" json:"id"`
		Parent int    `db:"parent" json:"parent"`
		NotUse int    `db:"notused" json:"-"`
		Detail string `db:"detail" json:"detail"`
	}
	if err := s.DB.SelectContext(ctx, &steps, `EXPLAIN QUERY PLAN `+query); err != nil {
		return "", err
	}
	out, err := json.Marshal(steps)
	return string(out), err
}

func (s *SqliteAdapter) CancelBackend(context.Context, int64) error {
	return fmt.Errorf("sqlite has no server sessions to cancel")
}

func (s *SqliteAdapter) Browse(ctx context.Context, table string, f types.TableFilter) (types.ResultSet, error) {
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return types.ResultSet{}, err
	}
	where, args, err := buildWhereClauseFromFilters(f.Filters, colTypes)
	if err != nil {
		return types.ResultSet{}, err
	}

	query := `SELECT * FROM ` + quoteIdentifier(table) + where
	if sort := strings.TrimSpace(f.Sort); sort != "" {
		if _, ok := colTypes[sort]; !ok {
			return types.ResultSet{}, fmt.Errorf("unknown sort column %q", sort)
		}
		query += ` ORDER BY ` + quoteIdentifier(sort) + ` ` + types.NormalizeDir(f.Dir)
	}
	take := f.Take
	if take <= 0 {
		take = 50
	}
	query += ` LIMIT ? OFFSET ?`
	args = append(args, take, max(f.Skip, 0))
	return common.QueryRows(ctx, s.DB, query, args, 0)
}

func (s *SqliteAdapter) CountRows(ctx context.Context, table string, filters []types.Filters) (int64, error) {
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return 0, err
	}
	where, args, err := buildWhereClauseFromFilters(filters, colTypes)
	if err != nil {
		return 0, err
	}
	var n int64
	err = s.DB.GetContext(ctx, &n, `SELECT COUNT(*) FROM `+quoteIdentifier(table)+where, args...)
	return n, err
}

func (s *SqliteAdapter) CreateRow(ctx context.Context, table string, fields []types.FieldValue) error {
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return err
	}
	cols, vals := common.FieldsToInsert(fields)
	if err := common.CheckColumns(colTypes, cols, table); err != nil {
		return err
	}
	q := `INSERT INTO ` + quoteIdentifier(table)
	if len(cols) == 0 {
		q += ` DEFAULT VALUES`
	} else {
		quoted := make([]string, len(cols))
		ph := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = quoteIdentifier(c)
			ph[i] = "?"
			if v, ok := vals[i].(string); ok {
				if vals[i], err = convertToType(v, colTypes[c]); err != nil {
					return fmt.Errorf("column %s: %w", c, err)
				}
			}
		}
		q += ` (` + strings.Join(quoted, ", ") + `) VALUES (` + strings.Join(ph, ", ") + `)`
	}
	_, err = s.DB.ExecContext(ctx, q, vals...)
	return err
}

func (s *SqliteAdapter) UpdateRow(ctx context.Context, table string, fields []types.FieldValue, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return err
	}
	args := []any{}
	var set []string
	for _, f := range fields {
		if f.Kind == "default" {
			continue
		}
		if err := common.CheckColumns(colTypes, []string{f.Column}, table); err != nil {
			return err
		}
		v := common.FieldValueArg(f)
		if str, ok := v.(string); ok {
			if v, err = convertToType(str, colTypes[f.Column]); err != nil {
				return fmt.Errorf("column %s: %w", f.Column, err)
			}
		}
		args = append(args, v)
		set = append(set, quoteIdentifier(f.Column)+` = ?`)
	}
	if len(set) == 0 {
		return fmt.Errorf("nothing to update")
	}
	where, wargs, err := identityWhere(identity, colTypes, table)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE `+quoteIdentifier(table)+` SET `+strings.Join(set, ", ")+where, append(args, wargs...)...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("no rows updated: the row may have changed or been deleted")
	}
	return nil
}

func (s *SqliteAdapter) DeleteRow(ctx context.Context, table string, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return err
	}
	where, args, err := identityWhere(identity, colTypes, table)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM `+quoteIdentifier(table)+where, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("no rows deleted")
	}
	return nil
}

func identityWhere(identity types.RowIdentity, colTypes map[string]string, table string) (string, []any, error) {
	if err := common.CheckColumns(colTypes, identity.Columns, table); err != nil {
		return "", nil, err
	}
	parts := make([]string, len(identity.Columns))
	args := make([]any, len(identity.Columns))
	for i, c := range identity.Columns {
		v, err := convertToType(identity.Values[i], colTypes[c])
		if err != nil {
			return "", nil, fmt.Errorf("primary key %s: %w", c, err)
		}
		parts[i] = quoteIdentifier(c) + ` = ?`
		args[i] = v
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

func (s *SqliteAdapter) Stats(ctx context.Context) (types.Stats, error) {
	st := types.Stats{Engine: "SQLite", CacheHit: -1, Connections: -1}
	var pageCount, pageSize int64
	if err := s.DB.QueryRowContext(ctx, `SELECT sqlite_version(), (SELECT page_count FROM pragma_page_count()), (SELECT page_size FROM pragma_page_size())`).
		Scan(&st.Version, &pageCount, &pageSize); err != nil {
		return st, err
	}
	st.SizeBytes = pageCount * pageSize
	var file string
	_ = s.DB.GetContext(ctx, &file, `SELECT file FROM pragma_database_list WHERE name = 'main'`)
	st.Database = file

	tables, err := s.ListTables(ctx)
	if err != nil {
		return st, err
	}
	for _, t := range tables {
		if t.IsView() {
			st.ViewCount++
			continue
		}
		st.TableCount++
		st.Largest = append(st.Largest, types.TableSize{Name: t.Name, Rows: t.Rows, TotalBytes: -1, IndexBytes: -1})
	}
	_ = s.DB.GetContext(ctx, &st.IndexCount, `SELECT count(*) FROM sqlite_master WHERE type = 'index'`)
	// Largest by row count; SQLite has no per-table size without dbstat.
	for i := 1; i < len(st.Largest); i++ {
		for j := i; j > 0 && st.Largest[j].Rows > st.Largest[j-1].Rows; j-- {
			st.Largest[j], st.Largest[j-1] = st.Largest[j-1], st.Largest[j]
		}
	}
	if len(st.Largest) > 8 {
		st.Largest = st.Largest[:8]
	}
	return st, nil
}

// countTimeout bounds exact counts in the sidebar for big files.
const countTimeout = 2 * time.Second
