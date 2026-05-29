package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"

	_ "github.com/lib/pq"
)

type PostgresAdapter struct {
	DB *sqlx.DB
}

func (p *PostgresAdapter) TestConnection(ctx context.Context, params ports.ConnectionParams) error {
	dsn := fmt.Sprintf("user=%s password=%s dbname=%s sslmode=disable host=%s port=%d", params.User, params.Password, params.Database, params.Host, params.Port)
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		return err
	}
	db.Close()
	return nil
}
func (p *PostgresAdapter) Connect(ctx context.Context, params ports.ConnectionParams) (ports.DatabasePort, error) {
	dsn := fmt.Sprintf("user=%s password=%s dbname=%s sslmode=disable host=%s port=%d", params.User, params.Password, params.Database, params.Host, params.Port)
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		return nil, err
	}
	p.DB = db
	return p, err
}

func (p *PostgresAdapter) ListTablesFromQueryRow() ([]string, error) {

	return nil, nil
}

func (p *PostgresAdapter) ListTables(ctx context.Context) ([]types.TableItem, error) {
	data, err := PostgresListTables(ctx, *p.DB)
	if err != nil {
		return nil, err
	}
	for t := range data {
		rowCount, err := p.GetTableRowCountByTableName(ctx, data[t].Name)
		if err != nil {
			return nil, err
		}
		data[t].Rows = rowCount
	}
	return data, err
}

func (p *PostgresAdapter) GetTableRowCountByTableName(ctx context.Context, tableName string) (int, error) {
	rowCount, err := PostgresGetTableRowCountByTableName(ctx, *p.DB, tableName)
	return rowCount, err
}

func (p *PostgresAdapter) GetTableColumnsByTableName(ctx context.Context, tableName string) ([]string, error) {
	columns, err := PostgresGetTableColumnsByTableName(ctx, *p.DB, tableName)
	return columns, err
}

func (p *PostgresAdapter) GetTableSchema(table string) (types.TableSchema, error) {
	return GetTableSchema(context.Background(), p.DB, table)
}

func (p *PostgresAdapter) GetRowsForTable(table string, queryParmas types.QueryParams) ([][]string, []string, error) {
	return PostgresGetRowsForTable(context.Background(), *p.DB, table, queryParmas)
}

func (p *PostgresAdapter) GetRowsColsFromQuery(query string) ([][]string, []string, error) {
	return GetRowsColumnsFromQueryString(context.Background(), *p.DB, query, nil)
}

func (p *PostgresAdapter) GetTableJsonSchema(tableName string) (string, error) {
	return GetTableJsonSchema(context.Background(), p.DB, tableName)
}

func (p *PostgresAdapter) SearchTables(query string) ([]string, error) {
	return SearchTables(context.Background(), p.DB, query)
}

func (p *PostgresAdapter) GetSampleData(table string) (string, error) {
	return GetSampleData(context.Background(), p.DB, table)
}

func (p *PostgresAdapter) GetPrimaryKeyColumns(table string) ([]string, error) {
	return GetPrimaryKeyColumns(context.Background(), p.DB, table)
}

