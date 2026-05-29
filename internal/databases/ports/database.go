package ports

import (
	"context"

	"github.com/Oussamabh242/vision/internal/databases/types"
)

type ConnectionParams struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
}

type DatabasePort interface {
	TestConnection(ctx context.Context, params ConnectionParams) error
	Connect(ctx context.Context, params ConnectionParams) (DatabasePort, error)
	ListTables(ctx context.Context) ([]types.TableItem, error)
	GetTableColumnsByTableName(ctx context.Context, tableName string) ([]string, error)
	GetTableSchema(table string) (types.TableSchema, error)
	GetRowsForTable(table string, queryParmas types.QueryParams) ([][]string, []string, error)
	GetRowsColsFromQuery(query string) ([][]string, []string, error)
	GetTableJsonSchema(tableName string) (string, error)
	SearchTables(query string) ([]string, error)
	GetSampleData(table string) (string, error)
	GetPrimaryKeyColumns(table string) ([]string, error)
	CreateRow(table string, cols []string, data []string) error
	UpdateRow(table string, cols []string, data []string, identity types.RowIdentity) error
	DeleteRow(table string, identity types.RowIdentity) error
	GetRowsForTableByFilters(table string, filters types.TableFilter) ([][]string, []string, int, error)
}
