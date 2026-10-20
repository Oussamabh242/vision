package tables

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/handlers/web"
	"github.com/Oussamabh242/vision/internal/ai"
	"github.com/Oussamabh242/vision/internal/databases/ports"
	"github.com/Oussamabh242/vision/internal/databases/sqlguard"
	"github.com/Oussamabh242/vision/internal/databases/types"
	"github.com/Oussamabh242/vision/internal/store"
	viewtables "github.com/Oussamabh242/vision/views/tables"
)

func (th *TablesHandler) HandleSQLPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shell, port, ok := th.workspace(w, r, "sql", "")
		if !ok {
			return
		}
		shell.Title = "SQL · " + shell.Conn.ConnectionName
		initial := r.URL.Query().Get("q")
		if t := r.URL.Query().Get("table"); t != "" && initial == "" {
			shell.ActiveTable = t
			q := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
			initial = "SELECT *\nFROM " + q + "\nLIMIT 100;"
		}
		saved, _ := th.Store.ListSaved(r.Context(), shell.Conn.Slug)

		// Autocomplete hints: table -> columns.
		hints := map[string][]string{}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if g, err := th.Manager.SchemaGraph(ctx, shell.Conn.Slug, false); err == nil {
			for _, t := range g.Tables {
				cols := make([]string, len(t.Columns))
				for i, c := range t.Columns {
					cols[i] = c.Name
				}
				hints[t.Name] = cols
			}
		}
		_ = port
		b, _ := json.Marshal(hints)
		th.Render(w, r, viewtables.SQLPage(viewtables.SQLModel{Shell: shell, Initial: initial, Saved: saved}, string(b)))
	}
}

// needsConfirmation decides whether a write runs immediately or shows a
// dry-run preview first.
func needsConfirmation(info sqlguard.Info, env string) bool {
	if !info.IsWrite() {
		return false
	}
	return info.Destructive || env == "production" || env == "staging"
}

func (th *TablesHandler) HandleQuery() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			th.Render(w, r, viewtables.QueryResult(viewtables.QueryModel{Error: err.Error()}))
			return
		}
		slug := r.PathValue("slug")
		query := strings.TrimSpace(r.Form.Get("query"))
		source := r.Form.Get("source")
		if source != "ai" {
			source = "editor"
		}
		m := viewtables.QueryModel{Slug: slug, Query: query, AIEnabled: th.AI.Enabled()}
		if query == "" {
			m.Error = "Write a query first."
			th.Render(w, r, viewtables.QueryResult(m))
			return
		}

		port, conn, err := th.Manager.Get(r.Context(), slug)
		if err != nil {
			m.Error = err.Error()
			th.Render(w, r, viewtables.QueryResult(m))
			return
		}
		m.Info = sqlguard.Classify(query)

		if conn.ReadOnly && m.Info.IsWrite() {
			m.Blocked = true
			th.Render(w, r, viewtables.QueryResult(m))
			return
		}

		ctx, cancel := th.QueryContext(r)
		defer cancel()

		if needsConfirmation(m.Info, conn.Env) && r.Form.Get("mode") != "confirm" {
			m.Confirm = true
			if m.Info.Kind == sqlguard.Write {
				dry, err := port.Execute(ctx, query, types.ExecOptions{DryRun: true})
				if err != nil {
					m.DryRunError = err.Error()
				}
				m.DryRunRows = dry.RowsAffected
				if dry.HasRows {
					m.DryRunRows = int64(len(dry.Rows))
				}
			}
			th.Render(w, r, viewtables.QueryResult(m))
			return
		}

		// Production and read-only connections run reads inside a read-only
		// transaction too, in case the classifier misses a side effect.
		readOnly := !m.Info.IsWrite() && (conn.ReadOnly || conn.IsProduction())
		rs, err := port.Execute(ctx, query, types.ExecOptions{ReadOnly: readOnly})
		entry := store.HistoryEntry{Slug: slug, Query: query, Source: source, Status: "ok", DurationMS: rs.Duration.Milliseconds()}
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = errors.New("query cancelled: it ran longer than the " + th.QueryTimeout.String() + " limit (VISION_QUERY_TIMEOUT)")
			}
			m.Error = err.Error()
			entry.Status, entry.Error = "error", err.Error()
		} else {
			m.Result = rs
			entry.Rows = rs.RowsAffected
			if rs.HasRows {
				entry.Rows = int64(len(rs.Rows))
			}
			if m.Info.Kind == sqlguard.DDL {
				th.Manager.InvalidateSchema(slug)
				m.Message = " · schema cache refreshed"
			}
		}
		if err := th.Store.AddHistory(context.WithoutCancel(r.Context()), entry); err != nil {
			th.Logger.Error("save history", "err", err)
		}
		web.Trigger(w, "history:changed", true)
		th.Render(w, r, viewtables.QueryResult(m))
	}
}

func (th *TablesHandler) HandleExplain() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		port, conn, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			th.Render(w, r, viewtables.QueryResult(viewtables.QueryModel{Error: err.Error()}))
			return
		}
		query := r.Form.Get("query")
		analyze := r.Form.Get("analyze") == "true"
		// ANALYZE executes the statement; never do that for writes on a
		// read-only connection, even though it is rolled back.
		if analyze && conn.ReadOnly && sqlguard.Classify(query).IsWrite() {
			analyze = false
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		plan, err := port.Explain(ctx, query, analyze)
		if err != nil {
			th.Render(w, r, viewtables.QueryResult(viewtables.QueryModel{Error: err.Error(), Query: query, AIEnabled: th.AI.Enabled()}))
			return
		}
		th.Render(w, r, viewtables.PlanResult(plan, port.Dialect(), analyze))
	}
}

