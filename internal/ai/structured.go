package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/types"
)

// TableDocs is the AI's description of a table and its columns.
type TableDocs struct {
	Summary string            `json:"summary"`
	Columns map[string]string `json:"columns"`
	Notes   []string          `json:"notes"`
}

const docsPrompt = `You document database tables for developers who are new to a codebase.
Given a table's structure, its relations and a few sample rows, reply with JSON only, in this shape:
{"summary": "...", "columns": {"<column>": "..."}, "notes": ["..."]}
- summary: 2-3 sentences on what one row represents and how the table is used, inferred from names, keys and data.
- columns: one short phrase per column (under 14 words). Mention units, formats, enums or relations you can see.
- notes: up to 3 observations a developer should know (e.g. soft deletes, denormalized totals, status values, suspicious NULLs).
Plain text inside the strings, no markdown. Do not invent facts the data doesn't support; say "likely" when guessing.`

func (a *Assistant) DescribeTable(ctx context.Context, dialect string, schema types.TableSchema, relations string, sample types.ResultSet) (TableDocs, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Engine: %s\nTable: %s (%s)\nColumns:\n", dialectName(dialect), schema.TableName, schema.Kind)
	for _, c := range schema.Columns {
		fmt.Fprintf(&b, "- %s %s", c.Name, c.DataType)
		if c.IsPrimaryKey {
			b.WriteString(" PK")
		}
		if !c.IsNullable {
			b.WriteString(" NOT NULL")
		}
		if c.DefaultValue != "" {
			b.WriteString(" default " + c.DefaultValue)
		}
		if c.ForeignTable != "" {
			fmt.Fprintf(&b, " -> %s.%s", c.ForeignTable, c.ForeignColumn)
		}
		b.WriteString("\n")
	}
	if len(schema.References) > 0 {
		b.WriteString("Referenced by:\n")
		for _, r := range schema.References {
			fmt.Fprintf(&b, "- %s.%s\n", r.Table, r.Column)
		}
	}
	if relations != "" {
		b.WriteString("Related tables:\n" + relations + "\n")
	}
	b.WriteString("Sample rows (JSON):\n")
	for _, row := range sample.Rows {
		obj := map[string]any{}
		for i, c := range row {
			if c.Null {
				obj[sample.Columns[i]] = nil
			} else {
				obj[sample.Columns[i]] = truncate(c.V, 120)
			}
		}
		line, _ := json.Marshal(obj)
		b.Write(line)
		b.WriteString("\n")
	}

	out, err := a.complete(ctx, docsPrompt, b.String())
	if err != nil {
		return TableDocs{}, err
	}
	var docs TableDocs
	if err := json.Unmarshal([]byte(extractJSON(out)), &docs); err != nil {
		return TableDocs{}, fmt.Errorf("the model did not return valid JSON: %w", err)
	}
	return docs, nil
}

// GridIntent is a natural-language request translated into grid state.
type GridIntent struct {
	Filters []types.Filters `json:"filters"`
	Sort    string          `json:"sort"`
	Dir     string          `json:"dir"`
	Note    string          `json:"note"`
}

var allowedOps = map[string]bool{
	"equals": true, "not_equals": true, "contains": true, "starts": true, "ends": true,
	"gt": true, "gte": true, "lt": true, "lte": true, "in": true, "is_null": true, "not_null": true,
}

const filterPrompt = `You turn a request about one database table into grid filters. Reply with JSON only:
{"filters": [{"join": "and"|"or", "col": "<column>", "op": "<op>", "value": "<text>"}], "sort": "<column or empty>", "dir": "asc"|"desc", "note": "<one short sentence, or empty>"}
Operators: equals, not_equals, contains, starts, ends, gt, gte, lt, lte, in (comma-separated values), is_null, not_null.
- Use only the listed columns. Values are plain text (dates as YYYY-MM-DD, numbers without units).
- The first filter's join is ignored. Use "or" only when the user says or.
- For relative dates ("last month", "in 2025") compute absolute dates from today's date given below.
- Match the sample values' spelling and case for enum-like columns.
- If something can't be expressed with these filters, leave it out and say so in note.`

// FiltersFromText asks the model for filters and keeps only the valid ones.
func (a *Assistant) FiltersFromText(ctx context.Context, table string, cols []types.GraphColumn, samples map[string][]string, today, request string) (GridIntent, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Today: %s\nTable: %s\nColumns:\n", today, table)
	known := map[string]bool{}
	for _, c := range cols {
		known[c.Name] = true
		fmt.Fprintf(&b, "- %s %s", c.Name, c.Type)
		if s := samples[c.Name]; len(s) > 0 {
			fmt.Fprintf(&b, " (e.g. %s)", strings.Join(s, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("Request: " + request)

	out, err := a.complete(ctx, filterPrompt, b.String())
	if err != nil {
		return GridIntent{}, err
	}
	var in GridIntent
	if err := json.Unmarshal([]byte(extractJSON(out)), &in); err != nil {
		return GridIntent{}, fmt.Errorf("the model did not return valid JSON: %w", err)
	}
	valid := in.Filters[:0]
	for _, f := range in.Filters {
		if !known[f.Col] || !allowedOps[f.Op] {
			continue
		}
		if f.Join != "or" {
			f.Join = "and"
		}
		valid = append(valid, f)
	}
	in.Filters = valid
	if !known[in.Sort] {
		in.Sort = ""
	}
	if in.Dir != "desc" {
		in.Dir = "asc"
	}
	return in, nil
}

// extractJSON returns the first {...} object in s, tolerating code fences.
func extractJSON(s string) string {
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end < start {
		return s
	}
	return s[start : end+1]
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
