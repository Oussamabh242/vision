package sqlite

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func stringify(val any) string {
	if val == nil {
		return "NULL"
	}
	if s, ok := val.(string); ok {
		return s
	}
	if b, ok := val.([]byte); ok {
		return string(b)
	}
	if t, ok := val.(time.Time); ok {
		return t.Format(time.RFC3339)
	}
	return fmt.Sprintf("%v", val)
}

func normalizeType(dbType string) string {
	return strings.ToUpper(strings.TrimSpace(dbType))
}

func convertFormValue(strVal, dbType string) (any, error) {
	if strings.TrimSpace(strVal) == "" {
		return nil, nil
	}
	return convertToType(strVal, dbType)
}

func convertToType(strVal, dbType string) (any, error) {
	t := normalizeType(dbType)

	switch {
	case strings.Contains(t, "INT"):
		return strconv.ParseInt(strVal, 10, 64)
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB"):
		return strconv.ParseFloat(strVal, 64)
	case strings.Contains(t, "BOOL"):
		return strconv.ParseBool(strVal)
	default:
		return strVal, nil
	}
}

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
		return "LIKE", nil
	default:
		return "", fmt.Errorf("unsupported operator: %s", op)
	}
}
