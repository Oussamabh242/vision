package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/adapters/common"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/lib/pq"
)

// profileSampleRows is roughly how many rows a profile reads on big tables.
const profileSampleRows = 200_000

func (p *PostgresAdapter) ProfileColumn(ctx context.Context, table, column string, filters []types.Filters) (types.ColumnProfile, error) {
	prof := types.ColumnProfile{Column: column}
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return prof, err
	}
	typ, ok := colTypes[column]
	if !ok {
		return prof, fmt.Errorf("column %q not found in table %q", column, table)
	}
	prof.Type = typ
	where, args, err := buildWhere(filters, colTypes)
	if err != nil {
		return prof, err
	}

	// Sample big unfiltered tables so a profile stays interactive.
	src := quoteIdentifier(table)
	if len(filters) == 0 {
		var est float64
		_ = p.DB.GetContext(ctx, &est, `SELECT reltuples FROM pg_class WHERE oid = `+relation, table)
		if est > profileSampleRows {
			pct := profileSampleRows / est * 100
			src += fmt.Sprintf(" TABLESAMPLE SYSTEM (%s)", strconv.FormatFloat(max(pct, 0.5), 'f', 3, 64))
			prof.Sampled = true
		}
	}
	base := "(SELECT * FROM " + src + where + ") s"
	col := "s." + quoteIdentifier(column)
	kind := common.ColumnKind(typ)

	minmax := "NULL::text, NULL::text"
	if kind != "json" && kind != "bool" && kind != "other" {
		minmax = "min(" + col + ")::text, max(" + col + ")::text"
	}
	var mn, mx sql.NullString
	if err := p.DB.QueryRowContext(ctx, `SELECT count(*), count(*) - count(`+col+`), count(DISTINCT `+col+`::text), `+minmax+` FROM `+base, args...).
		Scan(&prof.Total, &prof.Nulls, &prof.Distinct, &mn, &mx); err != nil {
		return prof, err
	}
	prof.Min, prof.Max = mn.String, mx.String

	if err := p.DB.SelectContext(ctx, &prof.Top, `SELECT COALESCE(`+col+`::text, '') AS value, `+col+` IS NULL AS is_null, count(*) AS n
		FROM `+base+` GROUP BY 1, 2 ORDER BY 3 DESC, 1 LIMIT 10`, args...); err != nil {
		return prof, err
	}

	// Histogram over numbers and times; times are bucketed by epoch seconds.
	expr := ""
	switch kind {
	case "number":
		expr = col + "::float8"
	case "time":
		expr = "extract(epoch FROM " + col + ")::float8"
	}
	if expr != "" && prof.Distinct > 1 {
		var lo, hi sql.NullFloat64
		if err := p.DB.QueryRowContext(ctx, `SELECT min(`+expr+`), max(`+expr+`) FROM `+base, args...).Scan(&lo, &hi); err != nil {
			return prof, err
		}
		if lo.Valid && hi.Valid && hi.Float64 > lo.Float64 {
			const bins = 16
			bargs := append(append([]any{}, args...), lo.Float64, hi.Float64)
			n := len(args)
			var rows []struct {
				B int   `db:"b"`
				N int64 `db:"n"`
			}
			q := fmt.Sprintf(`SELECT LEAST(width_bucket(%s, $%d::float8, $%d::float8, %d), %d) AS b, count(*) AS n
				FROM %s WHERE %s IS NOT NULL GROUP BY 1 ORDER BY 1`, expr, n+1, n+2, bins, bins, base, col)
			if err := p.DB.SelectContext(ctx, &rows, q, bargs...); err != nil {
				return prof, err
			}
			prof.Histogram = common.Buckets(lo.Float64, hi.Float64, bins, kind == "time", func(add func(int, int64)) {
				for _, r := range rows {
					add(r.B, r.N)
				}
			})
		}
	}
	return prof, nil
}

