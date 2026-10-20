package manager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Oussamabh242/vision/handlers/shared"
	pg_adapter "github.com/Oussamabh242/vision/internal/databases/adapters/postgres"
	sqlite_adapter "github.com/Oussamabh242/vision/internal/databases/adapters/sqlite"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/Oussamabh242/vision/internal/store"
)

var (
	ErrNotFound       = errors.New("connection not found")
	ErrNotImplemented = errors.New("this database engine is not supported yet")
)

// graphTTL is how long a schema graph is reused before re-reading the catalog.
const graphTTL = 2 * time.Minute

type entry struct {
	ready chan struct{} // closed once port/err are set
	port  ports.DatabasePort
	err   error
}

type cachedGraph struct {
	graph types.SchemaGraph
	at    time.Time
}

// Manager owns one connection pool per saved connection. It is safe for
// concurrent use: concurrent first requests for a slug share a single dial.
type Manager struct {
	Logger *slog.Logger
	Store  *store.Store

	mu     sync.Mutex
	conns  map[string]*entry
	graphs map[string]cachedGraph
}

func NewManager(logger *slog.Logger, st *store.Store) *Manager {
	return &Manager{
		Logger: logger,
		Store:  st,
		conns:  map[string]*entry{},
		graphs: map[string]cachedGraph{},
	}
}

func (m *Manager) TestConn(ctx context.Context, db shared.DatabaseConn) error {
	connData := db.ToConnectionParams()
	switch db.DbType {
	case shared.Postgres:
		return (&pg_adapter.PostgresAdapter{}).TestConnection(ctx, connData)
	case shared.Sqlite:
		return (&sqlite_adapter.SqliteAdapter{}).TestConnection(ctx, connData)
	}
	return ErrNotImplemented
}

func (m *Manager) open(ctx context.Context, db shared.DatabaseConn) (ports.DatabasePort, error) {
	data := db.ToConnectionParams()
	switch db.DbType {
	case shared.Postgres:
		return (&pg_adapter.PostgresAdapter{}).Connect(ctx, data)
	case shared.Sqlite:
		return (&sqlite_adapter.SqliteAdapter{}).Connect(ctx, data)
	}
	return nil, ErrNotImplemented
}

// Get returns the pool for slug, dialing it on first use, plus the saved
// connection settings.
func (m *Manager) Get(ctx context.Context, slug string) (ports.DatabasePort, shared.DatabaseConn, error) {
	conn, err := m.Store.GetConnection(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return nil, conn, ErrNotFound
	}
	if err != nil {
		return nil, conn, err
	}

	m.mu.Lock()
	e, ok := m.conns[slug]
	if !ok {
		e = &entry{ready: make(chan struct{})}
		m.conns[slug] = e
		m.mu.Unlock()

		// Dial outside the lock, detached from the request so one cancelled
		// request doesn't fail everyone waiting on this dial.
		dctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		e.port, e.err = m.open(dctx, conn)
		cancel()
		close(e.ready)
		if e.err != nil {
			m.Logger.Error("connect failed", "slug", slug, "err", e.err)
			m.mu.Lock()
			if m.conns[slug] == e {
				delete(m.conns, slug)
			}
			m.mu.Unlock()
		}
	} else {
		m.mu.Unlock()
	}

	select {
	case <-e.ready:
	case <-ctx.Done():
		return nil, conn, ctx.Err()
	}
	if e.err != nil {
		return nil, conn, fmt.Errorf("could not connect to %s: %w", conn.ConnectionName, e.err)
	}
	return e.port, conn, nil
}

// Drop closes and forgets the pool for slug (after an edit or delete).
func (m *Manager) Drop(slug string) {
	m.mu.Lock()
	e, ok := m.conns[slug]
	delete(m.conns, slug)
	delete(m.graphs, slug)
	m.mu.Unlock()
	if ok {
		go func() {
			<-e.ready
			if e.port != nil {
				_ = e.port.Close()
			}
		}()
	}
}

// CloseAll closes every pool; called on shutdown.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	conns := m.conns
	m.conns = map[string]*entry{}
	m.mu.Unlock()
	for slug, e := range conns {
		select {
		case <-e.ready:
			if e.port != nil {
				if err := e.port.Close(); err != nil {
					m.Logger.Error("close pool", "slug", slug, "err", err)
				}
			}
		default:
		}
	}
}

// Connected reports whether a pool is open for slug, without dialing.
func (m *Manager) Connected(slug string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.conns[slug]
	if !ok {
		return false
	}
	select {
	case <-e.ready:
		return e.err == nil
	default:
		return false
	}
}

// SchemaGraph returns the cached schema graph for slug, re-reading it when
// stale or when refresh is set.
func (m *Manager) SchemaGraph(ctx context.Context, slug string, refresh bool) (types.SchemaGraph, error) {
	m.mu.Lock()
	c, ok := m.graphs[slug]
	m.mu.Unlock()
	if ok && !refresh && time.Since(c.at) < graphTTL {
		return c.graph, nil
	}
	port, _, err := m.Get(ctx, slug)
	if err != nil {
		return types.SchemaGraph{}, err
	}
	g, err := port.GetSchemaGraph(ctx)
	if err != nil {
		return g, err
	}
	m.mu.Lock()
	m.graphs[slug] = cachedGraph{graph: g, at: time.Now()}
	m.mu.Unlock()
	return g, nil
}

// InvalidateSchema drops the cached graph, e.g. after DDL ran.
func (m *Manager) InvalidateSchema(slug string) {
	m.mu.Lock()
	delete(m.graphs, slug)
	m.mu.Unlock()
}
