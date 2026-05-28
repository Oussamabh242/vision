package adapters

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
	default:
		return "", fmt.Errorf("unsupported operator: %s", op)
	}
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
