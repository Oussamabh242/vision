package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/manager"
)

type GetTableJSONSchemaTool struct {
	Manager *manager.Manager
}

func NewGetTableJSONSchemaTool(mgr *manager.Manager) GetTableJSONSchemaTool {
	return GetTableJSONSchemaTool{Manager: mgr}
}

func (t GetTableJSONSchemaTool) Name() string {
	return "get_table_json_schema"
}

func (t GetTableJSONSchemaTool) Description() string {
	return `Get the JSON schema for one specific table.
Input must be JSON: {"slug":"<connection-slug>","table":"<table-name>"}.
You may also use "table_name" instead of "table".
Returns JSON like: {"slug":"...","table":"users","json_schema":"{...}"}.
Use this before generating SQL if you need exact columns/types.`
}

func (t GetTableJSONSchemaTool) Call(ctx context.Context, args string) (string, error) {
	_ = ctx
	if t.Manager == nil {
		return "", errors.New("get_table_json_schema: manager is not configured")
	}

	slug, tableName, err := parseTableScopedArgs(args, "get_table_json_schema")
	if err != nil {
		return "", err
	}

	schema, err := t.Manager.GetTableJsonSchema(slug, tableName)
	if err != nil {
		return "", fmt.Errorf("get_table_json_schema failed: %w", err)
	}

	out, err := json.Marshal(map[string]any{
		"slug":        slug,
		"table":       tableName,
		"json_schema": schema,
	})
	if err != nil {
		return "", fmt.Errorf("get_table_json_schema: failed to marshal response: %w", err)
	}
	return string(out), nil
}

func parseTableScopedArgs(args, toolName string) (slug string, tableName string, err error) {
	parsed, err := parseToolArgs(args)
	if err != nil {
		return "", "", fmt.Errorf("%s: invalid args: %w", toolName, err)
	}

	slug = firstString(parsed, "slug", "connection_slug", "connection", "db_slug")
	tableName = firstString(parsed, "table", "table_name", "tablename")

	if strings.TrimSpace(slug) == "" {
		return "", "", fmt.Errorf("%s: missing required field 'slug'", toolName)
	}
	if strings.TrimSpace(tableName) == "" {
		return "", "", fmt.Errorf("%s: missing required field 'table'", toolName)
	}

	return slug, tableName, nil
}
