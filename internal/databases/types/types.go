package types

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TableItem is one entry in a connection's table list.
type TableItem struct {
	Name string `db:"table_name"`
	// Kind is "table" or "view".
	Kind string `db:"kind"`
	// Rows is an exact count or an estimate, see Estimated. -1 means unknown.
	Rows      int64 `db:"rows"`
	Estimated bool  `db:"estimated"`
}

func (t TableItem) IsView() bool { return t.Kind == "view" }

type Filters struct {
	Join  string `json:"join"`
	Col   string `json:"col"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type TableFilter struct {
	Skip    int
	Take    int
	Sort    string
	Dir     string
	Filters []Filters
}

type RowIdentity struct {
	Columns []string
	Values  []string
}

// FieldValue is one column assignment for an insert or update.
// Kind is "value", "null" or "default" (insert only: column is omitted).
type FieldValue struct {
	Column string
	Value  string
	Kind   string
}

type TableSchema struct {
	TableName  string
	Kind       string
	Columns    []ColumnSchema
	Indexes    []IndexSchema
	References []Reference
	DDL        string
}

type ColumnSchema struct {
	Name              string `db:"column_name"`
	DataType          string `db:"data_type"`
	IsNullable        bool   `db:"is_nullable"`
	DefaultValue      string `db:"column_default"`
	IsPrimaryKey      bool   `db:"is_primary_key"`
	IsUnique          bool   `db:"is_unique"`
	ForeignTable      string `db:"foreign_table"`
	ForeignColumn     string `db:"foreign_column"`
	ForeignConstraint string `db:"foreign_constraint"`
}

type IndexSchema struct {
	Name       string `db:"name"`
	Definition string `db:"definition"`
	IsUnique   bool   `db:"is_unique"`
	IsPrimary  bool   `db:"is_primary"`
}

// Reference is a foreign key in another table that points at this table.
type Reference struct {
	Table      string `db:"table_name"`
	Column     string `db:"column_name"`
	RefColumn  string `db:"ref_column"`
	Constraint string `db:"constraint_name"`
}

// SchemaGraph is the whole database at a glance, used by the ER diagram and the AI.
type SchemaGraph struct {
	Tables    []GraphTable `json:"tables"`
	Relations []Relation   `json:"relations"`
}

type GraphTable struct {
	Name    string        `json:"name"`
	Kind    string        `json:"kind"`
	Rows    int64         `json:"rows"`
	Columns []GraphColumn `json:"columns"`
}

type GraphColumn struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	PK       bool   `json:"pk"`
	FK       bool   `json:"fk"`
	Nullable bool   `json:"nullable"`
}

type Relation struct {
	Name       string `json:"name"`
	FromTable  string `json:"fromTable"`
	FromColumn string `json:"fromColumn"`
	ToTable    string `json:"toTable"`
	ToColumn   string `json:"toColumn"`
}

// Cell is one value in a result set. Null distinguishes SQL NULL from the text "NULL".
type Cell struct {
	V    string `json:"v"`
	Null bool   `json:"null,omitempty"`
}

func (c Cell) JSONValue() any {
	if c.Null {
		return nil
	}
	return c.V
}

type ResultSet struct {
	Columns     []string
	ColumnTypes []string
	Rows        [][]Cell
	// HasRows is false for statements that don't return a row set (UPDATE, DDL, ...).
	HasRows      bool
	RowsAffected int64
	Truncated    bool
	Duration     time.Duration
}

type ExecOptions struct {
	// ReadOnly runs the statement in a read-only transaction.
	ReadOnly bool
	// DryRun executes inside a transaction that is always rolled back.
	DryRun  bool
	MaxRows int
}

// Stats is the connection overview.
type Stats struct {
	Engine      string
	Version     string
	Database    string
	SizeBytes   int64
	TableCount  int
	ViewCount   int
	IndexCount  int
	CacheHit    float64 // 0..1, -1 when unknown
	Connections int     // -1 when unknown
	Largest     []TableSize
	Activity    []Activity
}

type TableSize struct {
	Name       string `db:"name"`
	TotalBytes int64  `db:"total_bytes"`
	IndexBytes int64  `db:"index_bytes"`
	Rows       int64  `db:"rows"`
}

type Activity struct {
	PID      int64  `db:"pid"`
	User     string `db:"usename"`
	App      string `db:"application_name"`
	State    string `db:"state"`
	Query    string `db:"query"`
	Duration string `db:"duration"`
	Waiting  string `db:"wait_event"`
}

func ParseFilter(input string) (Filters, error) {
	jsonStr := strings.TrimSpace(input)
	if jsonStr == "" {
		return Filters{}, fmt.Errorf("empty filter input")
	}

	var filter Filters
	err := json.Unmarshal([]byte(jsonStr), &filter)
	if err != nil {
		return Filters{}, err
	}

	return filter, nil
}

func ParseFilters(input []string) ([]Filters, error) {

	var filters []Filters
	for _, str := range input {
		if strings.TrimSpace(str) == "" {
			continue
		}
		f, err := ParseFilter(str)
		if err != nil {
			return nil, fmt.Errorf("failed to parse filter: %w", err)
		}
		filters = append(filters, f)
	}

	return filters, nil
}

// NormalizeJoin returns the SQL keyword joining filter idx to the previous one.
func NormalizeJoin(idx int, join string) (string, error) {
	j := strings.ToUpper(strings.TrimSpace(join))
	if idx == 0 {
		return "WHERE", nil
	}
	switch j {
	case "", "WHERE", "AND":
		return "AND", nil
	case "OR":
		return "OR", nil
	}
	return "", fmt.Errorf("unsupported filter join: %s", join)
}

// NormalizeDir whitelists a sort direction.
func NormalizeDir(dir string) string {
	if strings.EqualFold(strings.TrimSpace(dir), "desc") {
		return "DESC"
	}
	return "ASC"
}

// ColumnProfile summarizes one column's values.
type ColumnProfile struct {
	Column   string
	Type     string
	Total    int64
	Nulls    int64
	Distinct int64
	Min      string
	Max      string
	// Sampled is set when the profile was computed on a sample of the table.
	Sampled bool
	Top     []ValueCount
	// Histogram is filled for numeric columns.
	Histogram []Bucket
}

type ValueCount struct {
	Value string `db:"value"`
	Null  bool   `db:"is_null"`
	Count int64  `db:"n"`
}

type Bucket struct {
	Label string
	From  float64 `db:"lo"`
	To    float64 `db:"hi"`
	Count int64   `db:"n"`
}

// Health is the list of advisor findings for a database.
type Health struct {
	Supported bool
	Findings  []Finding
}

type Finding struct {
	// Kind groups findings: unused_index, duplicate_index, missing_fk_index, seq_scans, bloat, no_pk.
	Kind     string
	Severity string // high, medium, low
	Table    string
	Title    string
	Detail   string
	// Fix is suggested SQL; it is never run automatically.
	Fix string
}
