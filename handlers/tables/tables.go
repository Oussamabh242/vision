package tables

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/Oussamabh242/vision/internal/databases/types"
	viewtables "github.com/Oussamabh242/vision/views/tables"
	"github.com/jmoiron/sqlx"
)

type TablesHandler struct {
	Logger  *slog.Logger
	DB      *sqlx.DB
	Mux     *http.ServeMux
	Manager *manager.Manager
}

func NewTablesHandler(
	logger *slog.Logger,
	db *sqlx.DB,
	mux *http.ServeMux,
	mgr *manager.Manager,
) *TablesHandler {
	return &TablesHandler{
		Logger:  logger,
		DB:      db,
		Mux:     mux,
		Manager: mgr,
	}
}

func (th *TablesHandler) Register() {
	// This is the first “connection details” page we ship.
	// Home already links to `/connections/{slug}`.
	th.Mux.Handle("GET /connections/{slug}", th.HandleTablesPage())
	th.Mux.Handle("GET /connections/{slug}/tables", th.HandleTablesPage())
	th.Mux.Handle("GET /connections/{slug}/tables/{table}", th.HandleTablesPage())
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
		th.Manager.Connect(conn)
		tables, err := th.Manager.ListTables(slug)
		if err != nil {
			th.Logger.Error("failed to list tables", "slug", slug, "err", err)
			http.Error(w, "failed to list tables", http.StatusInternalServerError)
			return
		}

		// Get active table either from path or from the first
		// restured tables list of the connection.
		activeTable := r.PathValue("table")
		if activeTable == "" {
			activeTable = strings.TrimSpace(r.URL.Query().Get("table"))
		}

		if activeTable == "" && len(tables) > 0 {
			activeTable = tables[0].Name
		}

		cols, err := th.Manager.GetTableColumnsByTableName(slug, activeTable)
		if err != nil {
			th.Logger.Error("failed to get table columns", "slug", slug, "table", activeTable, "err", err)
			http.Error(w, "failed to get table columns", http.StatusInternalServerError)
			return
		}

		sort := strings.TrimSpace(r.URL.Query().Get("sort"))
		if sort == "" {
			sort = cols[0]
		}
		dir := strings.TrimSpace(r.URL.Query().Get("dir"))
		// if dir != "asc" && dir != "desc" {
		// 	dir = "asc"
		// }
		if dir == "" {
			dir = "asc"
		}

		page := intFromQuery(r, "page", 1)
		if page < 1 {
			page = 1
		}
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
		rows, err := th.Manager.GetRowsForTable(slug, activeTable, qp)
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
