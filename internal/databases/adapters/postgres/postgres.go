package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/adapters/common"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/sqlguard"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"

	_ "github.com/lib/pq"
)

type PostgresAdapter struct {
	DB *sqlx.DB
}

// DSN builds a connection URL, escaping user and password properly.
func DSN(params ports.ConnectionParams) string {
	sslmode := strings.TrimSpace(params.SSLMode)
	if sslmode == "" {
		sslmode = "prefer"
	}
	host := params.Host
	if host == "" {
		host = "localhost"
	}
	port := params.Port
	if port <= 0 {
		port = 5432
	}
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(params.User, params.Password),
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   "/" + params.Database,
	}
	q := url.Values{}
	// lib/pq has no "prefer": try TLS-less only when asked; "prefer" maps to
	// disable for localhost and require elsewhere, which matches managed hosts.
	if sslmode == "prefer" {
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			sslmode = "disable"
		} else {
			sslmode = "require"
		}
	}
	q.Set("sslmode", sslmode)
	q.Set("connect_timeout", "5")
	q.Set("application_name", "vision")
	u.RawQuery = q.Encode()
	return u.String()
}

func open(ctx context.Context, params ports.ConnectionParams) (*sqlx.DB, error) {
	db, err := sqlx.Open("postgres", DSN(params))
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (p *PostgresAdapter) TestConnection(ctx context.Context, params ports.ConnectionParams) error {
	db, err := open(ctx, params)
	if err != nil {
		return err
	}
	return db.Close()
}

func (p *PostgresAdapter) Connect(ctx context.Context, params ports.ConnectionParams) (ports.DatabasePort, error) {
	db, err := open(ctx, params)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return &PostgresAdapter{DB: db}, nil
}

func (p *PostgresAdapter) Dialect() string { return "postgres" }

func (p *PostgresAdapter) Close() error { return p.DB.Close() }

func (p *PostgresAdapter) Ping(ctx context.Context) error { return p.DB.PingContext(ctx) }

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (p *PostgresAdapter) Execute(ctx context.Context, query string, opts types.ExecOptions) (types.ResultSet, error) {
	return common.Run(ctx, p.DB, query, opts, func(readOnly bool) *sql.TxOptions {
		return &sql.TxOptions{ReadOnly: readOnly}
	}, nil)
}

func (p *PostgresAdapter) Explain(ctx context.Context, query string, analyze bool) (string, error) {
	query = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	info := sqlguard.Classify(query)
	if info.Statements != 1 {
		return "", fmt.Errorf("explain needs exactly one statement")
	}
	if strings.EqualFold(info.First, "EXPLAIN") {
		return "", fmt.Errorf("remove the EXPLAIN keyword, Vision adds it for you")
	}
	opts := "FORMAT JSON, VERBOSE"
	if analyze {
		opts = "ANALYZE, BUFFERS, FORMAT JSON, VERBOSE"
	}
	// ANALYZE executes the statement: keep it inside a transaction that is
	// read-only for reads and rolled back for writes.
	tx, err := p.DB.BeginTxx(ctx, &sql.TxOptions{ReadOnly: analyze && !info.IsWrite()})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var plan string
	if err := tx.QueryRowContext(ctx, "EXPLAIN ("+opts+") "+query).Scan(&plan); err != nil {
		return "", err
	}
	return plan, nil
}

func (p *PostgresAdapter) CancelBackend(ctx context.Context, pid int64) error {
	var ok bool
	if err := p.DB.QueryRowContext(ctx, `SELECT pg_cancel_backend($1)`, pid).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("backend %d was not cancelled", pid)
	}
	return nil
}

