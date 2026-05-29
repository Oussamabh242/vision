package shared

import (
	"net/url"
	"strconv"

	"github.com/Oussamabh242/vision/internal/databases/ports"
)

type DatabaseType int

const (
	Postgres DatabaseType = iota
	MySql
	Sqlite
)

type DatabaseConn struct {
	ConnectionName string       `db:"connection_name" json:"connectionName"`
	Slug           string       `db:"connection_slug" json:"-"`
	DbType         DatabaseType `db:"db_type" json:"dbType"`
	Host           string       `db:"host" json:"host"`
	Port           int          `db:"port" json:"port"`
	Username       string       `db:"username" json:"username"`
	Password       string       `db:"password" json:"password"`
	DbName         string       `db:"db_name" json:"dbName"`
}

func FromFormData(form url.Values) (DatabaseConn, error) {
	dbconn := DatabaseConn{}

	connectionName := form.Get("name")
	dbtype := form.Get("db_type")
	host := form.Get("host")
	port := form.Get("port")
	username := form.Get("username")
	pass := form.Get("password")
	dbname := form.Get("dbname")

	databaseType := strToDatabseType(dbtype)
	port_i := 1
	if databaseType != Sqlite || port != "" {
		parsedPort, err := strconv.Atoi(port)
		if err != nil {
			return dbconn, err
		}
		port_i = parsedPort
		if databaseType == Sqlite && port_i <= 0 {
			port_i = 1
		}
	}

	dbconn.ConnectionName = connectionName
	dbconn.DbType = databaseType
	dbconn.Host = host
	dbconn.Username = username
	dbconn.Password = pass
	dbconn.DbName = dbname
	dbconn.Port = port_i

	return dbconn, nil

}

func strToDatabseType(s string) DatabaseType {
	switch s {
	case "postgresql":
		return Postgres

	case "mysql":
		return MySql

	case "sqlite":
		return Sqlite

	default:
		return Postgres

	}
}

func (dbConn DatabaseConn) ToConnectionParams() ports.ConnectionParams {

	return ports.ConnectionParams{
		Host:     dbConn.Host,
		Port:     dbConn.Port,
		User:     dbConn.Username,
		Password: dbConn.Password,
		Database: dbConn.DbName,
	}
}
