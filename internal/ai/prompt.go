package ai

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/types"
)

func dialectName(dialect string) string {
	switch dialect {
	case "sqlite":
		return "SQLite"
	case "mysql":
		return "MySQL"
	}
	return "PostgreSQL"
}

func dialectRules(dialect string) string {
	switch dialect {
	case "sqlite":
		return `- SQLite has no ILIKE: use LIKE (case-insensitive for ASCII) or lower(col) LIKE lower(...).
- No ::casts; use CAST(x AS TYPE). Dates are text: use date(), strftime(), datetime('now').
- Quote identifiers with double quotes when they contain upper case or special characters.`
	}
	return `- Use ILIKE for case-insensitive matching, ::casts are fine, date_trunc/now()/intervals are available.
- Always double-quote identifiers that contain upper case letters, exactly as in the schema.`
}

func generatePrompt(dialect string) string {
	return fmt.Sprintf(`You are Vision, an expert %[1]s query writer embedded in a database client.

Write ONE %[1]s query that answers the user's request, using only tables and columns from the schema provided.

Rules:
- Output only the SQL. No markdown fences, no commentary.
- Prefer a single SELECT. Write INSERT/UPDATE/DELETE only when the user clearly asks to change data; the user reviews every query before it runs.
- Add LIMIT 100 to broad listings unless the user asks for everything or the query aggregates.
- Use explicit JOIN ... ON with table aliases; follow the foreign keys in the schema.
- Never invent tables or columns. If the request cannot be answered from the schema, return a SQL comment starting with "-- " that explains why.
- You may start the query with a one-line "-- " comment summarizing what it returns.
%[2]s`, dialectName(dialect), dialectRules(dialect))
}

func explainPrompt(dialect string) string {
	return fmt.Sprintf(`You explain %s queries to developers inside a database client.

Explain what the query returns and how, in plain English, in under 140 words:
1. One sentence summary.
2. A short bullet list of the important steps (joins, filters, grouping).
3. If you spot a likely bug or performance problem (missing index, cartesian join, NULL handling, full scan on a big table), add a final "Watch out:" line.
Plain text only: use "- " for bullets, no markdown headings or bold.`, dialectName(dialect))
}

func fixPrompt(dialect string) string {
	return fmt.Sprintf(`You fix broken %[1]s queries. You get the schema, the query and the database error.
Return only the corrected SQL, no fences, no commentary. Keep the user's intent and formatting.
If the fix is not obvious, start with a one-line "-- " comment saying what you changed.
%[2]s`, dialectName(dialect), dialectRules(dialect))
}

const insightsPrompt = `You are a data analyst inside a database client. Answer the user's question about the query result they are looking at.
Be concrete and short (under 120 words), cite numbers from the data, and say so if the data shown is not enough to answer.
Plain text only, "- " bullets allowed, no markdown headings.`

// SchemaContext summarizes the schema for a prompt. With many tables it keeps
// the ones whose names or columns match the request, plus their FK neighbours.
func SchemaContext(g types.SchemaGraph, request string, maxTables int) string {
	tables := g.Tables
	if maxTables > 0 && len(tables) > maxTables {
		tables = relevantTables(g, request, maxTables)
	}
	keep := map[string]bool{}
	for _, t := range tables {
		keep[t.Name] = true
	}

	var b strings.Builder
	for _, t := range tables {
		kind := ""
		if t.Kind == "view" {
			kind = " [view]"
		}
		rows := ""
		if t.Rows >= 0 {
			rows = fmt.Sprintf(" ~%d rows", t.Rows)
		}
		fmt.Fprintf(&b, "%s%s%s:\n", t.Name, kind, rows)
		cols := make([]string, 0, len(t.Columns))
		for _, c := range t.Columns {
			s := c.Name + " " + c.Type
			if c.PK {
				s += " PK"
			}
			cols = append(cols, s)
		}
		b.WriteString("  " + strings.Join(cols, ", ") + "\n")
	}
	var rels []string
	for _, r := range g.Relations {
		if keep[r.FromTable] && keep[r.ToTable] {
			rels = append(rels, fmt.Sprintf("%s.%s -> %s.%s", r.FromTable, r.FromColumn, r.ToTable, r.ToColumn))
		}
	}
	if len(rels) > 0 {
		b.WriteString("Foreign keys:\n  " + strings.Join(rels, "\n  ") + "\n")
	}
	return b.String()
}

func relevantTables(g types.SchemaGraph, request string, limit int) []types.GraphTable {
	words := strings.FieldsFunc(strings.ToLower(request), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
	})
	score := map[string]int{}
	for _, t := range g.Tables {
		name := strings.ToLower(t.Name)
		for _, w := range words {
			if len(w) < 3 {
				continue
			}
			stem := strings.TrimSuffix(w, "s")
			if strings.Contains(name, stem) {
				score[t.Name] += 10
			}
			for _, c := range t.Columns {
				if strings.Contains(strings.ToLower(c.Name), stem) {
					score[t.Name]++
				}
			}
		}
	}
	// Pull in direct FK neighbours of matched tables.
	for _, r := range g.Relations {
		if score[r.FromTable] >= 10 {
			score[r.ToTable] += 3
		}
		if score[r.ToTable] >= 10 {
			score[r.FromTable] += 2
		}
	}
	out := append([]types.GraphTable{}, g.Tables...)
	sort.SliceStable(out, func(i, j int) bool { return score[out[i].Name] > score[out[j].Name] })
	if len(out) > limit {
		out = out[:limit]
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