func (p *PostgresAdapter) Browse(ctx context.Context, table string, f types.TableFilter) (types.ResultSet, error) {
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return types.ResultSet{}, err
	}
	where, args, err := buildWhere(f.Filters, colTypes)
	if err != nil {
		return types.ResultSet{}, err
	}

	q := `SELECT * FROM ` + quoteIdentifier(table) + where
	if s := strings.TrimSpace(f.Sort); s != "" {
		if _, ok := colTypes[s]; !ok {
			return types.ResultSet{}, fmt.Errorf("unknown sort column %q", s)
		}
		q += ` ORDER BY ` + quoteIdentifier(s) + ` ` + types.NormalizeDir(f.Dir) + ` NULLS LAST`
	} else if pks, _ := p.GetPrimaryKeyColumns(ctx, table); len(pks) > 0 {
		quoted := make([]string, len(pks))
		for i, c := range pks {
			quoted[i] = quoteIdentifier(c)
		}
		q += ` ORDER BY ` + strings.Join(quoted, ", ")
	}

	take := f.Take
	if take <= 0 {
		take = 50
	}
	skip := max(f.Skip, 0)
	args = append(args, take, skip)
	q += fmt.Sprintf(` LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	return common.QueryRows(ctx, p.DB, q, args, 0)
}

func (p *PostgresAdapter) CountRows(ctx context.Context, table string, filters []types.Filters) (int64, error) {
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return 0, err
	}
	where, args, err := buildWhere(filters, colTypes)
	if err != nil {
		return 0, err
	}
	var n int64
	err = p.DB.GetContext(ctx, &n, `SELECT COUNT(*) FROM `+quoteIdentifier(table)+where, args...)
	return n, err
}

// buildWhere turns grid filters into a WHERE clause with $n placeholders.
// Values are bound as untyped text so Postgres casts them to the column type.
func buildWhere(filters []types.Filters, colTypes map[string]string) (string, []any, error) {
	var b strings.Builder
	args := []any{}
	next := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	for i, f := range filters {
		join, err := types.NormalizeJoin(i, f.Join)
		if err != nil {
			return "", nil, err
		}
		colType, ok := colTypes[f.Col]
		if !ok {
			return "", nil, fmt.Errorf("column %q not found in table", f.Col)
		}
		col := quoteIdentifier(f.Col)
		textCol := col + "::text"
		// json has no equality operator; compare it as text.
		if strings.Contains(colType, "json") {
			col = textCol
		}

		var clause string
		switch f.Op {
		case "equals":
			clause = col + " = " + next(f.Value)
		case "not_equals":
			clause = col + " IS DISTINCT FROM " + next(f.Value)
		case "contains":
			clause = textCol + " ILIKE '%' || " + next(f.Value) + " || '%'"
		case "starts":
			clause = textCol + " ILIKE " + next(f.Value) + " || '%'"
		case "ends":
			clause = textCol + " ILIKE '%' || " + next(f.Value)
		case "lt", "lte", "gt", "gte":
			ops := map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">="}
			clause = col + " " + ops[f.Op] + " " + next(f.Value)
		case "in":
			var ph []string
			for _, raw := range strings.Split(f.Value, ",") {
				if v := strings.TrimSpace(raw); v != "" {
					ph = append(ph, next(v))
				}
			}
			if len(ph) == 0 {
				return "", nil, fmt.Errorf("IN filter for column %q has no values", f.Col)
			}
			clause = col + " IN (" + strings.Join(ph, ", ") + ")"
		case "is_null":
			clause = col + " IS NULL"
		case "not_null":
			clause = col + " IS NOT NULL"
		default:
			return "", nil, fmt.Errorf("unsupported operator: %s", f.Op)
		}
		b.WriteString(" " + join + " " + clause)
	}
	return b.String(), args, nil
}

func (p *PostgresAdapter) CreateRow(ctx context.Context, table string, fields []types.FieldValue) error {
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return err
	}
	cols, vals := common.FieldsToInsert(fields)
	if err := common.CheckColumns(colTypes, cols, table); err != nil {
		return err
	}
	q := `INSERT INTO ` + quoteIdentifier(table)
	if len(cols) == 0 {
		q += ` DEFAULT VALUES`
	} else {
		quoted := make([]string, len(cols))
		ph := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = quoteIdentifier(c)
			ph[i] = fmt.Sprintf("$%d", i+1)
		}
		q += ` (` + strings.Join(quoted, ", ") + `) VALUES (` + strings.Join(ph, ", ") + `)`
	}
	_, err = p.DB.ExecContext(ctx, q, vals...)
	return err
}

func (p *PostgresAdapter) UpdateRow(ctx context.Context, table string, fields []types.FieldValue, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return err
	}
	args := []any{}
	var set []string
	for _, f := range fields {
		if f.Kind == "default" {
			continue
		}
		if err := common.CheckColumns(colTypes, []string{f.Column}, table); err != nil {
			return err
		}
		args = append(args, common.FieldValueArg(f))
		set = append(set, fmt.Sprintf("%s = $%d", quoteIdentifier(f.Column), len(args)))
	}
	if len(set) == 0 {
		return fmt.Errorf("nothing to update")
	}
	where, wargs, err := identityWhere(identity, colTypes, table, len(args))
	if err != nil {
		return err
	}
	args = append(args, wargs...)
	res, err := p.DB.ExecContext(ctx, `UPDATE `+quoteIdentifier(table)+` SET `+strings.Join(set, ", ")+where, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("no rows updated: the row may have changed or been deleted")
	}
	return nil
}

func (p *PostgresAdapter) DeleteRow(ctx context.Context, table string, identity types.RowIdentity) error {
	if len(identity.Columns) == 0 || len(identity.Columns) != len(identity.Values) {
		return fmt.Errorf("primary key identity is required")
	}
	colTypes, err := p.columnTypes(ctx, table)
	if err != nil {
		return err
	}
	where, args, err := identityWhere(identity, colTypes, table, 0)
	if err != nil {
		return err
	}
	res, err := p.DB.ExecContext(ctx, `DELETE FROM `+quoteIdentifier(table)+where, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("no rows deleted")
	}
	return nil
}

func identityWhere(identity types.RowIdentity, colTypes map[string]string, table string, offset int) (string, []any, error) {
	if err := common.CheckColumns(colTypes, identity.Columns, table); err != nil {
		return "", nil, err
	}
	parts := make([]string, len(identity.Columns))
	args := make([]any, len(identity.Columns))
	for i, c := range identity.Columns {
		parts[i] = fmt.Sprintf("%s = $%d", quoteIdentifier(c), offset+i+1)
		args[i] = identity.Values[i]
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}
