package tables

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	viewtables "github.com/Oussamabh242/vision/views/tables"
)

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

func intFromForm(r *http.Request, key string, def int) int {
	val := strings.TrimSpace(r.Form.Get(key))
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
	return gridModel(table, sort, dir, page, size, cols, rows, totalRows, nil)
}

func gridModel(table, sort, dir string, page, size int, cols []string, rows [][]string, totalRows int, primaryKeys []string) viewtables.GridModel {
	return viewtables.GridModel{
		Columns:     cols,
		Rows:        rows,
		PrimaryKeys: primaryKeys,
		Sort:        sort,
		Dir:         dir,
		Page:        page,
		Size:        size,
		Total:       totalRows,
		Table:       table,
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