// HandleQueryExport re-runs a read query and streams all of its rows.
func (th *TablesHandler) HandleQueryExport() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		query := r.Form.Get("query")
		if sqlguard.Classify(query).IsWrite() {
			http.Error(w, "only read queries can be exported", http.StatusBadRequest)
			return
		}
		port, _, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		rs, err := port.Execute(ctx, query, types.ExecOptions{ReadOnly: true, MaxRows: 500_000})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ex := newExporter(w, r.Form.Get("format"), "query", rs.Columns)
		for _, row := range rs.Rows {
			ex.row(row)
		}
		ex.close()
	}
}

func (th *TablesHandler) HandleHistory() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := th.Store.ListHistory(r.Context(), r.PathValue("slug"), strings.TrimSpace(r.URL.Query().Get("q")), 100)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		th.Render(w, r, viewtables.HistoryList(items))
	}
}

func (th *TablesHandler) HandleSaveQuery() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		slug := r.PathValue("slug")
		name := strings.TrimSpace(r.Form.Get("name"))
		query := strings.TrimSpace(r.Form.Get("query"))
		if name == "" || query == "" {
			web.FailText(w, http.StatusBadRequest, "A saved query needs a name and some SQL.")
			return
		}
		if err := th.Store.SaveQuery(r.Context(), slug, name, query); err != nil {
			web.FailText(w, http.StatusInternalServerError, err.Error())
			return
		}
		items, _ := th.Store.ListSaved(r.Context(), slug)
		web.Toast(w, "success", "Saved “"+name+"”")
		th.Render(w, r, viewtables.SavedList(slug, items))
	}
}

func (th *TablesHandler) HandleDeleteSaved() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if err := th.Store.DeleteSaved(r.Context(), slug, int64(intOr(r.PathValue("id"), 0))); err != nil {
			web.FailText(w, http.StatusInternalServerError, err.Error())
			return
		}
		items, _ := th.Store.ListSaved(r.Context(), slug)
		th.Render(w, r, viewtables.SavedList(slug, items))
	}
}

// aiContext returns the pool, dialect and a schema summary sized to the request.
func (th *TablesHandler) aiContext(ctx context.Context, slug, request string) (ports.DatabasePort, string, error) {
	port, _, err := th.Manager.Get(ctx, slug)
	if err != nil {
		return nil, "", err
	}
	g, err := th.Manager.SchemaGraph(ctx, slug, false)
	if err != nil {
		return nil, "", err
	}
	return port, ai.SchemaContext(g, request, 40), nil
}

func (th *TablesHandler) aiFail(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, ai.ErrDisabled) {
		status = http.StatusServiceUnavailable
	}
	web.WriteJSON(w, status, map[string]string{"error": err.Error()})
}

func (th *TablesHandler) HandleAIGenerate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			th.aiFail(w, err)
			return
		}
		prompt := strings.TrimSpace(r.Form.Get("prompt"))
		if prompt == "" {
			web.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "describe what you need"})
			return
		}
		port, schema, err := th.aiContext(r.Context(), r.PathValue("slug"), prompt+" "+r.Form.Get("current"))
		if err != nil {
			th.aiFail(w, err)
			return
		}
		sql, err := th.AI.GenerateSQL(r.Context(), port.Dialect(), schema, prompt, r.Form.Get("current"))
		if err != nil {
			th.Logger.Warn("ai generate", "err", err)
			th.aiFail(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]any{"sql": sql, "kind": sqlguard.Classify(sql).Kind})
	}
}

func (th *TablesHandler) HandleAIExplain() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			th.aiFail(w, err)
			return
		}
		query := r.Form.Get("query")
		port, schema, err := th.aiContext(r.Context(), r.PathValue("slug"), query)
		if err != nil {
			th.aiFail(w, err)
			return
		}
		text, err := th.AI.ExplainSQL(r.Context(), port.Dialect(), schema, query)
		if err != nil {
			th.aiFail(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]string{"text": text})
	}
}

func (th *TablesHandler) HandleAIFix() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			th.aiFail(w, err)
			return
		}
		query := r.Form.Get("query")
		port, schema, err := th.aiContext(r.Context(), r.PathValue("slug"), query)
		if err != nil {
			th.aiFail(w, err)
			return
		}
		sql, err := th.AI.FixSQL(r.Context(), port.Dialect(), schema, query, r.Form.Get("error"))
		if err != nil {
			th.aiFail(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]string{"sql": sql})
	}
}

// HandleAIInsights re-runs a read query (capped) and asks the model about it.
func (th *TablesHandler) HandleAIInsights() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			th.aiFail(w, err)
			return
		}
		query := r.Form.Get("query")
		if sqlguard.Classify(query).IsWrite() {
			web.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "only read queries can be analyzed"})
			return
		}
		port, _, err := th.Manager.Get(r.Context(), r.PathValue("slug"))
		if err != nil {
			th.aiFail(w, err)
			return
		}
		ctx, cancel := th.QueryContext(r)
		defer cancel()
		rs, err := port.Execute(ctx, query, types.ExecOptions{ReadOnly: true, MaxRows: 200})
		if err != nil {
			th.aiFail(w, err)
			return
		}
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write(rs.Columns)
		for _, row := range rs.Rows {
			rec := make([]string, len(row))
			for i, c := range row {
				if c.Null {
					rec[i] = "NULL"
				} else {
					rec[i] = viewtables.Truncate(c.V, 200)
				}
			}
			_ = cw.Write(rec)
		}
		cw.Flush()
		text, err := th.AI.Insights(r.Context(), query, r.Form.Get("question"), buf.String())
		if err != nil {
			th.aiFail(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]string{"text": text})
	}
}
