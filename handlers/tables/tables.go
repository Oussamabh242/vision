package tables

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/Oussamabh242/vision/internal/ai"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/internal/databases/types"
	viewtables "github.com/Oussamabh242/vision/views/tables"
	"github.com/jmoiron/sqlx"
	"github.com/tmc/langchaingo/agents"
)

var emptyGrid = viewtables.GridModel{}

type TablesHandler struct {
	Logger  *slog.Logger
	DB      *sqlx.DB
	Mux     *http.ServeMux
	Manager *manager.Manager
	Agent   *agents.Executor
}

func NewTablesHandler(
	logger *slog.Logger,
	db *sqlx.DB,
	mux *http.ServeMux,
	mgr *manager.Manager,
	agnt *agents.Executor,
) *TablesHandler {
	return &TablesHandler{
		Logger:  logger,
		DB:      db,
		Mux:     mux,
		Manager: mgr,
		Agent:   agnt,
	}
}

func (th *TablesHandler) Register() {
	// This is the first “connection details” page we ship.
	// Home already links to `/connections/{slug}`.
	th.Mux.Handle("GET /connections/{slug}", th.HandleTablesPage())
	th.Mux.Handle("GET /connections/{slug}/tables", th.HandleTablesPage())
	th.Mux.Handle("GET /connections/{slug}/tables/{table}", th.HandleTablesPage())
	th.Mux.Handle("GET /connections/{slug}/tables/{table}/schema", th.HandleTableSchemaPage())
	th.Mux.Handle("GET /connections/{slug}/sql", th.HandleSQLPage())
	th.Mux.Handle("POST /connections/{slug}/query", th.HandleQueryResults())
	th.Mux.Handle("POST /connections/{slug}/query/generate", th.HandleGenerateSqlFromUserInput())
	th.Mux.Handle("POST /connections/{slug}/tables/{table}/create", th.HandleCreateRow())
	th.Mux.Handle("POST /connections/{slug}/tables/{table}/update", th.HandleUpdateRow())
	th.Mux.Handle("POST /connections/{slug}/tables/{table}/delete", th.HandleDeleteRow())
	th.Mux.Handle("POST /connections/{slug}/{table}/update-grid", th.HandleUpdateGridByFilters())
}

