package tables

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/internal/databases/sqlguard"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/Oussamabh242/vision/internal/store"
	"github.com/Oussamabh242/vision/views"
)

type GridColumn struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	PK       bool   `json:"pk"`
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"`
	FKTable  string `json:"fkTable,omitempty"`
	FKColumn string `json:"fkColumn,omitempty"`
}

type GridModel struct {
	Slug     string
	Table    string
	Kind     string
	Columns  []GridColumn
	Rows     [][]types.Cell
	Sort     string
	Dir      string
	Page     int
	Size     int
	Filters  []types.Filters
	ReadOnly bool
	Error    string
	Duration time.Duration

	Total          int64
	TotalKnown     bool
	TotalEstimated bool
}

func (g GridModel) HasPK() bool {
	for _, c := range g.Columns {
		if c.PK {
			return true
		}
	}
	return false
}

func (g GridModel) Editable() bool { return !g.ReadOnly && g.Kind != "view" }

func (g GridModel) TotalPages() int {
	if !g.TotalKnown || g.Size <= 0 {
		return 0
	}
	pages := int((g.Total + int64(g.Size) - 1) / int64(g.Size))
	return max(pages, 1)
}

func (g GridModel) HasPrev() bool { return g.Page > 1 }

func (g GridModel) HasNext() bool {
	if g.TotalKnown {
		return g.Page < g.TotalPages()
	}
	return len(g.Rows) == g.Size
}

func (g GridModel) From() int {
	if len(g.Rows) == 0 {
		return 0
	}
	return (g.Page-1)*g.Size + 1
}

func (g GridModel) To() int { return (g.Page-1)*g.Size + len(g.Rows) }

func (g GridModel) RangeLabel() string {
	if len(g.Rows) == 0 {
		return "No rows"
	}
	label := fmt.Sprintf("%s–%s", views.Thousands(int64(g.From())), views.Thousands(int64(g.To())))
	if g.TotalKnown {
		prefix := ""
		if g.TotalEstimated {
			prefix = "~"
		}
		label += " of " + prefix + views.Thousands(g.Total)
	}
	return label
}

// Query encodes the grid state as URL parameters, with overrides applied.
func (g GridModel) Query(overrides map[string]string) url.Values {
	q := url.Values{}
	if g.Sort != "" {
		q.Set("sort", g.Sort)
		q.Set("dir", strings.ToLower(g.Dir))
	}
	if g.Page > 1 {
		q.Set("page", strconv.Itoa(g.Page))
	}
	if g.Size != 50 {
		q.Set("size", strconv.Itoa(g.Size))
	}
	for _, f := range g.Filters {
		b, _ := json.Marshal(f)
		q.Add("f", string(b))
	}
	for k, v := range overrides {
		if v == "" {
			q.Del(k)
		} else {
			q.Set(k, v)
		}
	}
	return q
}

func (g GridModel) BaseURL() string {
	return fmt.Sprintf("/connections/%s/tables/%s", g.Slug, url.PathEscape(g.Table))
}

func (g GridModel) URL(overrides map[string]string) string {
	q := g.Query(overrides)
	if len(q) == 0 {
		return g.BaseURL()
	}
	return g.BaseURL() + "?" + q.Encode()
}

func (g GridModel) PageURL(page int) string {
	return g.URL(map[string]string{"page": strconv.Itoa(page)})
}

func (g GridModel) SortURL(col string) string {
	dir := "asc"
	if g.Sort == col && strings.EqualFold(g.Dir, "asc") {
		dir = "desc"
	} else if g.Sort == col && strings.EqualFold(g.Dir, "desc") {
		// third click clears the sort
		return g.URL(map[string]string{"sort": "", "dir": "", "page": ""})
	}
	return g.URL(map[string]string{"sort": col, "dir": dir, "page": ""})
}

func (g GridModel) ExportURL(format string) string {
	q := g.Query(map[string]string{"page": "", "size": "", "format": format})
	return g.BaseURL() + "/export?" + q.Encode()
}

