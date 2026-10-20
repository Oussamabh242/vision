package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/adapters/common"
	"github.com/Oussamabh242/vision/internal/databases/types"
)

func (s *SqliteAdapter) ProfileColumn(ctx context.Context, table, column string, filters []types.Filters) (types.ColumnProfile, error) {
	prof := types.ColumnProfile{Column: column}
	colTypes, err := getColumnTypes(ctx, s.DB, table)
	if err != nil {
		return prof, err
	}
	typ, ok := colTypes[column]
	if !ok {
		return prof, fmt.Errorf("column %q not found in table %q", column, table)
	}
	prof.Type = typ
	where, args, err := buildWhereClauseFromFilters(filters, colTypes)
	if err != nil {
		return prof, err
	}
	base := "(SELECT * FROM " + quoteIdentifier(table) + where + ") s"
	col := "s." + quoteIdentifier(column)

	var mn, mx sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*), count(*) - count(`+col+`), count(DISTINCT `+col+`), CAST(min(`+col+`) AS TEXT), CAST(max(`+col+`) AS TEXT) FROM `+base, args...).
		Scan(&prof.Total, &prof.Nulls, &prof.Distinct, &mn, &mx); err != nil {
		return prof, err
	}
	prof.Min, prof.Max = mn.String, mx.String

	if err := s.DB.SelectContext(ctx, &prof.Top, `SELECT COALESCE(CAST(`+col+` AS TEXT), '') AS value, `+col+` IS NULL AS is_null, count(*) AS n
		FROM `+base+` GROUP BY 1, 2 ORDER BY 3 DESC, 1 LIMIT 10`, args...); err != nil {
		return prof, err
	}

	if common.ColumnKind(typ) == "number" && prof.Distinct > 1 {
		var lo, hi sql.NullFloat64
		if err := s.DB.QueryRowContext(ctx, `SELECT min(CAST(`+col+` AS REAL)), max(CAST(`+col+` AS REAL)) FROM `+base, args...).Scan(&lo, &hi); err == nil &&
			lo.Valid && hi.Valid && hi.Float64 > lo.Float64 {
			const bins = 16
			var rows []struct {
				B int   `db:"b"`
				N int64 `db:"n"`
			}
			bargs := append(append([]any{}, args...), lo.Float64, hi.Float64, lo.Float64)
			q := fmt.Sprintf(`SELECT MIN(CAST((CAST(%s AS REAL) - ?) * %d / (? - ?) AS INTEGER) + 1, %d) AS b, count(*) AS n
				FROM %s WHERE %s IS NOT NULL GROUP BY 1 ORDER BY 1`, col, bins, bins, base, col)
			if err := s.DB.SelectContext(ctx, &rows, q, bargs...); err != nil {
				return prof, err
			}
			prof.Histogram = common.Buckets(lo.Float64, hi.Float64, bins, false, func(add func(int, int64)) {
				for _, r := range rows {
					add(r.B, r.N)
				}
			})
		}
	}
	return prof, nil
}

func (s *SqliteAdapter) Health(ctx context.Context) (types.Health, error) {
	h := types.Health{Supported: true}
	tables, err := s.ListTables(ctx)
	if err != nil {
		return h, err
	}
	var hasStats int
	_ = s.DB.GetContext(ctx, &hasStats, `SELECT count(*) FROM sqlite_master WHERE name = 'sqlite_stat1'`)

	for _, t := range tables {
		if t.IsView() {
			continue
		}
		// Leading columns of every index on the table.
		var idxNames []string
		_ = s.DB.SelectContext(ctx, &idxNames, `SELECT name FROM pragma_index_list(?)`, t.Name)
		leading := map[string]bool{}
		for _, ix := range idxNames {
			var cols []string
			_ = s.DB.SelectContext(ctx, &cols, `SELECT COALESCE(name, '') FROM pragma_index_info(?) ORDER BY seqno`, ix)
			leading[strings.Join(cols, ",")] = true
			if len(cols) > 0 {
				leading[cols[0]] = true
			}
		}
		pks, _ := s.GetPrimaryKeyColumns(ctx, t.Name)
		if len(pks) > 0 {
			leading[pks[0]] = true
			leading[strings.Join(pks, ",")] = true
		}

		fks, _ := getForeignKeys(ctx, s.DB, t.Name)
		byID := map[int][]foreignKeyRow{}
		for _, fk := range fks {
			byID[fk.ID] = append(byID[fk.ID], fk)
		}
		for _, group := range byID {
			cols := make([]string, len(group))
			quoted := make([]string, len(group))
			for i, fk := range group {
				cols[i] = fk.From
				quoted[i] = quoteIdentifier(fk.From)
			}
			if leading[strings.Join(cols, ",")] || (len(cols) == 1 && leading[cols[0]]) {
				continue
			}
			h.Findings = append(h.Findings, types.Finding{
				Kind: "missing_fk_index", Severity: "medium", Table: t.Name,
				Title:  fmt.Sprintf("Foreign key %s.(%s) has no index", t.Name, strings.Join(cols, ", ")),
				Detail: fmt.Sprintf("Lookups from %s and deletes in it scan all %d rows of %s.", group[0].Table, max(t.Rows, 0), t.Name),
				Fix:    fmt.Sprintf("CREATE INDEX %s ON %s (%s);", quoteIdentifier("idx_"+t.Name+"_"+strings.Join(cols, "_")), quoteIdentifier(t.Name), strings.Join(quoted, ", ")),
			})
		}
		if len(pks) == 0 {
			h.Findings = append(h.Findings, types.Finding{
				Kind: "no_pk", Severity: "low", Table: t.Name,
				Title:  fmt.Sprintf("%s has no primary key", t.Name),
				Detail: "Vision can show its rows but not edit them.",
			})
		}
	}
	if hasStats == 0 && len(tables) > 0 {
		h.Findings = append(h.Findings, types.Finding{
			Kind: "not_analyzed", Severity: "low",
			Title:  "The database has never been analyzed",
			Detail: "SQLite's planner has no statistics, so it can pick poor indexes on larger tables.",
			Fix:    "ANALYZE;",
		})
	}
	return h, nil
}
