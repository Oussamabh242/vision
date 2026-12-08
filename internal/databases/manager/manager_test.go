package manager

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/Oussamabh242/vision/internal/datasource"
	"github.com/Oussamabh242/vision/internal/store"
	"github.com/jmoiron/sqlx"
)

func TestConcurrentFirstUseSharesOnePool(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	target := filepath.Join(dir, "target.db")
	tdb := sqlx.MustConnect("sqlite3", target)
	tdb.MustExec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`)
	_ = tdb.Close()

	st := store.New(datasource.NewSQLiteDB(filepath.Join(dir, "app.db"), logger))
	conn, err := st.CreateConnection(context.Background(), shared.DatabaseConn{
		ConnectionName: "Target DB", DbType: shared.Sqlite, DbName: target, Port: 1, Env: "local",
	})
	if err != nil {
		t.Fatal(err)
	}

	m := NewManager(logger, st)
	defer m.CloseAll()

	const n = 32
	ports := make([]any, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, _, err := m.Get(context.Background(), conn.Slug)
			if err != nil {
				t.Error(err)
				return
			}
			ports[i] = p
		}(i)
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if ports[i] != ports[0] {
			t.Fatalf("goroutine %d got a different pool", i)
		}
	}

	m.Drop(conn.Slug)
	if m.Connected(conn.Slug) {
		t.Fatal("pool should be gone after Drop")
	}
	if _, _, err := m.Get(context.Background(), "missing"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
