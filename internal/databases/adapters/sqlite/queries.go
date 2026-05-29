package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
	ID       int    `db:"id"`
	Seq      int    `db:"seq"`
	Table    string `db:"table"`
	From     string `db:"from"`
	To       string `db:"to"`
	OnUpdate string `db:"on_update"`
	OnDelete string `db:"on_delete"`
	Match    string `db:"match"`
}

func listTables(ctx context.Context, db *sqlx.DB) ([]types.TableItem, error) {
	query := `
		SELECT name AS table_name
		FROM sqlite_master
		WHERE type = 'table'
			AND name NOT LIKE 'sqlite_%'
		ORDER BY name;
	`

	var tables []types.TableItem
	if err := db.SelectContext(ctx, &tables, query); err != nil {
		return nil, err
	}

	for i := range tables {
		count, err := getTableRowCount(ctx, db, tables[i].Name)
		if err != nil {
			return nil, err
		}
		tables[i].Rows = count
	}

	return tables, nil
}

func getTableRowCount(ctx context.Context, db *sqlx.DB, table string) (int, error) {
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s;`, quoteIdentifier(table))
	return count, db.GetContext(ctx, &count, query)
}

func getTableInfo(ctx context.Context, db *sqlx.DB, table string) ([]tableInfoRow, error) {
	var rows []tableInfoRow
	query := fmt.Sprintf(`PRAGMA table_info(%s);`, quoteIdentifier(table))
	err := db.SelectContext(ctx, &rows, query)
	return rows, err
}

func getForeignKeys(ctx context.Context, db *sqlx.DB, table string) ([]foreignKeyRow, error) {
	var rows []foreignKeyRow
	query := fmt.Sprintf(`PRAGMA foreign_key_list(%s);`, quoteIdentifier(table))
	err := db.SelectContext(ctx, &rows, query)
	return rows, err
}

func getTableColumns(ctx context.Context, db *sqlx.DB, table string) ([]string, error) {
	info, err := getTableInfo(ctx, db, table)
	if err != nil {
		return nil, err
	}

	columns := make([]string, 0, len(info))
	for _, col := range info {
		columns = append(columns, col.Name)
	}
	return columns, nil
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

func getPrimaryKeyColumns(ctx context.Context, db *sqlx.DB, table string) ([]string, error) {
	info, err := getTableInfo(ctx, db, table)
	if err != nil {
		return nil, err
	}

	pkByPosition := map[int]string{}
	maxPosition := 0
	for _, col := range info {
		if col.PK > 0 {
			pkByPosition[col.PK] = col.Name
			if col.PK > maxPosition {
				maxPosition = col.PK
			}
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

func getTableSchema(ctx context.Context, db *sqlx.DB, table string) (types.TableSchema, error) {
	info, err := getTableInfo(ctx, db, table)
	if err != nil {
		return types.TableSchema{}, err
	}

	fks, err := getForeignKeys(ctx, db, table)
	if err != nil {
		return types.TableSchema{}, err
	}

	fkByColumn := map[string]foreignKeyRow{}
	for _, fk := range fks {
		fkByColumn[fk.From] = fk
	}

	columns := make([]types.ColumnSchema, 0, len(info))
	for _, col := range info {
		defaultValue := ""
		if col.DefaultVal.Valid {
			defaultValue = col.DefaultVal.String
		}

		column := types.ColumnSchema{
			Name:         col.Name,
			DataType:     col.Type,
			IsNullable:   col.NotNull == 0 && col.PK == 0,
			DefaultValue: defaultValue,
			IsPrimaryKey: col.PK > 0,
		}

		if fk, ok := fkByColumn[col.Name]; ok {
			column.ForeignTable = fk.Table
			column.ForeignColumn = fk.To
			column.ForeignConstraint = fmt.Sprintf("fk_%d_%d", fk.ID, fk.Seq)
		}

		columns = append(columns, column)
	}

	return types.TableSchema{TableName: table, Columns: columns}, nil
}

func getRowsForTable(ctx context.Context, db *sqlx.DB, table string, qp types.QueryParams) ([][]string, []string, error) {
	if qp.Page < 1 {
		qp.Page = 1
	}
	if qp.Size <= 0 {
		qp.Size = 25
	}

	query := fmt.Sprintf(`SELECT * FROM %s`, quoteIdentifier(table))
	if strings.TrimSpace(qp.Sort) != "" {
		query += fmt.Sprintf(` ORDER BY %s`, quoteIdentifier(qp.Sort))
		if strings.EqualFold(qp.Dir, "desc") {
			query += ` DESC`
		} else {
			query += ` ASC`
		}
	} else {
		query += ` ORDER BY 1`
	}

	offset := (qp.Page - 1) * qp.Size
	query += ` LIMIT ? OFFSET ?`
	return getRowsColumnsFromQueryString(ctx, db, query, []any{qp.Size, offset})
}

func getRowsColumnsFromQueryString(ctx context.Context, db *sqlx.DB, query string, args []any) ([][]string, []string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}

	colCount := len(columns)
	result := [][]string{}
	for rows.Next() {
		values := make([]any, colCount)
		for i := range values {
			var v any
			values[i] = &v
		}

		if err := rows.Scan(values...); err != nil {
			return nil, nil, err
		}

		row := make([]string, colCount)
		for i, val := range values {
			row[i] = stringify(*(val.(*any)))
		}
		result = append(result, row)
	}

	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	return result, columns, nil
}

func searchTables(ctx context.Context, db *sqlx.DB, query string) ([]string, error) {
	sqlQuery := `
		SELECT name
		FROM sqlite_master
		WHERE type = 'table'
			AND name NOT LIKE 'sqlite_%'
			AND name LIKE '%' || ? || '%'
		ORDER BY name
		LIMIT 10;
	`

	var tables []string
	err := db.SelectContext(ctx, &tables, sqlQuery, query)
	return tables, err
}

func getSampleData(ctx context.Context, db *sqlx.DB, table string) (string, error) {
	query := fmt.Sprintf(`SELECT * FROM %s LIMIT 3;`, quoteIdentifier(table))
	rows, cols, err := getRowsColumnsFromQueryString(ctx, db, query, nil)
	if err != nil {
		return "", err
	}

	items := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		item := map[string]string{}
		for i, col := range cols {
			item[col] = row[i]
		}
		items = append(items, item)
	}

	data, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func getTableJSONSchema(ctx context.Context, db *sqlx.DB, table string) (string, error) {
	schema, err := getTableSchema(ctx, db, table)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(schema)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func buildWhereClauseFromFilters(filters []types.Filters, colTypes map[string]string) (string, []any, error) {
	whereClauses := []string{}
	args := []any{}

	for idx, f := range filters {
		join := strings.ToUpper(strings.TrimSpace(f.Join))
		if idx == 0 || join == "" || join == "WHERE" {
			join = "WHERE"
		} else if join != "AND" && join != "OR" {
			return "", nil, fmt.Errorf("unsupported filter join: %s", f.Join)
		}

		colType, ok := colTypes[f.Col]
		if !ok {
			return "", nil, fmt.Errorf("column %s not found in table", f.Col)
		}

		if f.Op == "in" {
			values := strings.Split(f.Value, ",")
			placeholders := []string{}
			for _, raw := range values {
				value := strings.TrimSpace(raw)
				if value == "" {
					continue
				}
				converted, err := convertToType(value, colType)
				if err != nil {
					return "", nil, fmt.Errorf("failed to convert value for column %s: %w", f.Col, err)
				}
				args = append(args, converted)
				placeholders = append(placeholders, "?")
			}
			if len(placeholders) == 0 {
				return "", nil, fmt.Errorf("IN filter for column %s has no values", f.Col)
			}
			whereClauses = append(whereClauses, fmt.Sprintf(` %s %s IN (%s)`, join, quoteIdentifier(f.Col), strings.Join(placeholders, ", ")))
			continue
		}

		op, err := convertOpToSQL(f.Op)
		if err != nil {
			return "", nil, err
		}

		if op == "LIKE" {
			whereClauses = append(whereClauses, fmt.Sprintf(` %s %s LIKE '%%' || ? || '%%'`, join, quoteIdentifier(f.Col)))
			args = append(args, f.Value)
			continue
		}

		converted, err := convertToType(f.Value, colType)
		if err != nil {
			return "", nil, fmt.Errorf("failed to convert value for column %s: %w", f.Col, err)
		}
		whereClauses = append(whereClauses, fmt.Sprintf(` %s %s %s ?`, join, quoteIdentifier(f.Col), op))
		args = append(args, converted)
	}

	return strings.Join(whereClauses, " "), args, nil
}
