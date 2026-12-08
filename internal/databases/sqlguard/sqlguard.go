// Package sqlguard classifies SQL text so the app can decide whether a statement
// may run on a read-only connection, needs a confirmation, or returns rows.
package sqlguard

import (
	"strings"
	"unicode"
)

type Kind string

const (
	Read  Kind = "read"
	Write Kind = "write"
	DDL   Kind = "ddl"
)

type Info struct {
	Kind Kind
	// Statements is the number of non-empty statements separated by ';'.
	Statements int
	// ReturnsRows is true when the (last) statement produces a row set.
	ReturnsRows bool
	// First is the leading keyword of the first statement, upper-cased.
	First string
	// Destructive is set for DELETE/UPDATE without WHERE, DROP and TRUNCATE.
	Destructive bool
}

var writeWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "UPSERT": true,
	"REPLACE": true, "COPY": true, "CALL": true, "DO": true, "LOCK": true,
	"GRANT": true, "REVOKE": true, "VACUUM": true, "REINDEX": true, "CLUSTER": true,
	"REFRESH": true, "ATTACH": true, "DETACH": true, "PRAGMA": true, "SET": true,
	"RESET": true, "DISCARD": true, "NOTIFY": true, "LISTEN": true, "IMPORT": true,
}

var ddlWords = map[string]bool{
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "RENAME": true,
	"COMMENT": true, "SECURITY": true,
}

var rowWords = map[string]bool{
	"SELECT": true, "WITH": true, "VALUES": true, "TABLE": true, "SHOW": true,
	"EXPLAIN": true, "DESCRIBE": true, "DESC": true,
}

// Classify inspects the keywords of sql, ignoring comments, string literals and
// quoted identifiers. It errs on the side of calling something a write.
func Classify(sql string) Info {
	stmts := Split(sql)
	info := Info{Kind: Read, Statements: len(stmts)}

	for i, stmt := range stmts {
		words := keywords(stmt)
		if len(words) == 0 {
			continue
		}
		if i == 0 {
			info.First = words[0]
		}
		last := i == len(stmts)-1
		returns := rowWords[words[0]]
		hasWhere, mutates := false, false
		for _, w := range words {
			if w == "DELETE" || w == "UPDATE" {
				mutates = true
			}
			switch {
			case ddlWords[w]:
				info.Kind = DDL
				if w == "DROP" || w == "TRUNCATE" {
					info.Destructive = true
				}
			case writeWords[w] && info.Kind != DDL:
				// "SET" inside UPDATE ... SET is part of a write anyway; a bare
				// SELECT never contains it outside quotes.
				info.Kind = Write
			case w == "RETURNING":
				returns = true
			case w == "WHERE":
				hasWhere = true
			case w == "FOR":
				// SELECT ... FOR UPDATE takes row locks.
			}
		}
		if mutates && !hasWhere && !containsSeq(words, "FOR", "UPDATE") {
			info.Destructive = true
		}
		// SELECT ... FOR UPDATE / FOR SHARE locks rows: treat as write.
		if words[0] == "SELECT" && containsSeq(words, "FOR", "UPDATE") {
			info.Kind = Write
		}
		if last {
			info.ReturnsRows = returns
		}
	}
	return info
}

func (i Info) IsWrite() bool { return i.Kind != Read }

func containsSeq(words []string, a, b string) bool {
	for i := 0; i+1 < len(words); i++ {
		if words[i] == a && words[i+1] == b {
			return true
		}
	}
	return false
}

// Split breaks sql into statements on semicolons outside quotes and comments.
// Empty statements are dropped.
func Split(sql string) []string {
	var out []string
	var cur strings.Builder
	s := []rune(sql)
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" && len(keywords(t)) > 0 {
			out = append(out, t)
		}
		cur.Reset()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				cur.WriteRune(s[i])
				i++
			}
			if i < len(s) {
				cur.WriteRune(s[i])
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			cur.WriteString("/*")
			i += 2
			for i < len(s) && !(s[i] == '*' && i+1 < len(s) && s[i+1] == '/') {
				cur.WriteRune(s[i])
				i++
			}
			if i < len(s) {
				cur.WriteString("*/")
				i++
			}
		case c == '\'' || c == '"' || c == '`':
			j := skipQuoted(s, i)
			cur.WriteString(string(s[i:j]))
			i = j - 1
		case c == '$':
			if j, ok := skipDollar(s, i); ok {
				cur.WriteString(string(s[i:j]))
				i = j - 1
			} else {
				cur.WriteRune(c)
			}
		case c == ';':
			flush()
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return out
}

// keywords returns the upper-cased bare words of a statement, skipping
// comments, strings and quoted identifiers.
func keywords(stmt string) []string {
	var words []string
	s := []rune(stmt)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i < len(s) && !(s[i] == '*' && i+1 < len(s) && s[i+1] == '/') {
				i++
			}
			i++
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(s, i) - 1
		case c == '$':
			if j, ok := skipDollar(s, i); ok {
				i = j - 1
			}
		case unicode.IsLetter(c) || c == '_':
			j := i
			for j < len(s) && (unicode.IsLetter(s[j]) || unicode.IsDigit(s[j]) || s[j] == '_' || s[j] == '$') {
				j++
			}
			// identifiers like schema.table: skip words preceded by '.'
			if i == 0 || s[i-1] != '.' {
				words = append(words, strings.ToUpper(string(s[i:j])))
			}
			i = j - 1
		}
	}
	return words
}

// skipQuoted returns the index just past the closing quote that matches s[i].
func skipQuoted(s []rune, i int) int {
	q := s[i]
	j := i + 1
	for j < len(s) {
		if s[j] == q {
			if j+1 < len(s) && s[j+1] == q { // doubled quote escape
				j += 2
				continue
			}
			return j + 1
		}
		if q == '\'' && s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		j++
	}
	return len(s)
}

// skipDollar handles Postgres dollar-quoted strings ($$...$$ or $tag$...$tag$).
func skipDollar(s []rune, i int) (int, bool) {
	j := i + 1
	for j < len(s) && (unicode.IsLetter(s[j]) || unicode.IsDigit(s[j]) || s[j] == '_') {
		j++
	}
	if j >= len(s) || s[j] != '$' {
		return 0, false
	}
	tag := string(s[i : j+1])
	rest := string(s[j+1:])
	idx := strings.Index(rest, tag)
	if idx < 0 {
		return len(s), true
	}
	return j + 1 + len([]rune(rest[:idx])) + len([]rune(tag)), true
}
