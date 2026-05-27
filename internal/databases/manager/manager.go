package manager

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/Oussamabh242/vision/internal/databases/adapters"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
)

var (
	ConnectionUnHealthy = errors.New("Connection UnHealthy")
	CouldNotConnectToDb = errors.New("Could not connect to database")
)

type Manager struct {
	Logger      *slog.Logger
	connections map[string]ports.DatabasePort
}

func NewManager(logger *slog.Logger) *Manager {
	mp := map[string]ports.DatabasePort{}
	return &Manager{
		connections: mp,
		Logger:      logger,
	}
}

func (m *Manager) RegisterConn(slug string, adapter ports.DatabasePort) {
	m.connections[slug] = adapter
}

func (m *Manager) TestConn(db shared.DatabaseConn) error {
	m.Logger.Info("[MANAGER] Testing connection ", "db", db.ConnectionName)
	connData := db.ToConnectionParams()
	switch db.DbType {
	case shared.Postgres:
		pg := adapters.PostgresAdapter{}
		return pg.TestConnection(context.Background(), connData)
	}
	return errors.New("Not Implemented")
}

func (m *Manager) MakeConnection(db_type shared.DatabaseType, data ports.ConnectionParams) (ports.DatabasePort, error) {
	switch db_type {
	case shared.Postgres:
		pg := adapters.PostgresAdapter{}
		return pg.Connect(context.Background(), data)
	}
	return nil, errors.New("Not Implemented")
}

func (m *Manager) Connect(db shared.DatabaseConn) error {

	connData := db.ToConnectionParams()
	err := m.TestConn(db)
	if err != nil {
		return ConnectionUnHealthy
	}

	dbAdapter, err := m.MakeConnection(db.DbType, connData)

	if err != nil {
		return CouldNotConnectToDb
	}
	m.RegisterConn(db.Slug, dbAdapter)

	return nil
}

func (m *Manager) ListTables(slug string) ([]types.TableItem, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return nil, errors.New("Connection not found")
	}

	return conn.ListTables(context.Background())
}

func (m *Manager) GetTableColumnsByTableName(slug string, tableName string) ([]string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return nil, errors.New("Connection not found")
	}

	return conn.GetTableColumnsByTableName(context.Background(), tableName)
}

func (m *Manager) GetRowsForTable(slug string, tableName string, queryParams types.QueryParams) ([][]string, []string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return nil, nil, errors.New("Connection not found")
	}

	return conn.GetRowsForTable(tableName, queryParams)
}

func (m *Manager) GetRowsColsFromQuery(slug string, query string) ([][]string, []string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return nil, nil, errors.New("Connection not found")
	}

	return conn.GetRowsColsFromQuery(query)
}

func (m *Manager) GetTableJsonSchema(slug string, tableName string) (string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return "", errors.New("Connection not found")
	}

	return conn.GetTableJsonSchema(tableName)
}

func (m *Manager) SearchTables(slug string, query string) ([]string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return nil, errors.New("Connection not found")
	}

	return conn.SearchTables(query)
}

func (m *Manager) GetSampleData(slug string, tableName string) (string, error) {
	conn, ok := m.connections[slug]
	if !ok {
		return "", errors.New("Connection not found")
	}

	return conn.GetSampleData(tableName)
}