// StateJSON seeds the Alpine grid component.
func (g GridModel) StateJSON() string {
	filters := g.Filters
	if filters == nil {
		filters = []types.Filters{}
	}
	b, _ := json.Marshal(map[string]any{
		"base":    g.BaseURL(),
		"sort":    g.Sort,
		"dir":     strings.ToLower(g.Dir),
		"size":    g.Size,
		"filters": filters,
		"columns": g.Columns,
		"table":   g.Table,
	})
	return string(b)
}

// DataJSON is the page of rows handed to the row drawer.
func (g GridModel) DataJSON() string {
	rows := make([][]any, len(g.Rows))
	for i, r := range g.Rows {
		row := make([]any, len(r))
		for j, c := range r {
			row[j] = c.JSONValue()
		}
		rows[i] = row
	}
	b, _ := json.Marshal(map[string]any{
		"slug":     g.Slug,
		"table":    g.Table,
		"columns":  g.Columns,
		"rows":     rows,
		"editable": g.Editable() && g.HasPK(),
		"canAdd":   g.Editable(),
	})
	return string(b)
}

func (g GridModel) FKURL(col GridColumn, value string) string {
	f, _ := json.Marshal(types.Filters{Col: col.FKColumn, Op: "equals", Value: value})
	return fmt.Sprintf("/connections/%s/tables/%s?f=%s", g.Slug, url.PathEscape(col.FKTable), url.QueryEscape(string(f)))
}

func OpLabel(op string) string {
	switch op {
	case "equals":
		return "="
	case "not_equals":
		return "≠"
	case "contains":
		return "contains"
	case "starts":
		return "starts with"
	case "ends":
		return "ends with"
	case "lt":
		return "<"
	case "lte":
		return "≤"
	case "gt":
		return ">"
	case "gte":
		return "≥"
	case "in":
		return "in"
	case "is_null":
		return "is null"
	case "not_null":
		return "is not null"
	}
	return op
}

// CellClass styles a cell by column type.
func CellClass(col GridColumn) string {
	t := strings.ToLower(col.Type)
	switch {
	case strings.Contains(t, "int") || strings.Contains(t, "numeric") || strings.Contains(t, "decimal") ||
		strings.Contains(t, "real") || strings.Contains(t, "double") || strings.Contains(t, "float") || strings.Contains(t, "money"):
		return "cell-num"
	case strings.Contains(t, "bool"):
		return "cell-bool"
	case strings.Contains(t, "json"):
		return "cell-json"
	case strings.Contains(t, "time") || strings.Contains(t, "date"):
		return "cell-time"
	case strings.Contains(t, "uuid"):
		return "cell-uuid"
	}
	return ""
}

func ShortType(t string) string {
	r := strings.NewReplacer(
		"character varying", "varchar",
		"timestamp without time zone", "timestamp",
		"timestamp with time zone", "timestamptz",
		"double precision", "double",
		"time without time zone", "time",
		"character", "char",
	)
	return r.Replace(t)
}

func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// QueryModel is the SQL editor's result panel.
type QueryModel struct {
	Slug      string
	Query     string
	Info      sqlguard.Info
	Result    types.ResultSet
	Error     string
	Message   string
	AIEnabled bool
	// Confirm is set when a write needs approval; DryRun holds its preview.
	Confirm     bool
	DryRunRows  int64
	DryRunError string
	Blocked     bool
}

func (q QueryModel) ResultJSON() string {
	rows := make([][]any, len(q.Result.Rows))
	for i, r := range q.Result.Rows {
		row := make([]any, len(r))
		for j, c := range r {
			row[j] = c.JSONValue()
		}
		rows[i] = row
	}
	b, _ := json.Marshal(map[string]any{"columns": q.Result.Columns, "types": q.Result.ColumnTypes, "rows": rows})
	return string(b)
}

func Duration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%d µs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}

type SQLModel struct {
	Shell   views.Shell
	Initial string
	Saved   []store.SavedQuery
}

func Ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return t.Local().Format("Jan 2")
}

func lower(s string) string { return strings.ToLower(s) }
