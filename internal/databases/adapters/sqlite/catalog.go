package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"
)

type tableInfoRow struct {
	CID        int            `db:"cid"`
	Name       string         `db:"name"`
	Type       string         `db:"type"`
	NotNull    int            `db:"notnull"`
	DefaultVal sql.NullString `db:"dflt_value"`
	PK         int            `db:"pk"`
}

type foreignKeyRow struct {
	ID       int            `db:"id"`
	Seq      int            `db:"seq"`
	Table    string         `db:"table"`
	From     string         `db:"from"`
	To       sql.NullString `db:"to"`
	OnUpdate string         `db:"on_update"`
	OnDelete string         `db:"on_delete"`
	Match    string         `db:"match"`
}

func (s *SqliteAdapter) ListTables(ctx context.Context) ([]types.TableItem, error) {
	tables := []types.TableItem{}
	if err := s.DB.SelectContext(ctx, &tables, `
		SELECT name AS table_name, type AS kind, -1 AS rows, false AS estimated
		FROM sqlite_master
		WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'
		ORDER BY name`); err != nil {
		return nil, err
	}
	for i := range tables {
		if tables[i].IsView() {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, countTimeout)
		var n int64
		if err := s.DB.GetContext(cctx, &n, `SELECT COUNT(*) FROM `+quoteIdentifier(tables[i].Name)); err == nil {
			tables[i].Rows = n
		}
		cancel()
	}
	return tables, nil
}

func getTableInfo(ctx context.Context, db *sqlx.DB, table string) ([]tableInfoRow, error) {
	var rows []tableInfoRow
	err := db.SelectContext(ctx, &rows, `SELECT cid, name, type, "notnull", dflt_value, pk FROM pragma_table_info(?)`, table)
	if err == nil && len(rows) == 0 {
		return nil, fmt.Errorf("table %q not found", table)
	}
	return rows, err
}

func getForeignKeys(ctx context.Context, db *sqlx.DB, table string) ([]foreignKeyRow, error) {
	var rows []foreignKeyRow
	err := db.SelectContext(ctx, &rows, `SELECT id, seq, "table", "from", "to", on_update, on_delete, "match" FROM pragma_foreign_key_list(?)`, table)
	return rows, err
}

func getColumnTypes(ctx context.Context, db *sqlx.DB, table string) (map[string]string, error) {
	info, err := getTableInfo(ctx, db, table)
	if err != nil {
		return nil, err
	}
	colTypes := make(map[string]string, len(info))
	for _, col := range info {
		colTypes[col.Name] = col.Type
	}
	return colTypes, nil
}

func (s *SqliteAdapter) GetPrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	info, err := getTableInfo(ctx, s.DB, table)
	if err != nil {
		return nil, err
	}
	pkByPosition := map[int]string{}
	maxPosition := 0
	for _, col := range info {
		if col.PK > 0 {
			pkByPosition[col.PK] = col.Name
			maxPosition = max(maxPosition, col.PK)
		}
	}
	columns := []string{}
	for i := 1; i <= maxPosition; i++ {
		if col, ok := pkByPosition[i]; ok {
			columns = append(columns, col)
		}
	}
	return columns, nil
}

// fkTarget resolves the referenced column; SQLite leaves it NULL when the
// foreign key points at the parent's primary key implicitly.
func (s *SqliteAdapter) fkTarget(ctx context.Context, fk foreignKeyRow) string {
	if fk.To.Valid && fk.To.String != "" {
		return fk.To.String
	}
	if pks, err := s.GetPrimaryKeyColumns(ctx, fk.Table); err == nil && len(pks) > 0 {
		return pks[min(fk.Seq, len(pks)-1)]
	}
	return "rowid"
}

func (s *SqliteAdapter) GetTableSchema(ctx context.Context, table string) (types.TableSchema, error) {
	schema := types.TableSchema{TableName: table, Kind: "table"}
	var master struct {
		Type string         `db:"type"`
		SQL  sql.NullString `db:"sql"`
	}
	if err := s.DB.GetContext(ctx, &master, `SELECT type, sql FROM sqlite_master WHERE name = ? AND type IN ('table', 'view')`, table); err != nil {
		if err == sql.ErrNoRows {
			return schema, fmt.Errorf("table %q not found", table)
		}
		return schema, err
	}
	schema.Kind = master.Type
	schema.DDL = master.SQL.String + ";"

	info, err := getTableInfo(ctx, s.DB, table)
	if err != nil {
		return schema, err
	}
	fks, err := getForeignKeys(ctx, s.DB, table)
	if err != nil {
		return schema, err
	}
	fkByColumn := map[string]foreignKeyRow{}
	for _, fk := range fks {
		fkByColumn[fk.From] = fk
	}

	var idx []struct {
		Seq     int    `db:"seq"`
		Name    string `db:"name"`
		Unique  int    `db:"unique"`
		Origin  string `db:"origin"`
		Partial int    `db:"partial"`
	}
	if err := s.DB.SelectContext(ctx, &idx, `SELECT seq, name, "unique", origin, partial FROM pragma_index_list(?)`, table); err != nil {
		return schema, err
	}
	uniqueCols := map[string]bool{}
	for _, ix := range idx {
		var cols []string
		_ = s.DB.SelectContext(ctx, &cols, `SELECT COALESCE(name, '<expr>') FROM pragma_index_info(?) ORDER BY seqno`, ix.Name)
		if ix.Unique == 1 && len(cols) == 1 {
			uniqueCols[cols[0]] = true
		}
		var def sql.NullString
		_ = s.DB.GetContext(ctx, &def, `SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?`, ix.Name)
		definition := def.String
		if definition == "" {
			definition = fmt.Sprintf("%s index on (%s)", ix.Origin, strings.Join(cols, ", "))
		}
		schema.Indexes = append(schema.Indexes, types.IndexSchema{
			Name: ix.Name, Definition: definition, IsUnique: ix.Unique == 1, IsPrimary: ix.Origin == "pk",
		})
		if def.String != "" {
			schema.DDL += "\n" + def.String + ";"
		}
	}

	for _, col := range info {
		column := types.ColumnSchema{
			Name:         col.Name,
			DataType:     col.Type,
			IsNullable:   col.NotNull == 0 && col.PK == 0,
			DefaultValue: col.DefaultVal.String,
			IsPrimaryKey: col.PK > 0,
			IsUnique:     uniqueCols[col.Name],
		}
		if fk, ok := fkByColumn[col.Name]; ok {
			column.ForeignTable = fk.Table
			column.ForeignColumn = s.fkTarget(ctx, fk)
			column.ForeignConstraint = fmt.Sprintf("fk_%d_%d", fk.ID, fk.Seq)
		}
		schema.Columns = append(schema.Columns, column)
	}

	graph, err := s.GetSchemaGraph(ctx)
	if err != nil {
		return schema, err
	}
	for _, r := range graph.Relations {
		if r.ToTable == table {
			schema.References = append(schema.References, types.Reference{Table: r.FromTable, Column: r.FromColumn, RefColumn: r.ToColumn, Constraint: r.Name})
		}
	}
	return schema, nil
}

