package types

import (
	"encoding/json"
	"fmt"
	"strings"
)

type TableItem struct {
	Name string `db:"table_name"`
	Rows int
}

type QueryParams struct {
	Sort string
	Dir  string

	Page int
	Size int
}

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

type TableSchema struct {
	TableName string
	Columns   []ColumnSchema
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
		f, err := ParseFilter(str)
		if err != nil {
			return nil, fmt.Errorf("failed to parse filter: %w", err)
		}
		filters = append(filters, f)
	}

	return filters, nil
}
