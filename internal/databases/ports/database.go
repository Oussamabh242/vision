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
	// SSLMode is passed to Postgres (disable, require, verify-full, ...).
	SSLMode string
}

// DatabasePort is what every engine adapter implements. Every method takes the
// request context so cancelling a request cancels the query on the server.
type DatabasePort interface {
	Dialect() string
	Close() error
	Ping(ctx context.Context) error

	ListTables(ctx context.Context) ([]types.TableItem, error)
	CountRows(ctx context.Context, table string, filters []types.Filters) (int64, error)
	GetTableSchema(ctx context.Context, table string) (types.TableSchema, error)
	GetSchemaGraph(ctx context.Context) (types.SchemaGraph, error)
	GetPrimaryKeyColumns(ctx context.Context, table string) ([]string, error)
	Stats(ctx context.Context) (types.Stats, error)
	ProfileColumn(ctx context.Context, table, column string, filters []types.Filters) (types.ColumnProfile, error)
	Health(ctx context.Context) (types.Health, error)

	Browse(ctx context.Context, table string, filter types.TableFilter) (types.ResultSet, error)
	Execute(ctx context.Context, query string, opts types.ExecOptions) (types.ResultSet, error)
	Explain(ctx context.Context, query string, analyze bool) (string, error)
	CancelBackend(ctx context.Context, pid int64) error

	CreateRow(ctx context.Context, table string, fields []types.FieldValue) error
	UpdateRow(ctx context.Context, table string, fields []types.FieldValue, identity types.RowIdentity) error
	DeleteRow(ctx context.Context, table string, identity types.RowIdentity) error
}
