// Package common holds the result-scanning and execution logic shared by the
// database/sql based adapters.
package common

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/sqlguard"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/jmoiron/sqlx"
)

// DefaultMaxRows caps how many rows an ad-hoc query returns to the browser.
const DefaultMaxRows = 1000

// Querier is satisfied by *sqlx.DB, *sqlx.Tx and *sqlx.Conn.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// QueryRows runs a row-returning statement and scans at most maxRows rows.
// When the cap is hit the query is cancelled instead of draining the rest.
func QueryRows(ctx context.Context, q Querier, query string, args []any, maxRows int) (types.ResultSet, error) {
	start := time.Now()
	qctx, cancel := context.WithCancel(ctx)
	defer cancel()

	rows, err := q.QueryContext(qctx, query, args...)
	if err != nil {
		return types.ResultSet{}, err
	}
	rs, err := Scan(rows, maxRows, cancel)
	rs.Duration = time.Since(start)
	return rs, err
}

// Scan reads rows into a ResultSet. cancel, when not nil, is called as soon as
// maxRows is exceeded so the server stops producing rows.
func Scan(rows *sql.Rows, maxRows int, cancel context.CancelFunc) (types.ResultSet, error) {
	defer rows.Close()
	rs := types.ResultSet{HasRows: true}

	cols, err := rows.Columns()
	if err != nil {
		return rs, err
	}
	rs.Columns = cols
	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return rs, err
	}
	rs.ColumnTypes = make([]string, len(colTypes))
	for i, ct := range colTypes {
		rs.ColumnTypes[i] = strings.ToUpper(ct.DatabaseTypeName())
	}

	rs.Rows = [][]types.Cell{}
	for rows.Next() {
		if maxRows > 0 && len(rs.Rows) >= maxRows {
			rs.Truncated = true
			if cancel != nil {
				cancel()
			}
			return rs, nil
		}
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return rs, err
		}
		row := make([]types.Cell, len(cols))
		for i, v := range values {
			row[i] = FormatCell(v, rs.ColumnTypes[i])
		}
		rs.Rows = append(rs.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return rs, err
	}
	return rs, nil
}

// FormatCell renders a scanned value as text in a form the database accepts
// back as input, so values round-trip through the row editor.
func FormatCell(v any, dbType string) types.Cell {
	if v == nil {
		return types.Cell{Null: true}
	}
	switch t := v.(type) {
	case string:
		return types.Cell{V: t}
	case []byte:
		if dbType == "BYTEA" || dbType == "BLOB" {
			if len(t) > 256 {
				return types.Cell{V: fmt.Sprintf(`\x%s… (%d bytes)`, hex.EncodeToString(t[:256]), len(t))}
			}
			return types.Cell{V: `\x` + hex.EncodeToString(t)}
		}
		return types.Cell{V: string(t)}
	case time.Time:
		switch dbType {
		case "DATE":
			return types.Cell{V: t.Format("2006-01-02")}
		case "TIME", "TIMETZ":
			return types.Cell{V: t.Format("15:04:05.999999")}
		case "TIMESTAMP", "DATETIME":
			return types.Cell{V: t.Format("2006-01-02 15:04:05.999999")}
		}
		return types.Cell{V: t.Format("2006-01-02 15:04:05.999999-07:00")}
	case bool:
		if t {
			return types.Cell{V: "true"}
		}
		return types.Cell{V: "false"}
	}
	return types.Cell{V: fmt.Sprintf("%v", v)}
}