func (s *SqliteAdapter) GetSchemaGraph(ctx context.Context) (types.SchemaGraph, error) {
	g := types.SchemaGraph{Tables: []types.GraphTable{}, Relations: []types.Relation{}}
	tables, err := s.ListTables(ctx)
	if err != nil {
		return g, err
	}
	for _, t := range tables {
		info, err := getTableInfo(ctx, s.DB, t.Name)
		if err != nil {
			continue
		}
		fks, _ := getForeignKeys(ctx, s.DB, t.Name)
		fkCols := map[string]bool{}
		for _, fk := range fks {
			fkCols[fk.From] = true
			g.Relations = append(g.Relations, types.Relation{
				Name:       fmt.Sprintf("%s_%s_fk%d", t.Name, fk.From, fk.ID),
				FromTable:  t.Name,
				FromColumn: fk.From,
				ToTable:    fk.Table,
				ToColumn:   s.fkTarget(ctx, fk),
			})
		}
		gt := types.GraphTable{Name: t.Name, Kind: t.Kind, Rows: t.Rows}
		for _, c := range info {
			gt.Columns = append(gt.Columns, types.GraphColumn{
				Name: c.Name, Type: c.Type, PK: c.PK > 0, FK: fkCols[c.Name], Nullable: c.NotNull == 0 && c.PK == 0,
			})
		}
		g.Tables = append(g.Tables, gt)
	}
	return g, nil
}

func buildWhereClauseFromFilters(filters []types.Filters, colTypes map[string]string) (string, []any, error) {
	var b strings.Builder
	args := []any{}

	for idx, f := range filters {
		join, err := types.NormalizeJoin(idx, f.Join)
		if err != nil {
			return "", nil, err
		}
		colType, ok := colTypes[f.Col]
		if !ok {
			return "", nil, fmt.Errorf("column %q not found in table", f.Col)
		}
		col := quoteIdentifier(f.Col)

		var clause string
		switch f.Op {
		case "in":
			var ph []string
			for _, raw := range strings.Split(f.Value, ",") {
				value := strings.TrimSpace(raw)
				if value == "" {
					continue
				}
				converted, err := convertToType(value, colType)
				if err != nil {
					return "", nil, fmt.Errorf("failed to convert value for column %s: %w", f.Col, err)
				}
				args = append(args, converted)
				ph = append(ph, "?")
			}
			if len(ph) == 0 {
				return "", nil, fmt.Errorf("IN filter for column %s has no values", f.Col)
			}
			clause = col + ` IN (` + strings.Join(ph, ", ") + `)`
		case "contains":
			clause = col + ` LIKE '%' || ? || '%'`
			args = append(args, f.Value)
		case "starts":
			clause = col + ` LIKE ? || '%'`
			args = append(args, f.Value)
		case "ends":
			clause = col + ` LIKE '%' || ?`
			args = append(args, f.Value)
		case "is_null":
			clause = col + ` IS NULL`
		case "not_null":
			clause = col + ` IS NOT NULL`
		default:
			op, err := convertOpToSQL(f.Op)
			if err != nil {
				return "", nil, err
			}
			converted, err := convertToType(f.Value, colType)
			if err != nil {
				return "", nil, fmt.Errorf("failed to convert value for column %s: %w", f.Col, err)
			}
			clause = col + ` ` + op + ` ?`
			args = append(args, converted)
		}
		b.WriteString(" " + join + " " + clause)
	}

	return b.String(), args, nil
}

func convertToType(strVal, dbType string) (any, error) {
	t := strings.ToUpper(strings.TrimSpace(dbType))
	switch {
	case strings.Contains(t, "INT"):
		return strconv.ParseInt(strings.TrimSpace(strVal), 10, 64)
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB"):
		return strconv.ParseFloat(strings.TrimSpace(strVal), 64)
	case strings.Contains(t, "BOOL"):
		return strconv.ParseBool(strings.TrimSpace(strVal))
	default:
		return strVal, nil
	}
}

func convertOpToSQL(op string) (string, error) {
	switch op {
	case "equals":
		return "=", nil
	case "not_equals":
		return "IS NOT", nil
	case "lt":
		return "<", nil
	case "lte":
		return "<=", nil
	case "gt":
		return ">", nil
	case "gte":
		return ">=", nil
	default:
		return "", fmt.Errorf("unsupported operator: %s", op)
	}
}
