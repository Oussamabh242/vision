package adapters

import (
	"context"
	"database/sql"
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

func PostgresGetColumnsFromQueryRows(ctx context.Context, db sqlx.DB, rows *sql.Rows) ([]string, error) {
	return rows.Columns()
}

var postgresGetRowsForTable = `
SELECT *
FROM "%s"
ORDER BY %s %s 
LIMIT %d
OFFSET %d;
`

// returns rows, columns, error
func PostgresGetRowsForTable(ctx context.Context, db sqlx.DB, tableName string, queryParams types.QueryParams) ([][]string, []string, error) {
	offset := (queryParams.Page - 1) * queryParams.Size
	if queryParams.Sort == "" {
		queryParams.Sort = "1"
	} else {
		queryParams.Sort = fmt.Sprintf(`"%s"`, queryParams.Sort)
	}

	query := fmt.Sprintf(postgresGetRowsForTable, tableName, queryParams.Sort, queryParams.Dir, queryParams.Size, offset)
	return GetRowsColumnsFromQueryString(ctx, db, query, nil)
}

func GetRowsColumnsFromQueryString(ctx context.Context, db sqlx.DB, query string, args []any) ([][]string, []string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()

	if err != nil {
		return nil, nil, err
	}

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, err
	}

	result2 := make(map[string]string)
	for _, ct := range colTypes {
		result2[ct.Name()] = ct.DatabaseTypeName()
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
			return nil, nil, err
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

	return result, columns, err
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

func GetTableJsonSchema(ctx context.Context, db *sqlx.DB, tableName string) (string, error) {
	var schema string
	err := db.QueryRow(tableSchema, tableName).Scan(&schema)
	return schema, err
}

func SearchTables(ctx context.Context, db *sqlx.DB, query string) ([]string, error) {
	var tables []string

	sqlQuery := `
        SELECT table_name
        FROM information_schema.tables 
        WHERE table_schema = 'public'
        AND (
            table_name ILIKE '%' || $1 || '%'
            OR EXISTS (
                SELECT 1 FROM information_schema.columns c
                WHERE c.table_name = tables.table_name
                AND c.table_schema = 'public'
                AND c.column_name ILIKE '%' || $1 || '%'
            )
        )
        ORDER BY table_name
        LIMIT 10;
    `

	err := db.SelectContext(ctx, &tables, sqlQuery, query)
	if err != nil {
		return nil, fmt.Errorf("failed to search tables: %w", err)
	}

	return tables, nil
}

func GetSampleData(ctx context.Context, db *sqlx.DB, table string) (string, error) {
	var sampleData string

	// First, create the function if it doesn't exist
	createFunc := `
        CREATE OR REPLACE FUNCTION get_sample_rows(table_name text)
        RETURNS jsonb AS $$
        DECLARE
            result jsonb;
        BEGIN
            EXECUTE format('
                SELECT COALESCE(jsonb_agg(row_to_json(t)), ''[]''::jsonb)
                FROM (SELECT * FROM %I LIMIT 3) t
            ', table_name) INTO result;
            RETURN result;
        END;
        $$ LANGUAGE plpgsql;
    `

	_, err := db.ExecContext(ctx, createFunc)
	if err != nil {
		return "", fmt.Errorf("failed to create function: %w", err)
	}

	// Then call the function
	query := `SELECT get_sample_rows($1::text)`
	err = db.QueryRowContext(ctx, query, table).Scan(&sampleData)
	if err != nil {
		return "", fmt.Errorf("failed to get sample data: %w", err)
	}

	return sampleData, nil
}

func GetTableSchema(ctx context.Context, db *sqlx.DB, tableName string) (types.TableSchema, error) {
	query := `
		WITH primary_keys AS (
			SELECT kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
				ON tc.constraint_name = kcu.constraint_name
				AND tc.table_schema = kcu.table_schema
				AND tc.table_name = kcu.table_name
			WHERE tc.constraint_type = 'PRIMARY KEY'
				AND tc.table_schema = 'public'
				AND tc.table_name = $1
		), unique_columns AS (
			SELECT kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
				ON tc.constraint_name = kcu.constraint_name
				AND tc.table_schema = kcu.table_schema
				AND tc.table_name = kcu.table_name
			WHERE tc.constraint_type = 'UNIQUE'
				AND tc.table_schema = 'public'
				AND tc.table_name = $1
		), foreign_keys AS (
			SELECT
				kcu.column_name,
				ccu.table_name AS foreign_table,
				ccu.column_name AS foreign_column,
				tc.constraint_name AS foreign_constraint
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
				ON tc.constraint_name = kcu.constraint_name
				AND tc.table_schema = kcu.table_schema
				AND tc.table_name = kcu.table_name
			JOIN information_schema.constraint_column_usage ccu
				ON ccu.constraint_name = tc.constraint_name
				AND ccu.table_schema = tc.table_schema
			WHERE tc.constraint_type = 'FOREIGN KEY'
				AND tc.table_schema = 'public'
				AND tc.table_name = $1
		)
		SELECT
			c.column_name,
			c.data_type,
			(c.is_nullable = 'YES') AS is_nullable,
			COALESCE(c.column_default, '') AS column_default,
			(pk.column_name IS NOT NULL) AS is_primary_key,
			(uc.column_name IS NOT NULL) AS is_unique,
			COALESCE(fk.foreign_table, '') AS foreign_table,
			COALESCE(fk.foreign_column, '') AS foreign_column,
			COALESCE(fk.foreign_constraint, '') AS foreign_constraint
		FROM information_schema.columns c
		LEFT JOIN primary_keys pk ON pk.column_name = c.column_name
		LEFT JOIN unique_columns uc ON uc.column_name = c.column_name
		LEFT JOIN foreign_keys fk ON fk.column_name = c.column_name
		WHERE c.table_schema = 'public'
			AND c.table_name = $1
		ORDER BY c.ordinal_position;
	`

	var columns []types.ColumnSchema
	if err := db.SelectContext(ctx, &columns, query, tableName); err != nil {
		return types.TableSchema{}, err
	}

	return types.TableSchema{
		TableName: tableName,
		Columns:   columns,
	}, nil
}

func GetPrimaryKeyColumns(ctx context.Context, db *sqlx.DB, tableName string) ([]string, error) {
	query := `
		SELECT kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
			AND tc.table_name = kcu.table_name
		WHERE tc.constraint_type = 'PRIMARY KEY'
			AND tc.table_schema = 'public'
			AND tc.table_name = $1
		ORDER BY kcu.ordinal_position;
	`

	var columns []string
	err := db.SelectContext(ctx, &columns, query, tableName)
	return columns, err
}

func GetDBColumnTypes(ctx context.Context, db *sqlx.DB, tableName string) (map[string]string, error) {
	colTypes := make(map[string]string)
	query := `
				SELECT *
				FROM "%s"
				LIMIT 0;
				`
	rows, err := db.QueryContext(ctx, fmt.Sprintf(query, tableName))
	if err != nil {
		return nil, fmt.Errorf("failed to get column types: %w", err)
	}
	defer rows.Close()

	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, fmt.Errorf("failed to get column types: %w", err)
	}

	for _, ct := range columnTypes {
		colTypes[ct.Name()] = ct.DatabaseTypeName()
	}

	return colTypes, nil

}
