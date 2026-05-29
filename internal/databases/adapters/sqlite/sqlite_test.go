package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

func newTestAdapter(t *testing.T) *SqliteAdapter {
	t.Helper()

	path := filepath.Join(t.TempDir(), "test.db")
	db := sqlx.MustConnect("sqlite3", path)
	t.Cleanup(func() { _ = db.Close() })

	db.MustExec(`PRAGMA foreign_keys=ON;`)
	db.MustExec(`
		CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			email TEXT NOT NULL UNIQUE,
			name TEXT,
			age INTEGER DEFAULT 0
		);
		CREATE TABLE posts (
			id INTEGER PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id),
			title TEXT NOT NULL
		);
		INSERT INTO users (email, name, age) VALUES ('a@example.test', 'Alice', 30);
	`)

	return &SqliteAdapter{DB: db}
}

func TestSqliteAdapterImplementsDatabasePort(t *testing.T) {
	var _ ports.DatabasePort = (*SqliteAdapter)(nil)
}

func TestSqliteAdapterListRowsSchemaAndCRUD(t *testing.T) {
	adapter := newTestAdapter(t)

	tables, err := adapter.ListTables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("expected 2 tables, got %d", len(tables))
	}

	schema, err := adapter.GetTableSchema("users")
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.Columns) != 4 || !schema.Columns[0].IsPrimaryKey {
		t.Fatalf("unexpected schema: %+v", schema)
	}

	pk, err := adapter.GetPrimaryKeyColumns("users")
	if err != nil {
		t.Fatal(err)
	}
	if len(pk) != 1 || pk[0] != "id" {
		t.Fatalf("unexpected primary key columns: %+v", pk)
	}

	if err := adapter.CreateRow("users", []string{"email", "name", "age"}, []string{"b@example.test", "Bob", "20"}); err != nil {
		t.Fatal(err)
	}

	rows, cols, err := adapter.GetRowsForTable("users", types.QueryParams{Sort: "id", Dir: "asc", Page: 1, Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 4 || len(rows) != 2 {
		t.Fatalf("unexpected rows/cols: rows=%+v cols=%+v", rows, cols)
	}

	identity := types.RowIdentity{Columns: []string{"id"}, Values: []string{"2"}}
	if err := adapter.UpdateRow("users", []string{"email", "name", "age"}, []string{"b@example.test", "Bobby", "21"}, identity); err != nil {
		t.Fatal(err)
	}

	filtered, _, count, err := adapter.GetRowsForTableByFilters("users", types.TableFilter{
		Take:    10,
		Filters: []types.Filters{{Join: "where", Col: "name", Op: "contains", Value: "Bobb"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(filtered) != 1 {
		t.Fatalf("unexpected filtered rows/count: rows=%+v count=%d", filtered, count)
	}

	if err := adapter.DeleteRow("users", identity); err != nil {
		t.Fatal(err)
	}

	rows, _, err = adapter.GetRowsForTable("users", types.QueryParams{Sort: "id", Dir: "asc", Page: 1, Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row after delete, got %d", len(rows))
	}
}
