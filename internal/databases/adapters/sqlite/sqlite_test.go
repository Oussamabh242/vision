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

func vals(cols ...string) []types.FieldValue {
	out := []types.FieldValue{}
	for i := 0; i+1 < len(cols); i += 2 {
		out = append(out, types.FieldValue{Column: cols[i], Value: cols[i+1], Kind: "value"})
	}
	return out
}

func TestSqliteAdapterListRowsSchemaAndCRUD(t *testing.T) {
	ctx := context.Background()
	adapter := newTestAdapter(t)

	tables, err := adapter.ListTables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 || tables[1].Rows != 1 {
		t.Fatalf("unexpected tables: %+v", tables)
	}

	schema, err := adapter.GetTableSchema(ctx, "users")
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.Columns) != 4 || !schema.Columns[0].IsPrimaryKey || !schema.Columns[1].IsUnique {
		t.Fatalf("unexpected schema: %+v", schema)
	}
	if len(schema.References) != 1 || schema.References[0].Table != "posts" {
		t.Fatalf("expected posts to reference users: %+v", schema.References)
	}

	pk, err := adapter.GetPrimaryKeyColumns(ctx, "users")
	if err != nil {
		t.Fatal(err)
	}
	if len(pk) != 1 || pk[0] != "id" {
		t.Fatalf("unexpected primary key columns: %+v", pk)
	}

	fields := vals("email", "b@example.test", "name", "Bob")
	fields = append(fields, types.FieldValue{Column: "age", Kind: "default"})
	if err := adapter.CreateRow(ctx, "users", fields); err != nil {
		t.Fatal(err)
	}

	rs, err := adapter.Browse(ctx, "users", types.TableFilter{Sort: "id", Dir: "asc", Take: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.Columns) != 4 || len(rs.Rows) != 2 || rs.Rows[1][3].V != "0" {
		t.Fatalf("unexpected rows: %+v", rs.Rows)
	}

	identity := types.RowIdentity{Columns: []string{"id"}, Values: []string{"2"}}
	upd := vals("name", "Bobby", "age", "21")
	if err := adapter.UpdateRow(ctx, "users", upd, identity); err != nil {
		t.Fatal(err)
	}
	if err := adapter.UpdateRow(ctx, "users", []types.FieldValue{{Column: "name", Kind: "null"}}, types.RowIdentity{Columns: []string{"id"}, Values: []string{"1"}}); err != nil {
		t.Fatal(err)
	}

	filters := []types.Filters{{Join: "where", Col: "name", Op: "contains", Value: "Bobb"}}
	filtered, err := adapter.Browse(ctx, "users", types.TableFilter{Take: 10, Filters: filters})
	if err != nil {
		t.Fatal(err)
	}
	count, err := adapter.CountRows(ctx, "users", filters)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(filtered.Rows) != 1 {
		t.Fatalf("unexpected filtered rows/count: rows=%+v count=%d", filtered.Rows, count)
	}

	nulls, err := adapter.Browse(ctx, "users", types.TableFilter{Filters: []types.Filters{{Col: "name", Op: "is_null"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nulls.Rows) != 1 || !nulls.Rows[0][2].Null {
		t.Fatalf("expected one NULL name: %+v", nulls.Rows)
	}

	if err := adapter.DeleteRow(ctx, "users", identity); err != nil {
		t.Fatal(err)
	}
	rs, err = adapter.Browse(ctx, "users", types.TableFilter{Take: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.Rows) != 1 {
		t.Fatalf("expected 1 row after delete, got %d", len(rs.Rows))
	}
}

func TestSqliteAdapterRejectsHostileInput(t *testing.T) {
	ctx := context.Background()
	adapter := newTestAdapter(t)

	if _, err := adapter.Browse(ctx, "users", types.TableFilter{Sort: "id; DROP TABLE users", Take: 5}); err == nil {
		t.Fatal("expected unknown sort column error")
	}
	if _, err := adapter.Browse(ctx, "users", types.TableFilter{Sort: "id", Dir: "asc; DROP TABLE users", Take: 5}); err != nil {
		t.Fatalf("direction should be whitelisted, got %v", err)
	}
	if _, err := adapter.Browse(ctx, "users", types.TableFilter{Filters: []types.Filters{
		{Col: "id", Op: "gt", Value: "0"}, {Join: "or 1=1; --", Col: "id", Op: "gt", Value: "0"},
	}}); err == nil {
		t.Fatal("expected unsupported join error")
	}
	if _, err := adapter.Browse(ctx, `users"; DROP TABLE users; --`, types.TableFilter{}); err == nil {
		t.Fatal("expected unknown table error")
	}
	if _, err := adapter.Execute(ctx, "DELETE FROM users", types.ExecOptions{ReadOnly: true}); err == nil {
		t.Fatal("expected read-only execution to reject a delete")
	}
	rs, err := adapter.Execute(ctx, "DELETE FROM users", types.ExecOptions{DryRun: true})
	if err != nil || rs.RowsAffected != 1 {
		t.Fatalf("dry run: rs=%+v err=%v", rs, err)
	}
	n, err := adapter.CountRows(ctx, "users", nil)
	if err != nil || n != 1 {
		t.Fatalf("dry run must roll back, count=%d err=%v", n, err)
	}
}

func TestSqliteProfileAndHealth(t *testing.T) {
	ctx := context.Background()
	adapter := newTestAdapter(t)
	adapter.DB.MustExec(`INSERT INTO users (email, name, age) VALUES ('b@x.test', 'Bob', 40), ('c@x.test', NULL, 50)`)

	p, err := adapter.ProfileColumn(ctx, "users", "age", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 3 || p.Min != "30" || p.Max != "50" || len(p.Histogram) != 16 {
		t.Fatalf("unexpected profile: %+v", p)
	}
	var sum int64
	for _, b := range p.Histogram {
		sum += b.Count
	}
	if sum != 3 {
		t.Fatalf("histogram should hold all 3 values, got %d", sum)
	}

	h, err := adapter.Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range h.Findings {
		if f.Kind == "missing_fk_index" && f.Table == "posts" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a missing index on posts.user_id: %+v", h.Findings)
	}
}
