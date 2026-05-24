package adapters

import (
	"context"
	"fmt"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"
)

var postgresListTablesQuery = `
SELECT table_name
FROM information_schema.tables
WHERE table_schema = 'public'
ORDER BY table_name;
`

func PostgresListTables(ctx context.Context, db sqlx.DB) ([]types.TableItem, error) {
	var tables []types.TableItem
	err := db.SelectContext(ctx, &tables, postgresListTablesQuery)
	return tables, err
}

var postgresGetTableRowCountByTableName = `
SELECT COUNT(*) AS row_count
FROM "%s";
`

func PostgresGetTableRowCountByTableName(ctx context.Context, db sqlx.DB, tableName string) (int, error) {
	var rowCount int
	query := fmt.Sprintf(postgresGetTableRowCountByTableName, tableName)
	err := db.GetContext(ctx, &rowCount, query)
	return rowCount, err
}

var postgresGetTableColumnsByTableName = `
SELECT column_name
FROM information_schema.columns
WHERE table_name = '%s'
ORDER BY ordinal_position;
`

func PostgresGetTableColumnsByTableName(ctx context.Context, db sqlx.DB, tableName string) ([]string, error) {
	var columns []string
	query := fmt.Sprintf(postgresGetTableColumnsByTableName, tableName)
	err := db.SelectContext(ctx, &columns, query)
	return columns, err
}

var postgresGetRowsForTable = `
SELECT *
FROM "%s"
ORDER BY "%s" %s 
LIMIT %d
OFFSET %d;
`

func PostgresGetRowsForTable(ctx context.Context, db sqlx.DB, tableName string, queryParams types.QueryParams) ([][]string, error) {
	offset := (queryParams.Page - 1) * queryParams.Size
	query := fmt.Sprintf(postgresGetRowsForTable, tableName, queryParams.Sort, queryParams.Dir, queryParams.Size, offset)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	colCount := len(columns)
	var result [][]string
	for rows.Next() {
		values := make([]any, colCount)
		for i := range values {
			var v any
			values[i] = &v
		}
		if err := rows.Scan(values...); err != nil {
			return nil, err
		}

		row := make([]string, colCount)

		for i, val := range values {
			v := *(val.(*any))
			if v == nil {
				row[i] = "NULL"
			} else {
				row[i] = strigify(v)
			}
		}
		result = append(result, row)

	}

	return result, err
}

func strigify(val any) string {
	if val == nil {
		return "NULL"
	}
	if s, ok := val.(string); ok {
		return s
	}

	if b, ok := val.([]byte); ok {
		return string(b)
	}

	if b, ok := val.([]rune); ok {
		return string(b)
	}

	if b, ok := val.(time.Time); ok {
		return b.Format(time.RFC3339)
	}

	return fmt.Sprintf("%v", val)
}
