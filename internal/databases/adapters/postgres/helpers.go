package postgres

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func convertOpToSQL(op string) (string, error) {
	switch op {
	case "equals":
		return "=", nil
	case "in":
		return "IN", nil
	case "lt":
		return "<", nil
	case "lte":
		return "<=", nil
	case "gt":
		return ">", nil
	case "gte":
		return ">=", nil
	case "contains":
		return "ILIKE", nil

	default:
		return "", fmt.Errorf("unsupported operator: %s", op)
	}
}

func makeClause(join, col, op, placeholder, colType string) (string, error) {

	op, err := convertOpToSQL(op)
	if err != nil {
		return "", err
	}

	if colType == "TIMESTAMP" {
		return fmt.Sprintf(` %s "%s"  >= %s`, join, col, placeholder), nil
	}

	if op == "ILIKE" {
		return fmt.Sprintf(` %s "%s" %s '%%' || %s || '%%'`, join, col, op, placeholder), nil
	}

	if op == "IN" {
		return fmt.Sprintf(` %s "%s" %s (%s)`, join, col, op, placeholder), nil
	}

	return fmt.Sprintf(` %s "%s" %s %s`, join, col, op, placeholder), nil
}

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func convertFormValue(strVal, dbType string) (any, error) {
	if strings.TrimSpace(strVal) == "" {
		return nil, nil
	}
	return convertToType(strVal, dbType)
}

func convertToType(strVal, dbType string) (any, error) {
	switch strings.ToUpper(dbType) {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "INT4":
		return strconv.ParseInt(strVal, 10, 64)
	case "FLOAT", "DOUBLE", "REAL":
		return strconv.ParseFloat(strVal, 64)
	case "BOOLEAN", "BOOL":
		return strconv.ParseBool(strVal)
	case "TIMESTAMP", "DATETIME":
		return time.Parse(time.RFC3339, strVal)
	default:
		return strVal, nil // treat as string
	}
}