func (th *TablesHandler) HandleTablesPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")

		tables, err := th.Manager.ListTables(slug)
		if err != nil {
			th.Logger.Error("failed to list tables", "slug", slug, "err", err)
			http.Error(w, "failed to list tables", http.StatusInternalServerError)
			return
		}

		activeTable := r.PathValue("table")
		if activeTable == "" {
			activeTable = strings.TrimSpace(r.URL.Query().Get("table"))
		}

		if activeTable == "" && len(tables) > 0 {
			activeTable = tables[0].Name
		}

		sort := strings.TrimSpace(r.URL.Query().Get("sort"))
		dir := strings.TrimSpace(r.URL.Query().Get("dir"))
		if dir == "" {
			dir = "asc"
		}

		page := max(intFromQuery(r, "page", 1), 1)
		size := intFromQuery(r, "size", 25)
		if size < 5 {
			size = 5
		}
		if size > 200 {
			size = 200
		}
		qp := types.QueryParams{
			Sort: sort,
			Dir:  dir,
			Page: page,
			Size: size,
		}
		rows, cols, err := th.Manager.GetRowsForTable(slug, activeTable, qp)
		if err != nil {
			th.Logger.Error("failed to get rows for table", "slug", slug, "table", activeTable, "err", err)
			http.Error(w, "failed to get rows for table", http.StatusInternalServerError)
			return
		}

		totalRows := 0
		for _, t := range tables {
			if t.Name == activeTable {
				totalRows = t.Rows
				break
			}
		}

		primaryKeys, err := th.Manager.GetPrimaryKeyColumns(slug, activeTable)
		if err != nil {
			th.Logger.Error("failed to get primary keys", "slug", slug, "table", activeTable, "err", err)
			primaryKeys = []string{}
		}

		grid := gridModel(activeTable, sort, dir, page, size, cols, rows, totalRows, primaryKeys)

		// If this is an HTMX request, we only return the “grid region” plus an
		// OOB sidebar update so the active table highlight stays in sync.
		if strings.EqualFold(r.Header.Get("HX-Request"), "true") {
			component := viewtables.GridResponse(slug, "Connection: "+slug, tables, activeTable, grid)
			if err := component.Render(r.Context(), w); err != nil {
				th.Logger.Error("render error", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			return
		}

		component := viewtables.Page(slug, "Connection: "+slug, tables, activeTable, grid)
		if err := component.Render(r.Context(), w); err != nil {
			th.Logger.Error("render error", "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}
}

func (th *TablesHandler) HandleTableSchemaPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimSpace(r.PathValue("slug"))
		activeTable := strings.TrimSpace(r.PathValue("table"))

		tables, err := th.Manager.ListTables(slug)
		if err != nil {
			th.Logger.Error("failed to list tables", "slug", slug, "err", err)
			http.Error(w, "failed to list tables", http.StatusInternalServerError)
			return
		}

		schema, err := th.Manager.GetTableSchema(slug, activeTable)
		if err != nil {
			th.Logger.Error("failed to get table schema", "slug", slug, "table", activeTable, "err", err)
			http.Error(w, "failed to get table schema", http.StatusInternalServerError)
			return
		}

		component := viewtables.SchemaPage(slug, "Connection: "+slug, tables, activeTable, schema)
		if err := component.Render(r.Context(), w); err != nil {
			th.Logger.Error("render error", "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}
}

func (th *TablesHandler) HandleSQLPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")

		tables, err := th.Manager.ListTables(slug)
		if err != nil {
			th.Logger.Error("failed to list tables", "slug", slug, "err", err)
			http.Error(w, "failed to list tables", http.StatusInternalServerError)
			return
		}

		activeTable := strings.TrimSpace(r.URL.Query().Get("table"))
		if activeTable == "" && len(tables) > 0 {
			activeTable = tables[0].Name
		}

		component := viewtables.SQLPage(slug, "Connection: "+slug, tables, activeTable)
		if err := component.Render(r.Context(), w); err != nil {
			th.Logger.Error("render error", "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}
}

func (th *TablesHandler) HandleQueryResults() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := r.ParseForm()
		if err != nil {
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, err.Error(), "")
			return
		}

		rawInput := strings.TrimSpace(r.Form.Get("query"))
		slug := r.PathValue("slug")
		if rawInput == "" {
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, "query is required", "")
			return
		}

		sqlQuery := rawInput
		message := ""
		if !isLikelySQL(rawInput) {
			generated, err := ai.BuildSQLFromNaturalLanguage(r.Context(), th.Agent, slug, rawInput)
			if err != nil {
				th.Logger.Error("failed to generate sql from natural language", "slug", slug, "input", rawInput, "err", err)
				renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, err.Error(), "")
				return
			}
			sqlQuery = generated
			message = "Generated SQL: " + generated
		}

		rows, cols, err := th.Manager.GetRowsColsFromQuery(slug, sqlQuery)
		if err != nil {
			th.Logger.Error("failed to get rows and cols from query", "slug", slug, "query", sqlQuery, "err", err)
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, err.Error(), message)
			return
		}

		grid := dummyGrid("Query Results", "", "", 1, 25, cols, rows, len(rows))
		renderSqlResultComponent(r.Context(), th.Logger, w, grid, "", message)
	}
}

func (th *TablesHandler) HandleGenerateSqlFromUserInput() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		err := r.ParseForm()
		if err != nil {
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, err.Error(), "")
			return
		}

		prompt := strings.TrimSpace(r.Form.Get("prompt"))
		slug := r.PathValue("slug")
		if prompt == "" {
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, "prompt is required", "")
			return
		}

		generated, err := ai.BuildSQLFromNaturalLanguage(r.Context(), th.Agent, slug, prompt)
		if err != nil {
			th.Logger.Error("failed to generate sql from natural language", "slug", slug, "input", prompt, "err", err)
			renderSqlResultComponent(r.Context(), th.Logger, w, emptyGrid, err.Error(), "")
			return
		}

		w.Write([]byte(generated))

	}
}

