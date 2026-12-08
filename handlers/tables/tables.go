package tables

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/handlers/web"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/Oussamabh242/vision/views"
	viewtables "github.com/Oussamabh242/vision/views/tables"
)

type TablesHandler struct {
	web.Deps
}

func NewTablesHandler(deps web.Deps) *TablesHandler {
	return &TablesHandler{Deps: deps}
}

func (th *TablesHandler) Register() {
	m := th.Mux
	m.Handle("GET /connections/{slug}", th.HandleOverview())
	m.Handle("GET /connections/{slug}/activity", th.HandleActivity())
	m.Handle("POST /connections/{slug}/activity/{pid}/cancel", th.HandleCancelBackend())
	m.Handle("GET /connections/{slug}/refresh", th.HandleRefresh())

	m.Handle("GET /connections/{slug}/tables/{table}", th.HandleData())
	m.Handle("GET /connections/{slug}/tables/{table}/schema", th.HandleSchema())
	m.Handle("GET /connections/{slug}/tables/{table}/export", th.HandleExport())
	m.Handle("POST /connections/{slug}/tables/{table}/rows", th.HandleCreateRow())
	m.Handle("POST /connections/{slug}/tables/{table}/rows/update", th.HandleUpdateRow())
	m.Handle("POST /connections/{slug}/tables/{table}/rows/delete", th.HandleDeleteRow())

	m.Handle("GET /connections/{slug}/erd", th.HandleERD())
	m.Handle("GET /connections/{slug}/schema.json", th.HandleSchemaJSON())

	m.Handle("GET /connections/{slug}/sql", th.HandleSQLPage())
	m.Handle("POST /connections/{slug}/query", th.HandleQuery())
	m.Handle("POST /connections/{slug}/query/explain", th.HandleExplain())
	m.Handle("POST /connections/{slug}/query/export", th.HandleQueryExport())
	m.Handle("GET /connections/{slug}/history", th.HandleHistory())
	m.Handle("POST /connections/{slug}/saved", th.HandleSaveQuery())
	m.Handle("POST /connections/{slug}/saved/{id}/delete", th.HandleDeleteSaved())

	m.Handle("POST /connections/{slug}/ai/generate", th.HandleAIGenerate())
	m.Handle("POST /connections/{slug}/ai/explain", th.HandleAIExplain())
	m.Handle("POST /connections/{slug}/ai/fix", th.HandleAIFix())
	m.Handle("POST /connections/{slug}/ai/insights", th.HandleAIInsights())
}

// workspace loads everything the app shell needs for a connection page. On
// failure it renders an error page and returns ok=false.
func (th *TablesHandler) workspace(w http.ResponseWriter, r *http.Request, section, active string) (views.Shell, ports.DatabasePort, bool) {
	slug := r.PathValue("slug")
	conns, _ := th.Store.ListConnections(r.Context())
	shell := views.Shell{Conns: conns, Section: section, ActiveTable: active, AIEnabled: th.AI.Enabled()}

	port, conn, err := th.Manager.Get(r.Context(), slug)
	shell.Conn = conn
	shell.Title = conn.ConnectionName + " · Vision"
	if errors.Is(err, manager.ErrNotFound) {
		shell.Title = "Not found · Vision"
		w.WriteHeader(http.StatusNotFound)
		th.Render(w, r, views.ErrorPage(shell, "Connection not found", "There is no saved connection called \""+slug+"\"."))
		return shell, nil, false
	}
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		th.Render(w, r, views.ErrorPage(shell, "Could not connect", err.Error()))
		return shell, nil, false
	}
	shell.Dialect = port.Dialect()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tables, err := port.ListTables(ctx)
	if err != nil {
		th.Logger.Error("failed to list tables", "slug", slug, "err", err)
		w.WriteHeader(http.StatusBadGateway)
		th.Render(w, r, views.ErrorPage(shell, "Could not list tables", err.Error()))
		return shell, nil, false
	}
	shell.Tables = tables
	return shell, port, true
}

func (th *TablesHandler) HandleOverview() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shell, port, ok := th.workspace(w, r, "overview", "")
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		stats, err := port.Stats(ctx)
		statsErr := ""
		if err != nil {
			th.Logger.Warn("stats", "slug", shell.Conn.Slug, "err", err)
			statsErr = err.Error()
		}
		th.Render(w, r, viewtables.OverviewPage(shell, stats, statsErr))
	}
}

func (th *TablesHandler) HandleActivity() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, _, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		stats, err := port.Stats(ctx)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		th.Render(w, r, viewtables.ActivityTable(r.PathValue("slug"), stats.Activity))
	}
}

func (th *TablesHandler) HandleCancelBackend() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		port, conn, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			web.FailText(w, http.StatusBadGateway, err.Error())
			return
		}
		if conn.ReadOnly {
			web.FailText(w, http.StatusForbidden, "This connection is read-only.")
			return
		}
		pid := int64(intOr(r.PathValue("pid"), 0))
		if err := port.CancelBackend(r.Context(), pid); err != nil {
			web.FailText(w, http.StatusBadRequest, err.Error())
			return
		}
		web.Toast(w, "success", "Cancel signal sent.")
		w.WriteHeader(http.StatusNoContent)
	}
}

