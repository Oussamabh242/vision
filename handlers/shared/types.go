package shared

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/ports"
)

type DatabaseType int

// The numeric values are stored in the app database: append, never reorder.
const (
	Postgres DatabaseType = iota
	MySql
	Sqlite
)

func (t DatabaseType) String() string {
	switch t {
	case Postgres:
		return "PostgreSQL"
	case MySql:
		return "MySQL"
	case Sqlite:
		return "SQLite"
	}
	return "Unknown"
}

// Key is the stable lower-case engine name used in forms and CSS.
func (t DatabaseType) Key() string {
	switch t {
	case Postgres:
		return "postgresql"
	case MySql:
		return "mysql"
	case Sqlite:
		return "sqlite"
	}
	return "unknown"
}

// Environments a connection can be tagged with. Production opens read-only by default.
var Environments = []string{"local", "development", "staging", "production"}

type DatabaseConn struct {
	ConnectionName string       `db:"connection_name" json:"connectionName"`
	Slug           string       `db:"connection_slug" json:"-"`
	DbType         DatabaseType `db:"db_type" json:"dbType"`
	Host           string       `db:"host" json:"host"`
	Port           int          `db:"port" json:"port"`
	Username       string       `db:"username" json:"username"`
	Password       string       `db:"password" json:"-"`
	DbName         string       `db:"db_name" json:"dbName"`
	SSLMode        string       `db:"ssl_mode" json:"sslMode"`
	Env            string       `db:"env" json:"env"`
	ReadOnly       bool         `db:"read_only" json:"readOnly"`
	Color          string       `db:"color" json:"color"`
}

func (c DatabaseConn) IsProduction() bool { return c.Env == "production" }

// Target is a short human description of where the connection points.
func (c DatabaseConn) Target() string {
	if c.DbType == Sqlite {
		return c.DbName
	}
	return fmt.Sprintf("%s@%s:%d/%s", c.Username, c.Host, c.Port, c.DbName)
}

func FromFormData(form url.Values) (DatabaseConn, error) {
	dbconn := DatabaseConn{}

	databaseType := strToDatabseType(form.Get("db_type"))
	port := strings.TrimSpace(form.Get("port"))
	portI := 0
	if databaseType != Sqlite {
		if port == "" {
			port = "5432"
		}
		parsed, err := strconv.Atoi(port)
		if err != nil || parsed <= 0 || parsed >= 65535 {
			return dbconn, fmt.Errorf("port must be a number between 1 and 65534")
		}
		portI = parsed
	} else {
		portI = 1
	}

	dbconn.ConnectionName = strings.TrimSpace(form.Get("name"))
	if dbconn.ConnectionName == "" {
		return dbconn, fmt.Errorf("connection name is required")
	}
	dbconn.DbType = databaseType
	dbconn.Host = strings.TrimSpace(form.Get("host"))
	dbconn.Username = strings.TrimSpace(form.Get("username"))
	dbconn.Password = form.Get("password")
	dbconn.DbName = strings.TrimSpace(form.Get("dbname"))
	dbconn.Port = portI
	dbconn.SSLMode = strings.TrimSpace(form.Get("ssl_mode"))
	dbconn.Env = strings.TrimSpace(form.Get("env"))
	if dbconn.Env == "" {
		dbconn.Env = "local"
	}
	dbconn.ReadOnly = form.Get("read_only") == "on" || form.Get("read_only") == "true"
	dbconn.Color = strings.TrimSpace(form.Get("color"))
	if dbconn.DbName == "" {
		return dbconn, fmt.Errorf("database name is required")
	}
	return dbconn, nil
}

func strToDatabseType(s string) DatabaseType {
	switch s {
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
		SSLMode:  dbConn.SSLMode,
	}
}
