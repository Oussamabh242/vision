package sqlite

import (
	"context"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"

	_ "github.com/mattn/go-sqlite3"
)

type SqliteAdapter struct {
	DB *sqlx.DB
}

func (s *SqliteAdapter) TestConnection(ctx context.Context, params ports.ConnectionParams) error {
	path := strings.TrimSpace(params.Database)
	if path == "" {
		return fmt.Errorf("sqlite database file path is required")
	}

	db, err := sqlx.ConnectContext(ctx, "sqlite3", path)
	if err != nil {
		return err
	}
	defer db.Close()

	_, err = db.ExecContext(ctx, `PRAGMA foreign_keys=ON;`)
	return err
}

func (s *SqliteAdapter) Connect(ctx context.Context, params ports.ConnectionParams) (ports.DatabasePort, error) {
	path := strings.TrimSpace(params.Database)
	if path == "" {
		return nil, fmt.Errorf("sqlite database file path is required")
	}

	db, err := sqlx.ConnectContext(ctx, "sqlite3", path)
	if err != nil {
		return nil, err
	}

	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys=ON;`); err != nil {
		_ = db.Close()
		return nil, err
	}

	s.DB = db
	return s, nil
}

func (s *SqliteAdapter) ListTables(ctx context.Context) ([]types.TableItem, error) {
	return listTables(ctx, s.DB)
}

func (s *SqliteAdapter) GetTableColumnsByTableName(ctx context.Context, tableName string) ([]string, error) {
	return getTableColumns(ctx, s.DB, tableName)
}

func (s *SqliteAdapter) GetTableSchema(table string) (types.TableSchema, error) {
	return getTableSchema(context.Background(), s.DB, table)
}

func (s *SqliteAdapter) GetRowsForTable(table string, queryParams types.QueryParams) ([][]string, []string, error) {
	return getRowsForTable(context.Background(), s.DB, table, queryParams)
}

func (s *SqliteAdapter) GetRowsColsFromQuery(query string) ([][]string, []string, error) {
	return getRowsColumnsFromQueryString(context.Background(), s.DB, query, nil)
}

func (s *SqliteAdapter) GetTableJsonSchema(tableName string) (string, error) {
	return getTableJSONSchema(context.Background(), s.DB, tableName)
}

func (s *SqliteAdapter) SearchTables(query string) ([]string, error) {
	return searchTables(context.Background(), s.DB, query)
}

func (s *SqliteAdapter) GetSampleData(table string) (string, error) {
	return getSampleData(context.Background(), s.DB, table)
}

func (s *SqliteAdapter) GetPrimaryKeyColumns(table string) ([]string, error) {
	return getPrimaryKeyColumns(context.Background(), s.DB, table)
}

func (s *SqliteAdapter) CreateRow(table string, cols []string, data []string) error {
	if len(cols) != len(data) {
		return fmt.Errorf("columns and values length mismatch")
	}

	colTypes, err := getColumnTypes(context.Background(), s.DB, table)
	if err != nil {
		return err
	}

	values := make([]any, 0, len(data))
	quotedCols := make([]string, 0, len(cols))
	placeholders := make([]string, 0, len(cols))
	for i, col := range cols {
		dbType, ok := colTypes[col]
		if !ok {
			return fmt.Errorf("column %s not found in table %s", col, table)
		}

		value, err := convertFormValue(data[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert value for column %s: %w", col, err)
		}

		values = append(values, value)
		quotedCols = append(quotedCols, quoteIdentifier(col))
		placeholders = append(placeholders, "?")
	}

	query := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s);`, quoteIdentifier(table), strings.Join(quotedCols, ", "), strings.Join(placeholders, ", "))
	_, err = s.DB.Exec(query, values...)
	return err
}

func (s *SqliteAdapter) UpdateRow(table string, cols []string, data []string, identity types.RowIdentity) error {
	if len(cols) != len(data) {
		return fmt.Errorf("columns and values length mismatch")
	}
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}

	colTypes, err := getColumnTypes(context.Background(), s.DB, table)
	if err != nil {
		return err
	}

	args := []any{}
	setParts := []string{}
	for i, col := range cols {
		dbType, ok := colTypes[col]
		if !ok {
			return fmt.Errorf("column %s not found in table %s", col, table)
		}

		value, err := convertFormValue(data[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert value for column %s: %w", col, err)
		}

		args = append(args, value)
		setParts = append(setParts, fmt.Sprintf(`%s = ?`, quoteIdentifier(col)))
	}

	whereParts := []string{}
	for i, col := range identity.Columns {
		dbType, ok := colTypes[col]
		if !ok {
			return fmt.Errorf("primary key column %s not found in table %s", col, table)
		}

		value, err := convertToType(identity.Values[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert primary key value for column %s: %w", col, err)
		}

		args = append(args, value)
		whereParts = append(whereParts, fmt.Sprintf(`%s = ?`, quoteIdentifier(col)))
	}

	query := fmt.Sprintf(`UPDATE %s SET %s WHERE %s;`, quoteIdentifier(table), strings.Join(setParts, ", "), strings.Join(whereParts, " AND "))
	res, err := s.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return fmt.Errorf("no rows updated")
	}
	return nil
}

func (s *SqliteAdapter) DeleteRow(table string, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}

	colTypes, err := getColumnTypes(context.Background(), s.DB, table)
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

		value, err := convertToType(identity.Values[i], dbType)
		if err != nil {
			return fmt.Errorf("failed to convert primary key value for column %s: %w", col, err)
		}

		args = append(args, value)
		whereParts = append(whereParts, fmt.Sprintf(`%s = ?`, quoteIdentifier(col)))
	}

	query := fmt.Sprintf(`DELETE FROM %s WHERE %s;`, quoteIdentifier(table), strings.Join(whereParts, " AND "))
	res, err := s.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return fmt.Errorf("no rows deleted")
	}
	return nil
}

func (s *SqliteAdapter) GetRowsForTableByFilters(table string, filters types.TableFilter) ([][]string, []string, int, error) {
	colTypes, err := getColumnTypes(context.Background(), s.DB, table)
	if err != nil {
		return nil, nil, 0, err
	}

	where, args, err := buildWhereClauseFromFilters(filters.Filters, colTypes)
	if err != nil {
		return nil, nil, 0, err
	}

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s;`, quoteIdentifier(table), where)
	count := 0
	if err := s.DB.Get(&count, countQuery, args...); err != nil {
		return nil, nil, 0, err
	}

	query := fmt.Sprintf(`SELECT * FROM %s%s`, quoteIdentifier(table), where)
	if strings.TrimSpace(filters.Sort) != "" {
		query += fmt.Sprintf(` ORDER BY %s`, quoteIdentifier(filters.Sort))
		if strings.EqualFold(filters.Dir, "desc") {
			query += ` DESC`
		} else {
			query += ` ASC`
		}
	}

	if filters.Take <= 0 {
		filters.Take = 25
	}
	if filters.Skip < 0 {
		filters.Skip = 0
	}
	query += ` LIMIT ? OFFSET ?`
	queryArgs := append(append([]any{}, args...), filters.Take, filters.Skip)

	rows, cols, err := getRowsColumnsFromQueryString(context.Background(), s.DB, query, queryArgs)
	if err != nil {
		return nil, nil, 0, err
	}

	return rows, cols, count, nil
}
