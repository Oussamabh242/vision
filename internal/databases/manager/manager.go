package manager

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Oussamabh242/vision/handlers/shared"
	pg_adapter "github.com/Oussamabh242/vision/internal/databases/adapters/postgres"
	sqlite_adapter "github.com/Oussamabh242/vision/internal/databases/adapters/sqlite"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/Oussamabh242/vision/internal/datasource"
	"github.com/jmoiron/sqlx"
)

var (
	ConnectionUnHealthy = errors.New("Connection UnHealthy")
	CouldNotConnectToDb = errors.New("Could not connect to database")
)

type Manager struct {
	Logger      *slog.Logger
	connections map[string]ports.DatabasePort
	DB          *sqlx.DB
}

func NewManager(logger *slog.Logger, db *sqlx.DB) *Manager {
	mp := map[string]ports.DatabasePort{}
	return &Manager{
		connections: mp,
		Logger:      logger,
		DB:          db,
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
		pg := pg_adapter.PostgresAdapter{}
		return pg.TestConnection(context.Background(), connData)
	case shared.Sqlite:
		sqlite := sqlite_adapter.SqliteAdapter{}
		return sqlite.TestConnection(context.Background(), connData)
	}
	return errors.New("Not Implemented")
}

func (m *Manager) MakeConnection(db_type shared.DatabaseType, data ports.ConnectionParams) (ports.DatabasePort, error) {
	switch db_type {
	case shared.Postgres:
		pg := pg_adapter.PostgresAdapter{}
		return pg.Connect(context.Background(), data)
	case shared.Sqlite:
		sqlite := sqlite_adapter.SqliteAdapter{}
		return sqlite.Connect(context.Background(), data)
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

func (m *Manager) GetConnectionOrConnect(slug string) (ports.DatabasePort, error) {
	db, ok := m.connections[slug]
	if ok {
		return db, nil
	}

	conn, err := datasource.GetConnectionByIdQuery(m.DB, slug)

	if err != nil {
		return nil, errors.New("Connection not found")
	}

	err = m.Connect(conn)

	if err != nil {
		return nil, err
	}

	db, _ = m.connections[slug]
	return db, nil
}

func (m *Manager) ListTables(slug string) ([]types.TableItem, error) {
	// conn, ok := m.connections[slug]
	// if !ok {
	// 	return nil, errors.New("Connection not found")
	// }
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, err
	}

	return conn.ListTables(context.Background())
}

func (m *Manager) GetTableColumnsByTableName(slug string, tableName string) ([]string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, err
	}

	return conn.GetTableColumnsByTableName(context.Background(), tableName)
}

func (m *Manager) GetTableSchema(slug string, tableName string) (types.TableSchema, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return types.TableSchema{}, err
	}

	return conn.GetTableSchema(tableName)
}

func (m *Manager) GetRowsForTable(slug string, tableName string, queryParams types.QueryParams) ([][]string, []string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, nil, err
	}

	return conn.GetRowsForTable(tableName, queryParams)
}

func (m *Manager) GetRowsColsFromQuery(slug string, query string) ([][]string, []string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, nil, err
	}

	return conn.GetRowsColsFromQuery(query)
}

func (m *Manager) GetTableJsonSchema(slug string, tableName string) (string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return "", err
	}

	return conn.GetTableJsonSchema(tableName)
}

func (m *Manager) SearchTables(slug string, query string) ([]string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, err
	}

	return conn.SearchTables(query)
}

func (m *Manager) GetSampleData(slug string, tableName string) (string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return "", err
	}

	return conn.GetSampleData(tableName)
}

func (m *Manager) GetPrimaryKeyColumns(slug string, tableName string) ([]string, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, err
	}

	return conn.GetPrimaryKeyColumns(tableName)
}

func (m *Manager) CreateRow(slug string, tableName string, cols []string, data []string) error {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return err
	}

	return conn.CreateRow(tableName, cols, data)
}

func (m *Manager) UpdateRow(slug string, tableName string, cols []string, data []string, identity types.RowIdentity) error {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return err
	}

	return conn.UpdateRow(tableName, cols, data, identity)
}

func (m *Manager) DeleteRow(slug string, tableName string, identity types.RowIdentity) error {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return err
	}

	return conn.DeleteRow(tableName, identity)
}

func (m *Manager) GetRowsForTableByFilters(slug string, tableName string, filters types.TableFilter) ([][]string, []string, int, error) {
	conn, err := m.GetConnectionOrConnect(slug)
	if err != nil {
		return nil, nil, 0, err
	}

	return conn.GetRowsForTableByFilters(tableName, filters)
}
