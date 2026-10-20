package postgres

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
)

// These tests need a disposable Postgres database. Set VISION_TEST_PG to
// "host:port:user:password:dbname", e.g. localhost:5432:superset:superset:vision_demo.
// They create and drop their own vision_test_* tables.
func testAdapter(t *testing.T) *PostgresAdapter {
	t.Helper()
	spec := os.Getenv("VISION_TEST_PG")
	if spec == "" {
		t.Skip("VISION_TEST_PG not set")
	}
	parts := strings.SplitN(spec, ":", 5)
	if len(parts) != 5 {
		t.Fatalf("VISION_TEST_PG must be host:port:user:password:dbname")
	}
	port, _ := strconv.Atoi(parts[1])
	ctx := context.Background()
	p, err := (&PostgresAdapter{}).Connect(ctx, ports.ConnectionParams{Host: parts[0], Port: port, User: parts[2], Password: parts[3], Database: parts[4]})
	if err != nil {
		t.Fatal(err)
	}
	a := p.(*PostgresAdapter)
	name := fmt.Sprintf("vision_test_%d", time.Now().UnixNano())
	a.DB.MustExec(fmt.Sprintf(`CREATE TABLE %s (id serial PRIMARY KEY, "Name" text, meta jsonb, amount numeric(10,2), at timestamptz DEFAULT now())`, name))
	a.DB.MustExec(fmt.Sprintf(`INSERT INTO %s ("Name", meta, amount) VALUES ('alpha', '{"a":1}', 1.50), (NULL, NULL, 2.25)`, name))
	t.Cleanup(func() {
		a.DB.MustExec(`DROP TABLE IF EXISTS ` + name)
		_ = a.Close()
	})
	t.Setenv("VISION_TEST_TABLE", name)
	return a
}

func TestPostgresCatalogAndBrowse(t *testing.T) {
	a := testAdapter(t)
	table := os.Getenv("VISION_TEST_TABLE")
	ctx := context.Background()

	schema, err := a.GetTableSchema(ctx, table)
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.Columns) != 5 || !schema.Columns[0].IsPrimaryKey || !strings.Contains(schema.DDL, "PRIMARY KEY") {
		t.Fatalf("unexpected schema: %+v", schema)
	}

	rs, err := a.Browse(ctx, table, types.TableFilter{Sort: "Name", Dir: "desc", Take: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.Rows) != 2 || rs.Rows[0][1].V != "alpha" || !rs.Rows[1][1].Null {
		t.Fatalf("unexpected rows: %+v", rs.Rows)
	}

	n, err := a.CountRows(ctx, table, []types.Filters{{Col: "meta", Op: "equals", Value: `{"a": 1}`}, {Join: "or", Col: "amount", Op: "gt", Value: "2"}})
	if err != nil || n != 2 {
		t.Fatalf("count=%d err=%v", n, err)
	}

	if err := a.UpdateRow(ctx, table, []types.FieldValue{{Column: "amount", Value: "9.99", Kind: "value"}, {Column: "meta", Kind: "null"}},
		types.RowIdentity{Columns: []string{"id"}, Values: []string{rs.Rows[0][0].V}}); err != nil {
		t.Fatal(err)
	}
	if err := a.CreateRow(ctx, table, []types.FieldValue{{Column: "Name", Value: "gamma", Kind: "value"}, {Column: "at", Kind: "default"}}); err != nil {
		t.Fatal(err)
	}

	g, err := a.GetSchemaGraph(ctx)
	if err != nil || len(g.Tables) == 0 {
		t.Fatalf("graph err=%v", err)
	}
	if _, err := a.Stats(ctx); err != nil {
		t.Fatal(err)
	}
	if plan, err := a.Explain(ctx, "SELECT * FROM "+table, true); err != nil || !strings.Contains(plan, "Plan") {
		t.Fatalf("explain: %v %s", err, plan)
	}
}

func TestPostgresRejectsHostileInput(t *testing.T) {
	a := testAdapter(t)
	table := os.Getenv("VISION_TEST_TABLE")
	ctx := context.Background()

	if _, err := a.Browse(ctx, table, types.TableFilter{Sort: "id", Dir: "asc; DROP TABLE " + table + "; --"}); err != nil {
		t.Fatalf("direction should be whitelisted: %v", err)
	}
	if _, err := a.Browse(ctx, table, types.TableFilter{Sort: `id" ; DROP TABLE x; --`}); err == nil {
		t.Fatal("expected unknown sort column")
	}
	if _, err := a.Browse(ctx, table+`"; DROP TABLE x; --`, types.TableFilter{}); err == nil {
		t.Fatal("expected unknown table")
	}
	if _, err := a.Browse(ctx, table, types.TableFilter{Filters: []types.Filters{{Col: "id", Op: "gt", Value: "0"}, {Join: "; DROP", Col: "id", Op: "gt", Value: "1"}}}); err == nil {
		t.Fatal("expected bad join error")
	}
	if _, err := a.Browse(ctx, table, types.TableFilter{Filters: []types.Filters{{Col: "Name", Op: "equals", Value: "'; DROP TABLE x; --"}}}); err != nil {
		t.Fatalf("values must be bound: %v", err)
	}
	if _, err := a.Execute(ctx, "DELETE FROM "+table, types.ExecOptions{ReadOnly: true}); err == nil {
		t.Fatal("read-only execute must reject DELETE")
	}
	rs, err := a.Execute(ctx, "DELETE FROM "+table, types.ExecOptions{DryRun: true})
	if err != nil || rs.RowsAffected != 2 {
		t.Fatalf("dry run rs=%+v err=%v", rs, err)
	}
	if n, _ := a.CountRows(ctx, table, nil); n != 2 {
		t.Fatalf("dry run must roll back, count=%d", n)
	}
	if _, err := a.Browse(ctx, table, types.TableFilter{}); err != nil {
		t.Fatalf("table must still exist: %v", err)
	}
}

func TestPostgresProfileAndHealth(t *testing.T) {
	a := testAdapter(t)
	table := os.Getenv("VISION_TEST_TABLE")
	ctx := context.Background()

	p, err := a.ProfileColumn(ctx, table, "amount", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 2 || p.Distinct != 2 || p.Min != "1.50" || p.Max != "2.25" || len(p.Histogram) == 0 {
		t.Fatalf("unexpected numeric profile: %+v", p)
	}
	p, err = a.ProfileColumn(ctx, table, "Name", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Nulls != 1 || len(p.Top) != 2 {
		t.Fatalf("unexpected text profile: %+v", p)
	}
	if _, err := a.ProfileColumn(ctx, table, "meta", nil); err != nil {
		t.Fatalf("json columns must profile: %v", err)
	}
	if _, err := a.ProfileColumn(ctx, table, `amount"; DROP TABLE x; --`, nil); err == nil {
		t.Fatal("expected unknown column error")
	}

	h, err := a.Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Supported {
		t.Fatal("postgres health should be supported")
	}
}
