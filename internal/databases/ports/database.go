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
	GetRowsForTable(table string, queryParmas types.QueryParams) ([][]string, error)
}
