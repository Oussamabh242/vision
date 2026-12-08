package views

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/handlers/shared"
	"github.com/Oussamabh242/vision/internal/databases/types"
)

// Shell is the frame around every connection page.
type Shell struct {
	Title       string
	Conn        shared.DatabaseConn
	Conns       []shared.DatabaseConn
	Tables      []types.TableItem
	ActiveTable string
	// Section is overview, data, schema, sql or erd.
	Section   string
	AIEnabled bool
	Dialect   string
}

func (s Shell) HasConn() bool { return s.Conn.Slug != "" }

// PaletteJSON feeds the command palette.
func (s Shell) PaletteJSON() string {
	type item struct {
		Kind  string `json:"kind"`
		Label string `json:"label"`
		Hint  string `json:"hint,omitempty"`
		URL   string `json:"url"`
	}
	items := []item{}
	slug := s.Conn.Slug
	if slug != "" {
		items = append(items,
			item{"nav", "Overview", s.Conn.ConnectionName, "/connections/" + slug},
			item{"nav", "SQL editor", "Write and run queries", "/connections/" + slug + "/sql"},
			item{"nav", "ER diagram", "Explore tables and relations", "/connections/" + slug + "/erd"},
		)
		for _, t := range s.Tables {
			hint := "table"
			if t.IsView() {
				hint = "view"
			}
			items = append(items,
				item{"table", t.Name, hint, fmt.Sprintf("/connections/%s/tables/%s", slug, t.Name)},
				item{"schema", t.Name + " · structure", hint + " structure", fmt.Sprintf("/connections/%s/tables/%s/schema", slug, t.Name)},
			)
		}
	}
	for _, c := range s.Conns {
		if c.Slug == slug {
			continue
		}
		items = append(items, item{"conn", "Switch to " + c.ConnectionName, c.DbType.String() + " · " + c.Env, "/connections/" + c.Slug})
	}
	items = append(items, item{"nav", "All connections", "Home", "/"}, item{"nav", "New connection", "Add a database", "/?new=1"})
	b, _ := json.Marshal(items)
	return string(b)
}

func Initials(name string) string {
	fields := strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '-' || r == '_' || r == '.' })
	out := ""
	for _, f := range fields {
		out += strings.ToUpper(string([]rune(f)[:1]))
		if len([]rune(out)) == 2 {
			break
		}
	}
	if out == "" {
		return "?"
	}
	return out
}

// ConnColor picks a stable accent for a connection.
func ConnColor(c shared.DatabaseConn) string {
	if c.Color != "" {
		return c.Color
	}
	if c.IsProduction() {
		return "#f43f5e"
	}
	palette := []string{"#8b5cf6", "#06b6d4", "#10b981", "#f59e0b", "#3b82f6", "#ec4899", "#14b8a6", "#a855f7"}
	h := 0
	for _, r := range c.Slug {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return palette[h%len(palette)]
}

func EnvBadge(env string) string {
	switch env {
	case "production":
		return "badge-error"
	case "staging":
		return "badge-warning"
	case "development":
		return "badge-info"
	}
	return "badge-ghost"
}

// Count formats row counts: 1234567 -> "1.2M", estimates get a "~".
func Count(n int64, estimated bool) string {
	if n < 0 {
		return "—"
	}
	prefix := ""
	if estimated && n > 0 {
		prefix = "~"
	}
	switch {
	case n >= 1_000_000_000:
		return prefix + trimZero(fmt.Sprintf("%.1f", float64(n)/1e9)) + "B"
	case n >= 1_000_000:
		return prefix + trimZero(fmt.Sprintf("%.1f", float64(n)/1e6)) + "M"
	case n >= 10_000:
		return prefix + trimZero(fmt.Sprintf("%.1f", float64(n)/1e3)) + "k"
	}
	return prefix + Thousands(n)
}

func trimZero(s string) string { return strings.TrimSuffix(s, ".0") }

func Thousands(n int64) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func Bytes(n int64) string {
	if n < 0 {
		return "—"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return trimZero(fmt.Sprintf("%.1f", f)) + " " + units[i]
}

func JSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