func (p *PostgresAdapter) Health(ctx context.Context) (types.Health, error) {
	h := types.Health{Supported: true}
	add := func(f types.Finding) { h.Findings = append(h.Findings, f) }

	var statsReset sql.NullTime
	_ = p.DB.GetContext(ctx, &statsReset, `SELECT stats_reset FROM pg_stat_database WHERE datname = current_database()`)
	since := "since statistics were last reset"
	if statsReset.Valid {
		since = "since " + statsReset.Time.Format("2 Jan 2006")
	}

	// Foreign keys without an index on their columns: deletes and joins on
	// the parent scan the whole child table.
	var missing []struct {
		Table string `db:"table_name"`
		Name  string `db:"conname"`
		Cols  string `db:"cols"`
		Size  int64  `db:"size"`
		Ref   string `db:"ref"`
	}
	if err := p.DB.SelectContext(ctx, &missing, `
		SELECT t.relname AS table_name, c.conname,
			array_to_string(ARRAY(SELECT quote_ident(a.attname) FROM unnest(c.conkey) WITH ORDINALITY k(n, o)
				JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.n ORDER BY k.o), ', ') AS cols,
			pg_relation_size(c.conrelid) AS size, r.relname AS ref
		FROM pg_constraint c
		JOIN pg_class t ON t.oid = c.conrelid
		JOIN pg_class r ON r.oid = c.confrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE c.contype = 'f' AND n.nspname = current_schema()
			AND NOT EXISTS (
				SELECT 1 FROM pg_index i
				WHERE i.indrelid = c.conrelid
					AND (string_to_array(i.indkey::text, ' ')::int2[])[1:array_length(c.conkey, 1)] @> c.conkey
					AND (string_to_array(i.indkey::text, ' ')::int2[])[1:array_length(c.conkey, 1)] <@ c.conkey)
		ORDER BY size DESC`); err != nil {
		return h, err
	}
	for _, m := range missing {
		sev := "medium"
		if m.Size > 10<<20 {
			sev = "high"
		}
		add(types.Finding{
			Kind: "missing_fk_index", Severity: sev, Table: m.Table,
			Title:  fmt.Sprintf("Foreign key %s.(%s) has no index", m.Table, m.Cols),
			Detail: fmt.Sprintf("Joins to %s and deletes from %s have to scan all of %s (%s).", m.Ref, m.Ref, m.Table, humanBytes(m.Size)),
			Fix:    fmt.Sprintf("CREATE INDEX CONCURRENTLY ON %s (%s);", quoteIdentifier(m.Table), m.Cols),
		})
	}

	var dups []struct {
		Table string         `db:"table_name"`
		Names pq.StringArray `db:"names"`
		Size  int64          `db:"size"`
	}
	if err := p.DB.SelectContext(ctx, &dups, `
		SELECT t.relname AS table_name, array_agg(ic.relname ORDER BY ic.relname) AS names, sum(pg_relation_size(i.indexrelid))::bigint AS size
		FROM pg_index i
		JOIN pg_class ic ON ic.oid = i.indexrelid
		JOIN pg_class t ON t.oid = i.indrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE n.nspname = current_schema()
		GROUP BY t.relname, i.indrelid, i.indkey::text, i.indclass::text,
			COALESCE(pg_get_expr(i.indexprs, i.indrelid), ''), COALESCE(pg_get_expr(i.indpred, i.indrelid), '')
		HAVING count(*) > 1`); err != nil {
		return h, err
	}
	for _, d := range dups {
		var drops []string
		for _, n := range d.Names[1:] {
			drops = append(drops, "DROP INDEX CONCURRENTLY "+quoteIdentifier(n)+";")
		}
		add(types.Finding{
			Kind: "duplicate_index", Severity: "medium", Table: d.Table,
			Title:  fmt.Sprintf("%d identical indexes on %s", len(d.Names), d.Table),
			Detail: fmt.Sprintf("%s index the same columns (%s together). Every write updates all of them.", strings.Join(d.Names, ", "), humanBytes(d.Size)),
			Fix:    strings.Join(drops, "\n"),
		})
	}

	var unused []struct {
		Table string `db:"table_name"`
		Index string `db:"index_name"`
		Size  int64  `db:"size"`
	}
	if err := p.DB.SelectContext(ctx, &unused, `
		SELECT s.relname AS table_name, s.indexrelname AS index_name, pg_relation_size(s.indexrelid) AS size
		FROM pg_stat_user_indexes s JOIN pg_index i ON i.indexrelid = s.indexrelid
		WHERE s.idx_scan = 0 AND NOT i.indisunique AND NOT i.indisprimary AND s.schemaname = current_schema()
			AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid = s.indexrelid)
		ORDER BY size DESC LIMIT 40`); err != nil {
		return h, err
	}
	for _, u := range unused {
		sev := "low"
		if u.Size > 10<<20 {
			sev = "medium"
		}
		add(types.Finding{
			Kind: "unused_index", Severity: sev, Table: u.Table,
			Title:  fmt.Sprintf("Index %s has never been used", u.Index),
			Detail: fmt.Sprintf("No scans %s. It costs %s and slows every write to %s. Check replicas and rare jobs before dropping it.", since, humanBytes(u.Size), u.Table),
			Fix:    "DROP INDEX CONCURRENTLY " + quoteIdentifier(u.Index) + ";",
		})
	}

	var tables []struct {
		Table      string       `db:"relname"`
		SeqScan    int64        `db:"seq_scan"`
		SeqRead    int64        `db:"seq_tup_read"`
		IdxScan    int64        `db:"idx_scan"`
		Live       int64        `db:"n_live_tup"`
		Dead       int64        `db:"n_dead_tup"`
		Analyzed   sql.NullTime `db:"analyzed"`
		HasPK      bool         `db:"has_pk"`
		Size       int64        `db:"size"`
		LastVacuum sql.NullTime `db:"vacuumed"`
	}
	if err := p.DB.SelectContext(ctx, &tables, `
		SELECT s.relname, s.seq_scan, s.seq_tup_read, COALESCE(s.idx_scan, 0) AS idx_scan, s.n_live_tup, s.n_dead_tup,
			GREATEST(s.last_analyze, s.last_autoanalyze) AS analyzed,
			GREATEST(s.last_vacuum, s.last_autovacuum) AS vacuumed,
			EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = s.relid AND i.indisprimary) AS has_pk,
			pg_total_relation_size(s.relid) AS size
		FROM pg_stat_user_tables s WHERE s.schemaname = current_schema()
		ORDER BY size DESC`); err != nil {
		return h, err
	}
	for _, t := range tables {
		if t.Live > 10_000 && t.SeqScan > 50 && t.SeqScan > 10*t.IdxScan && t.SeqRead > 100*t.Live {
			add(types.Finding{
				Kind: "seq_scans", Severity: "medium", Table: t.Table,
				Title:  fmt.Sprintf("%s is mostly read with full scans", t.Table),
				Detail: fmt.Sprintf("%d sequential scans read %s rows %s, against %d index scans. Look at the filters your queries use on it.", t.SeqScan, compact(t.SeqRead), since, t.IdxScan),
				Fix:    fmt.Sprintf("-- Find the slow filters first, e.g.\nEXPLAIN SELECT * FROM %s WHERE …;", quoteIdentifier(t.Table)),
			})
		}
		if t.Dead > 10_000 && float64(t.Dead) > 0.2*float64(t.Live) {
			last := "never"
			if t.LastVacuum.Valid {
				last = t.LastVacuum.Time.Format("2 Jan 15:04")
			}
			add(types.Finding{
				Kind: "bloat", Severity: "medium", Table: t.Table,
				Title:  fmt.Sprintf("%s has %s dead rows", t.Table, compact(t.Dead)),
				Detail: fmt.Sprintf("%.0f%% of its live rows. Last vacuum: %s.", float64(t.Dead)/float64(max(t.Live, 1))*100, last),
				Fix:    "VACUUM (ANALYZE) " + quoteIdentifier(t.Table) + ";",
			})
		}
		if !t.Analyzed.Valid && t.Live > 1000 {
			add(types.Finding{
				Kind: "not_analyzed", Severity: "low", Table: t.Table,
				Title:  fmt.Sprintf("%s has never been analyzed", t.Table),
				Detail: "The planner is guessing its row counts and value distribution, which leads to bad plans.",
				Fix:    "ANALYZE " + quoteIdentifier(t.Table) + ";",
			})
		}
		if !t.HasPK {
			add(types.Finding{
				Kind: "no_pk", Severity: "low", Table: t.Table,
				Title:  fmt.Sprintf("%s has no primary key", t.Table),
				Detail: "Rows can't be told apart reliably: Vision can show them but not edit them, and logical replication can't update them.",
				Fix:    fmt.Sprintf("ALTER TABLE %s ADD PRIMARY KEY (…);", quoteIdentifier(t.Table)),
			})
		}
	}
	return h, nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func compact(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	}
	return strconv.FormatInt(n, 10)
}