// Run executes an ad-hoc statement with the given options. readOnly opens the
// engine-specific read-only scope on a dedicated connection and returns a
// function that restores it.
func Run(
	ctx context.Context,
	db *sqlx.DB,
	query string,
	opts types.ExecOptions,
	txOpts func(readOnly bool) *sql.TxOptions,
	enterReadOnly func(ctx context.Context, conn *sqlx.Conn) (func(), error),
) (types.ResultSet, error) {
	info := sqlguard.Classify(query)
	maxRows := opts.MaxRows
	if maxRows == 0 {
		maxRows = DefaultMaxRows
	}

	if opts.DryRun || (opts.ReadOnly && enterReadOnly == nil) {
		tx, err := db.BeginTxx(ctx, txOpts(opts.ReadOnly))
		if err != nil {
			return types.ResultSet{}, err
		}
		defer tx.Rollback()
		rs, err := runOn(ctx, tx, query, info, maxRows)
		if err != nil {
			return rs, err
		}
		if !opts.DryRun {
			return rs, tx.Commit()
		}
		return rs, nil
	}

	if opts.ReadOnly {
		conn, err := db.Connx(ctx)
		if err != nil {
			return types.ResultSet{}, err
		}
		defer conn.Close()
		restore, err := enterReadOnly(ctx, conn)
		if err != nil {
			return types.ResultSet{}, err
		}
		defer restore()
		return runOn(ctx, conn, query, info, maxRows)
	}

	return runOn(ctx, db, query, info, maxRows)
}

func runOn(ctx context.Context, q Querier, query string, info sqlguard.Info, maxRows int) (types.ResultSet, error) {
	if info.ReturnsRows || info.Statements == 0 {
		return QueryRows(ctx, q, query, nil, maxRows)
	}
	start := time.Now()
	res, err := q.ExecContext(ctx, query)
	if err != nil {
		return types.ResultSet{}, err
	}
	rs := types.ResultSet{Duration: time.Since(start)}
	if n, err := res.RowsAffected(); err == nil {
		rs.RowsAffected = n
	}
	return rs, nil
}

// FieldsToInsert splits editor fields into column list and bind values,
// skipping "default" fields so the database fills them in.
func FieldsToInsert(fields []types.FieldValue) (cols []string, vals []any) {
	for _, f := range fields {
		switch f.Kind {
		case "default":
			continue
		case "null":
			cols = append(cols, f.Column)
			vals = append(vals, nil)
		default:
			cols = append(cols, f.Column)
			vals = append(vals, f.Value)
		}
	}
	return cols, vals
}

// FieldValueArg is the bind value for an update field.
func FieldValueArg(f types.FieldValue) any {
	if f.Kind == "null" {
		return nil
	}
	return f.Value
}

// CheckColumns makes sure every column exists in the table.
func CheckColumns(known map[string]string, cols []string, table string) error {
	for _, c := range cols {
		if _, ok := known[c]; !ok {
			return fmt.Errorf("column %q not found in table %q", c, table)
		}
	}
	return nil
}

// ColumnKind buckets a database type name into number, time, text, json, bool or other.
func ColumnKind(dbType string) string {
	t := strings.ToLower(dbType)
	switch {
	case strings.HasSuffix(t, "[]"):
		return "other"
	case strings.Contains(t, "json"):
		return "json"
	case strings.Contains(t, "bool"):
		return "bool"
	case strings.Contains(t, "int") || strings.Contains(t, "numeric") || strings.Contains(t, "decimal") ||
		strings.Contains(t, "real") || strings.Contains(t, "double") || strings.Contains(t, "float") || strings.Contains(t, "money"):
		return "number"
	case strings.Contains(t, "time") || strings.Contains(t, "date"):
		return "time"
	case strings.Contains(t, "char") || strings.Contains(t, "text") || strings.Contains(t, "uuid") || t == "":
		return "text"
	}
	// enums and other user types sort and compare like text.
	return "text"
}

// Buckets builds equal-width histogram buckets between lo and hi. fill is
// called with an add(bucket, count) function; buckets are numbered 1..bins.
func Buckets(lo, hi float64, bins int, isTime bool, fill func(add func(int, int64))) []types.Bucket {
	out := make([]types.Bucket, bins)
	width := (hi - lo) / float64(bins)
	for i := range out {
		from := lo + float64(i)*width
		out[i] = types.Bucket{From: from, To: from + width}
		if isTime {
			out[i].Label = time.Unix(int64(from), 0).UTC().Format("2006-01-02")
		} else {
			out[i].Label = strconv.FormatFloat(from, 'g', 4, 64)
		}
	}
	fill(func(b int, n int64) {
		if b >= 1 && b <= bins {
			out[b-1].Count += n
		}
	})
	return out
}
