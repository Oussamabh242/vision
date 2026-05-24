package adapters

import (
	"context"
	"fmt"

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
	db.Close()
	return err
}
func (p *PostgresAdapter) Connect(ctx context.Context, params ports.ConnectionParams) (ports.DatabasePort, error) {
	dsn := fmt.Sprintf("user=%s password=%s dbname=%s sslmode=disable host=%s port=%d", params.User, params.Password, params.Database, params.Host, params.Port)
	db, err := sqlx.Connect("postgres", dsn)
	p.DB = db
	return p, err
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

func (p *PostgresAdapter) GetRowsForTable(table string, queryParmas types.QueryParams) ([][]string, error) {
	return PostgresGetRowsForTable(context.Background(), *p.DB, table, queryParmas)
}