// HandleRefresh drops cached schema and pools, then goes back.
func (th *TablesHandler) HandleRefresh() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		th.Manager.InvalidateSchema(slug)
		back := r.URL.Query().Get("back")
		if !strings.HasPrefix(back, "/connections/") {
			back = "/connections/" + slug
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
}

func (th *TablesHandler) HandleData() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		table := r.PathValue("table")
		if web.IsHTMX(r) && r.Header.Get("HX-Target") == "grid" {
			port, conn, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			g := th.grid(r, port, conn.ReadOnly, conn.Slug, table, nil)
			th.Render(w, r, viewtables.GridRegion(g))
			return
		}

		shell, port, ok := th.workspace(w, r, "data", table)
		if !ok {
			return
		}
		g := th.grid(r, port, shell.Conn.ReadOnly, shell.Conn.Slug, table, shell.Tables)
		shell.Title = table + " · " + shell.Conn.ConnectionName
		th.Render(w, r, viewtables.DataPage(shell, g))
	}
}

// grid builds the data grid for a table from the URL state.
func (th *TablesHandler) grid(r *http.Request, port ports.DatabasePort, readOnly bool, slug, table string, list []types.TableItem) viewtables.GridModel {
	q := r.URL.Query()
	g := viewtables.GridModel{
		Slug:     slug,
		Table:    table,
		Kind:     "table",
		Sort:     q.Get("sort"),
		Dir:      strings.ToLower(q.Get("dir")),
		Page:     max(intOr(q.Get("page"), 1), 1),
		Size:     min(max(intOr(q.Get("size"), 50), 5), 1000),
		ReadOnly: readOnly,
	}
	if g.Dir != "desc" {
		g.Dir = "asc"
	}
	filters, err := types.ParseFilters(q["f"])
	if err != nil {
		g.Error = err.Error()
		return g
	}
	g.Filters = filters

	ctx, cancel := th.QueryContext(r)
	defer cancel()

	schema, err := port.GetTableSchema(ctx, table)
	if err != nil {
		g.Error = err.Error()
		return g
	}
	g.Kind = schema.Kind
	for _, c := range schema.Columns {
		g.Columns = append(g.Columns, viewtables.GridColumn{
			Name: c.Name, Type: c.DataType, PK: c.IsPrimaryKey, Nullable: c.IsNullable,
			Default: c.DefaultValue, FKTable: c.ForeignTable, FKColumn: c.ForeignColumn,
		})
	}

	start := time.Now()
	rs, err := port.Browse(ctx, table, types.TableFilter{
		Skip: (g.Page - 1) * g.Size, Take: g.Size, Sort: g.Sort, Dir: g.Dir, Filters: filters,
	})
	g.Duration = time.Since(start)
	if err != nil {
		g.Error = err.Error()
		return g
	}
	g.Rows = rs.Rows

	g.Total, g.TotalKnown, g.TotalEstimated = th.countRows(ctx, port, table, filters, list)
	return g
}

// countRows prefers an exact count but falls back to the planner estimate
// for big tables or when counting is slow.
func (th *TablesHandler) countRows(ctx context.Context, port ports.DatabasePort, table string, filters []types.Filters, list []types.TableItem) (int64, bool, bool) {
	var est *types.TableItem
	if list == nil {
		list, _ = port.ListTables(ctx)
	}
	for i := range list {
		if list[i].Name == table {
			est = &list[i]
		}
	}
	if len(filters) == 0 && est != nil && est.Rows >= 0 {
		if !est.Estimated {
			return est.Rows, true, false
		}
		if est.Rows > 250_000 {
			return est.Rows, true, true
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	n, err := port.CountRows(cctx, table, filters)
	if err == nil {
		return n, true, false
	}
	if len(filters) == 0 && est != nil && est.Rows >= 0 {
		return est.Rows, true, true
	}
	return 0, false, false
}

func (th *TablesHandler) HandleSchema() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		table := r.PathValue("table")
		shell, port, ok := th.workspace(w, r, "schema", table)
		if !ok {
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		schema, err := port.GetTableSchema(ctx, table)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			th.Render(w, r, views.ErrorPage(shell, "Could not read the table structure", err.Error()))
			return
		}
		shell.Title = table + " structure · " + shell.Conn.ConnectionName
		th.Render(w, r, viewtables.SchemaPage(shell, shell.Conn.Slug, schema))
	}
}

func (th *TablesHandler) HandleERD() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shell, _, ok := th.workspace(w, r, "erd", "")
		if !ok {
			return
		}
		shell.Title = "ER diagram · " + shell.Conn.ConnectionName
		th.Render(w, r, viewtables.ERDPage(shell, r.URL.Query().Get("focus")))
	}
}

func (th *TablesHandler) HandleSchemaJSON() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		g, err := th.Manager.SchemaGraph(ctx, r.PathValue("slug"), r.URL.Query().Get("refresh") != "")
		if err != nil {
			web.WriteJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		web.WriteJSON(w, http.StatusOK, g)
	}
}
