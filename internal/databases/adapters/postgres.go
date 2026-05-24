package adapters

import (
	"context"
	"fmt"

	"github.com/Oussamabh242/vision/internal/databases/ports"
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
