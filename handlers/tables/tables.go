package tables

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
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
	th.Mux.Handle("POST /connections/{slug}/query", th.HandleQueryResults())
	th.Mux.Handle("POST /connections/{slug}/query/generate", th.HandleGenerateSqlFromUserInput())
}

func (th *TablesHandler) HandleTablesPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")

		conn, err := GetConnectionByIdQuery(th.DB, slug)
		if err != nil {
			th.Logger.Error("failed to get connection", "slug", slug, "err", err)
			http.Error(w, "connection not found", http.StatusNotFound)

			return
		}
		err = th.Manager.Connect(conn)
		if err != nil {
			th.Logger.Error("failed to connect to database", "slug", slug, "err", err)
			http.Error(w, "failed to connect to database", http.StatusInternalServerError)
			return
		}
		tables, err := th.Manager.ListTables(slug)
		if err != nil {
			th.Logger.Error("failed to list tables", "slug", slug, "err", err)
			http.Error(w, "failed to list tables", http.StatusInternalServerError)
			return
		}

		// fmt.Println("%%%%%%%%%%%  Now the Ai starts generating   %%%%%%%%%%")
		//
		// s, err := ai.BuildSQLFromNaturalLanguage(r.Context(), th.Agent, slug, "find all gouvernorates with the count of delegations")
		// if err != nil {
		// 	th.Logger.Error("failed to generate sql from natural language", "slug", slug, "input", "find all gouvernorates with the count of delegations", "err", err)
		// 	http.Error(w, "failed to generate sql from natural language: "+err.Error(), http.StatusInternalServerError)
		// 	return
		// }
		// fmt.Println("Generated SQL:", s)
		//
		// fmt.Println("%%%%%%%%%%%  Now the Ai finishs generating   %%%%%%%%%%")

		// Get active table either from path or from the first
		// restured tables list of the connection.
		activeTable := r.PathValue("table")
		if activeTable == "" {
			activeTable = strings.TrimSpace(r.URL.Query().Get("table"))
		}

		if activeTable == "" && len(tables) > 0 {
			activeTable = tables[0].Name
		}

		// cols, err := th.Manager.GetTableColumnsByTableName(slug, activeTable)
		// if err != nil {
		// 	th.Logger.Error("failed to get table columns", "slug", slug, "table", activeTable, "err", err)
		// 	http.Error(w, "failed to get table columns", http.StatusInternalServerError)
		// 	return
		// }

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

		grid := dummyGrid(activeTable, sort, dir, page, size, cols, rows, totalRows)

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

func renderSqlResultComponent(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, grid viewtables.GridModel, errMsg string, message string) {
	component := viewtables.QueryResult(grid, errMsg, message)
	if err := component.Render(ctx, w); err != nil {
		logger.Error("render error: %v", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
}

func intFromQuery(r *http.Request, key string, def int) int {
	val := strings.TrimSpace(r.URL.Query().Get(key))
	if val == "" {
		return def
	}
	n, err := strconv.Atoi(val)
	if err != nil {
		return def
	}
	return n
}

func dummyTables(_ string) []viewtables.TableItem {
	return []viewtables.TableItem{
		{Name: "users", Rows: 237},
		{Name: "orders", Rows: 1240},
		{Name: "products", Rows: 86},
		{Name: "invoices", Rows: 312},
		{Name: "events", Rows: 9542},
	}
}

func dummyGrid(table, sort, dir string, page, size int, cols []string, rows [][]string, totalRows int) viewtables.GridModel {

	return viewtables.GridModel{
		Columns: cols,
		Rows:    rows,
		Sort:    sort,
		Dir:     dir,
		Page:    page,
		Size:    size,
		Total:   totalRows,
		Table:   table,
	}
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func title(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func isLikelySQL(input string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	if trimmed == "" {
		return false
	}

	prefixes := []string{
		"select", "with", "insert", "update", "delete", "create", "alter", "drop", "truncate", "explain",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(trimmed, p+" ") || trimmed == p {
			return true
		}
	}
	return false
}
