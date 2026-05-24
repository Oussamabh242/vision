package tables

import (
	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/jmoiron/sqlx"
)

var GetConnectionById = `
	SELECT connection_name,
	connectoin_slug,
	db_type,
	host,
	port,
	username,
	password,
	db_name from database_connections where connectoin_slug = ?;
`

func GetConnectionByIdQuery(db *sqlx.DB, slug string) (shared.DatabaseConn, error) {
	var conn shared.DatabaseConn
	err := db.Get(&conn, GetConnectionById, slug)
	if err != nil {
		return shared.DatabaseConn{}, err
	}
	return conn, nil
}
