package tables

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/handlers/web"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
)

// fieldsFromForm reads the row editor's parallel col[]/val[]/kind[] arrays.
func fieldsFromForm(r *http.Request) ([]types.FieldValue, error) {
	cols, vals, kinds := r.Form["col[]"], r.Form["val[]"], r.Form["kind[]"]
	if len(cols) != len(vals) || len(cols) != len(kinds) {
		return nil, fmt.Errorf("malformed row form")
	}
	out := make([]types.FieldValue, len(cols))
	for i := range cols {
		k := kinds[i]
		if k != "null" && k != "default" {
			k = "value"
		}
		out[i] = types.FieldValue{Column: cols[i], Value: vals[i], Kind: k}
	}
	return out, nil
}

func identityFromForm(r *http.Request) types.RowIdentity {
	return types.RowIdentity{Columns: r.Form["pk_col[]"], Values: r.Form["pk_val[]"]}
}

// writablePort parses the form and returns the pool, refusing read-only connections.
func (th *TablesHandler) writablePort(w http.ResponseWriter, r *http.Request) (ports.DatabasePort, bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	port, conn, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return nil, false
	}
	if conn.ReadOnly {
		http.Error(w, "This connection is read-only. Edit the connection to allow writes.", http.StatusForbidden)
		return nil, false
	}
	return port, true
}

func (th *TablesHandler) HandleCreateRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, ok := th.writablePort(w, r)
		if !ok {
			return
		}
		fields, err := fieldsFromForm(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		table := r.PathValue("table")
		if err := port.CreateRow(ctx, table, fields); err != nil {
			th.Logger.Warn("create row failed", "slug", r.PathValue("slug"), "table", table, "err", err)
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		web.Toast(w, "success", "Row inserted into "+table)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (th *TablesHandler) HandleUpdateRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, ok := th.writablePort(w, r)
		if !ok {
			return
		}
		fields, err := fieldsFromForm(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		identity := identityFromForm(r)
		if len(identity.Columns) == 0 {
			http.Error(w, "update is disabled because this table has no primary key", http.StatusBadRequest)
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		table := r.PathValue("table")
		if err := port.UpdateRow(ctx, table, fields, identity); err != nil {
			th.Logger.Warn("update row failed", "slug", r.PathValue("slug"), "table", table, "err", err)
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		web.Toast(w, "success", "Row updated")
		w.WriteHeader(http.StatusNoContent)
	}
}

func (th *TablesHandler) HandleDeleteRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, ok := th.writablePort(w, r)
		if !ok {
			return
		}
		identity := identityFromForm(r)
		if len(identity.Columns) == 0 {
			http.Error(w, "delete is disabled because this table has no primary key", http.StatusBadRequest)
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		table := r.PathValue("table")
		if err := port.DeleteRow(ctx, table, identity); err != nil {
			th.Logger.Warn("delete row failed", "slug", r.PathValue("slug"), "table", table, "err", err)
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		web.Toast(w, "success", "Row deleted")
		w.WriteHeader(http.StatusNoContent)
	}
}

// exportChunk is how many rows each page of an export reads.
const exportChunk = 5000

// HandleExport streams every row matching the grid filters.
func (th *TablesHandler) HandleExport() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, _, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		q := r.URL.Query()
		table := r.PathValue("table")
		filters, err := types.ParseFilters(q["f"])
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		format := q.Get("format")
		ctx := r.Context()

		first, err := port.Browse(ctx, table, types.TableFilter{Take: exportChunk, Sort: q.Get("sort"), Dir: q.Get("dir"), Filters: filters})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		ex := newExporter(w, format, table, first.Columns)
		for skip := 0; ; skip += exportChunk {
			rs := first
			if skip > 0 {
				rs, err = port.Browse(ctx, table, types.TableFilter{Skip: skip, Take: exportChunk, Sort: q.Get("sort"), Dir: q.Get("dir"), Filters: filters})
				if err != nil {
					th.Logger.Error("export aborted", "table", table, "err", err)
					break
				}
			}
			for _, row := range rs.Rows {
				ex.row(row)
			}
			ex.flush()
			if len(rs.Rows) < exportChunk {
				break
			}
		}
		ex.close()
	}
}

type exporter struct {
	w      *bufio.Writer
	hw     http.ResponseWriter
	format string
	table  string
	cols   []string
	csv    *csv.Writer
	n      int
}

func newExporter(w http.ResponseWriter, format, name string, cols []string) *exporter {
	stamp := time.Now().Format("20060102-150405")
	ext := map[string]string{"json": "json", "sql": "sql"}[format]
	ctype := map[string]string{"json": "application/json", "sql": "application/sql"}[format]
	if ext == "" {
		format, ext, ctype = "csv", "csv", "text/csv; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.%s"`, safeFilename(name), stamp, ext))
	ex := &exporter{w: bufio.NewWriterSize(w, 64<<10), hw: w, format: format, table: name, cols: cols}
	switch format {
	case "csv":
		ex.csv = csv.NewWriter(ex.w)
		_ = ex.csv.Write(cols)
	case "json":
		ex.w.WriteString("[")
	}
	return ex
}

func (e *exporter) row(cells []types.Cell) {
	switch e.format {
	case "csv":
		rec := make([]string, len(cells))
		for i, c := range cells {
			if !c.Null {
				rec[i] = c.V
			}
		}
		_ = e.csv.Write(rec)
	case "json":
		obj := make(map[string]any, len(cells))
		for i, c := range cells {
			obj[e.cols[i]] = c.JSONValue()
		}
		b, _ := json.Marshal(obj)
		if e.n > 0 {
			e.w.WriteString(",")
		}
		e.w.WriteString("\n")
		e.w.Write(b)
	case "sql":
		quoted := make([]string, len(e.cols))
		vals := make([]string, len(cells))
		for i, c := range e.cols {
			quoted[i] = `"` + strings.ReplaceAll(c, `"`, `""`) + `"`
		}
		for i, c := range cells {
			if c.Null {
				vals[i] = "NULL"
			} else {
				vals[i] = "'" + strings.ReplaceAll(c.V, "'", "''") + "'"
			}
		}
		fmt.Fprintf(e.w, "INSERT INTO \"%s\" (%s) VALUES (%s);\n", strings.ReplaceAll(e.table, `"`, `""`), strings.Join(quoted, ", "), strings.Join(vals, ", "))
	}
	e.n++
}

func (e *exporter) flush() {
	if e.csv != nil {
		e.csv.Flush()
	}
	_ = e.w.Flush()
	if f, ok := e.hw.(http.Flusher); ok {
		f.Flush()
	}
}

func (e *exporter) close() {
	if e.format == "json" {
		e.w.WriteString("\n]\n")
	}
	e.flush()
}

func safeFilename(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}
