package ports

import (
	"context"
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
	// ListTables(ctx context.Context) []string
}