func (p *PostgresAdapter) CreateRow(table string, cols []string, data []string) error {
	if len(cols) != len(data) {
		return fmt.Errorf("columns and values length mismatch")
	}

	colTypes, err := GetDBColumnTypes(context.Background(), p.DB, table)
	if err != nil {
		return err
	}

	values := make([]any, len(data))
	placeholders := []string{}
	quotedCols := []string{}
	for i, strVal := range data {
		dbType, ok := colTypes[cols[i]]
		if !ok {
			return fmt.Errorf("column %s not found in table %s", cols[i], table)
		}
		val, err := convertFormValue(strVal, dbType)
		if err != nil {
			return fmt.Errorf("failed to convert value for column %s: %w", cols[i], err)
		}
		values[i] = val
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		quotedCols = append(quotedCols, quoteIdentifier(cols[i]))
	}

	query := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s);`, quoteIdentifier(table), strings.Join(quotedCols, ", "), strings.Join(placeholders, ", "))

	_, err = p.DB.Exec(query, values...)
	return err
}

func (p *PostgresAdapter) UpdateRow(table string, cols []string, data []string, identity types.RowIdentity) error {
	if len(cols) != len(data) {
		return fmt.Errorf("columns and values length mismatch")
	}
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}

	colTypes, err := GetDBColumnTypes(context.Background(), p.DB, table)
	if err != nil {
		return err
	}

	args := []any{}
	setParts := []string{}
	for i, strVal := range data {
		dbType, ok := colTypes[cols[i]]
		if !ok {
			return fmt.Errorf("column %s not found in table %s", cols[i], table)
		}
		val, err := convertFormValue(strVal, dbType)
		if err != nil {
			return fmt.Errorf("failed to convert value for column %s: %w", cols[i], err)
		}
		args = append(args, val)
		setParts = append(setParts, fmt.Sprintf(`%s = $%d`, quoteIdentifier(cols[i]), len(args)))
	}

	whereParts := []string{}
	for i, col := range identity.Columns {
		dbType, ok := colTypes[col]
		if !ok {
			return fmt.Errorf("primary key column %s not found in table %s", col, table)
		}
		val, err := convertToType(identity.Values[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert primary key value for column %s: %w", col, err)
		}
		args = append(args, val)
		whereParts = append(whereParts, fmt.Sprintf(`%s = $%d`, quoteIdentifier(col), len(args)))
	}

	query := fmt.Sprintf(`UPDATE %s SET %s WHERE %s;`, quoteIdentifier(table), strings.Join(setParts, ", "), strings.Join(whereParts, " AND "))
	res, err := p.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return fmt.Errorf("no rows updated")
	}
	return nil
}

func (p *PostgresAdapter) DeleteRow(table string, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}

	colTypes, err := GetDBColumnTypes(context.Background(), p.DB, table)
	if err != nil {
		return err
	}

	args := []any{}
	whereParts := []string{}
	for i, col := range identity.Columns {
		dbType, ok := colTypes[col]
		if !ok {
			return fmt.Errorf("primary key column %s not found in table %s", col, table)
		}
		val, err := convertToType(identity.Values[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert primary key value for column %s: %w", col, err)
		}
		args = append(args, val)
		whereParts = append(whereParts, fmt.Sprintf(`%s = $%d`, quoteIdentifier(col), len(args)))
	}

	query := fmt.Sprintf(`DELETE FROM %s WHERE %s;`, quoteIdentifier(table), strings.Join(whereParts, " AND "))
	res, err := p.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return fmt.Errorf("no rows deleted")
	}
	return nil
}

func (p *PostgresAdapter) GetRowsForTableByFilters(table string, filters types.TableFilter) ([][]string, []string, int, error) {

	q := fmt.Sprintf(`SELECT * FROM "%s"`, table)
	total := fmt.Sprintf(`SELECT COUNT(*) FROM "%s"`, table)
	count := 0

	colTypes, err := GetDBColumnTypes(context.Background(), p.DB, table)
	if err != nil {
		return nil, nil, 0, err
	}

	w, a, err := buildWhereClauseFromFilters(filters.Filters, colTypes)
	if err != nil {
		return nil, nil, 0, err
	}
	q += w
	total += w
	p.DB.Get(&count, total, a...)

	if filters.Sort != "" {
		q += fmt.Sprintf(` ORDER BY "%s"`, filters.Sort)
		if filters.Dir != "" {
			q += fmt.Sprintf(" %s", filters.Dir)
		}
	}

	if filters.Skip > 0 {
		q += fmt.Sprintf(" OFFSET %d", filters.Skip)
	}
	if filters.Take > 0 {
		q += fmt.Sprintf(" LIMIT %d", filters.Take)
	}

	r, c, err := GetRowsColumnsFromQueryString(context.Background(), *p.DB, q, a)

	if err != nil {
		return nil, nil, 0, err
	}

	return r, c, count, nil
}

func buildWhereClauseFromFilters(filters []types.Filters, colTypes map[string]string) (string, []any, error) {
	whereClauses := []string{}
	args := []any{}

	for _, f := range filters {
		colType, ok := colTypes[f.Col]
		if !ok {
			return "", nil, fmt.Errorf("column %s not found in table", f.Col)
		}

		if f.Op == "in" {
			values := strings.Split(f.Value, ",")
			placeholders := make([]string, 0, len(values))

			for _, rawValue := range values {
				value := strings.TrimSpace(rawValue)
				if value == "" {
					continue
				}

				convertedValue, err := convertToType(value, colType)
				if err != nil {
					return "", nil, fmt.Errorf("failed to convert value for column %s: %w", f.Col, err)
				}

				args = append(args, convertedValue)
				placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
			}

			if len(placeholders) == 0 {
				return "", nil, fmt.Errorf("IN filter for column %s has no values", f.Col)
			}

			whereClauses = append(whereClauses, fmt.Sprintf(` %s "%s" IN (%s)`, f.Join, f.Col, strings.Join(placeholders, ", ")))
			continue
		}

		placeholder := fmt.Sprintf("$%d", len(args)+1)
		clause, err := makeClause(f.Join, f.Col, f.Op, placeholder, colType)
		if err != nil {
			return "", nil, err
		}
		whereClauses = append(whereClauses, clause)
		args = append(args, f.Value)
	}

	return strings.Join(whereClauses, " "), args, nil
}
