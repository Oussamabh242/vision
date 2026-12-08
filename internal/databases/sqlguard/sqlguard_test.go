package sqlguard

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		sql         string
		kind        Kind
		rows        bool
		statements  int
		destructive bool
	}{
		{"SELECT * FROM users", Read, true, 1, false},
		{"  select 1;  ", Read, true, 1, false},
		{"WITH x AS (SELECT 1) SELECT * FROM x", Read, true, 1, false},
		{"SELECT 'delete from users' AS s", Read, true, 1, false},
		{`SELECT "update", "delete" FROM t`, Read, true, 1, false},
		{"-- drop table users\nSELECT 1", Read, true, 1, false},
		{"/* truncate */ SELECT 1", Read, true, 1, false},
		{"SELECT $$ drop table x $$", Read, true, 1, false},
		{"select created_at, updated_at from users", Read, true, 1, false},
		{"EXPLAIN SELECT 1", Read, true, 1, false},
		{"DELETE FROM users WHERE id = 1", Write, false, 1, false},
		{"DELETE FROM users", Write, false, 1, true},
		{"UPDATE users SET name = 'x'", Write, false, 1, true},
		{"UPDATE users SET name = 'x' WHERE id = 2 RETURNING *", Write, true, 1, false},
		{"INSERT INTO t VALUES (1)", Write, false, 1, false},
		{"WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d", Write, true, 1, true},
		{"SELECT 1; DROP TABLE users", DDL, false, 2, true},
		{"CREATE TABLE x (id int)", DDL, false, 1, false},
		{"TRUNCATE orders", DDL, false, 1, true},
		{"SELECT * FROM t FOR UPDATE", Write, true, 1, false},
		{"select 1; ; ", Read, true, 1, false},
	}
	for _, c := range cases {
		got := Classify(c.sql)
		if got.Kind != c.kind || got.ReturnsRows != c.rows || got.Statements != c.statements || got.Destructive != c.destructive {
			t.Errorf("Classify(%q) = %+v, want kind=%s rows=%v statements=%d destructive=%v",
				c.sql, got, c.kind, c.rows, c.statements, c.destructive)
		}
	}
}

func TestSplitKeepsQuotedSemicolons(t *testing.T) {
	got := Split("select ';'; select \"a;b\" from t; -- c;\nselect 2")
	if len(got) != 3 {
		t.Fatalf("Split returned %d statements: %q", len(got), got)
	}
}