func (th *TablesHandler) HandleCreateRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		slug := r.PathValue("slug")
		table := strings.TrimSpace(r.PathValue("table"))
		columns := r.Form["columns[]"]
		values := r.Form["values[]"]

		if err := th.Manager.CreateRow(slug, table, columns, values); err != nil {
			th.Logger.Error("failed to create row", "slug", slug, "table", table, "columns", columns, "values", values, "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("HX-Refresh", "true")
		_, _ = w.Write([]byte("Row created. Refreshing…"))
	}
}

func (th *TablesHandler) HandleUpdateRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		slug := r.PathValue("slug")
		table := strings.TrimSpace(r.PathValue("table"))
		columns := r.Form["columns[]"]
		values := r.Form["values[]"]
		identity := types.RowIdentity{
			Columns: r.Form["pk_columns[]"],
			Values:  r.Form["pk_values[]"],
		}
		if len(identity.Columns) == 0 {
			http.Error(w, "update is disabled because this table has no primary key", http.StatusBadRequest)
			return
		}

		if err := th.Manager.UpdateRow(slug, table, columns, values, identity); err != nil {
			th.Logger.Error("failed to update row", "slug", slug, "table", table, "columns", columns, "values", values, "identity", identity, "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("HX-Refresh", "true")
		_, _ = w.Write([]byte("Row updated. Refreshing…"))
	}
}

func (th *TablesHandler) HandleDeleteRow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		slug := r.PathValue("slug")
		table := strings.TrimSpace(r.PathValue("table"))
		identity := types.RowIdentity{
			Columns: r.Form["pk_columns[]"],
			Values:  r.Form["pk_values[]"],
		}
		if len(identity.Columns) == 0 {
			http.Error(w, "delete is disabled because this table has no primary key", http.StatusBadRequest)
			return
		}

		if err := th.Manager.DeleteRow(slug, table, identity); err != nil {
			th.Logger.Error("failed to delete row", "slug", slug, "table", table, "identity", identity, "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("HX-Refresh", "true")
		_, _ = w.Write([]byte("Row deleted. Refreshing…"))
	}
}

func (th *TablesHandler) HandleUpdateGridByFilters() http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {
		err := r.ParseForm()
		if err != nil {
			component := viewtables.GridErrorRegion(err.Error(), "")
			if err := component.Render(r.Context(), w); err != nil {
				th.Logger.Error("render error", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
			return
		}

		table := strings.TrimSpace(r.PathValue("table"))
		slug := strings.TrimSpace(r.PathValue("slug"))

		// skip := r.Form.Get("skip")
		// take := r.Form.Get("take")
		filters := r.Form["filters[]"]

		f, err := types.ParseFilters(filters)
		if err != nil {
			th.Logger.Error("failed to parse filter", "slug", slug, "table", table, "filters", filters, "err", err)
			component := viewtables.GridErrorRegion(err.Error(), "")
			if err := component.Render(r.Context(), w); err != nil {
				th.Logger.Error("render error", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
			return
		}

		sort := r.Form.Get("sort")
		dir := r.Form.Get("dir")

		skip := intFromForm(r, "skip", 0)
		take := intFromForm(r, "take", 25)
		if take <= 0 {
			take = 25
		}
		page := (skip / take) + 1

		rows, c, count, err := th.Manager.GetRowsForTableByFilters(slug, table, types.TableFilter{
			Skip:    skip,
			Take:    take,
			Sort:    sort,
			Dir:     dir,
			Filters: f,
		},
		)
		if err != nil {
			th.Logger.Error("failed to get rows for table by filters", "slug", slug, "table", table, "filters", filters, "err", err)
			component := viewtables.GridErrorRegion(err.Error(), "")
			if err := component.Render(r.Context(), w); err != nil {
				th.Logger.Error("render error", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
			return
		}

		primaryKeys, err := th.Manager.GetPrimaryKeyColumns(slug, table)
		if err != nil {
			th.Logger.Error("failed to get primary keys", "slug", slug, "table", table, "err", err)
			primaryKeys = []string{}
		}

		grid := gridModel(table, sort, dir, page, take, c, rows, count, primaryKeys)
		gridTable := viewtables.GridTableRegion(slug, grid)

		if err := gridTable.Render(r.Context(), w); err != nil {
			th.Logger.Error("render error", "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

	}
}
