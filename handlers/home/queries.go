package home

import (
	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/jmoiron/sqlx"
)

var insertConnectionQuery = `
INSERT INTO database_connections (
	connection_name,
	connectoin_slug,
	db_type,
	host,
	port,
	username,
	password,
	db_name
) VALUES (
	?,
	?,
	?,
	?,
	?,
	?,
	?,
	?	
);
`

func insertConnection(conn shared.DatabaseConn, db *sqlx.DB) error {
	slug := shared.GenerateSlug(conn.ConnectionName)
	_, err := db.Exec(insertConnectionQuery,
		conn.ConnectionName,
		slug,
		conn.DbType,
		conn.Host,
		conn.Port,
		conn.Username,
		conn.Password,
		conn.DbName,
	)

	return err

}

var getAllConnectionsQuery = `
SELECT 
	connection_name,
	connectoin_slug,
	db_type,
	host,
	port,
	username,
	password,
	db_name
FROM database_connections;
`

func getAllConnections(db *sqlx.DB) ([]shared.DatabaseConn, error) {
	var connections []shared.DatabaseConn
	err := db.Select(&connections, getAllConnectionsQuery)
	return connections, err
}
