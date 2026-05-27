package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Oussamabh242/vision/internal/databases/manager"
)

type GetSampleDataTool struct {
	Manager *manager.Manager
}

func NewGetSampleDataTool(mgr *manager.Manager) GetSampleDataTool {
	return GetSampleDataTool{Manager: mgr}
}

func (t GetSampleDataTool) Name() string {
	return "get_sample_data"
}

func (t GetSampleDataTool) Description() string {
	return `Get sample rows for one table (small preview).
Input must be JSON: {"slug":"<connection-slug>","table":"<table-name>"}.
You may also use "table_name" instead of "table".
Returns JSON like: {"slug":"...","table":"orders","sample_data":"[...]"}.
Use this to inspect example records before writing final SQL.`
}

func (t GetSampleDataTool) Call(ctx context.Context, args string) (string, error) {
	_ = ctx
	if t.Manager == nil {
		return "", errors.New("get_sample_data: manager is not configured")
	}

	slug, tableName, err := parseTableScopedArgs(args, "get_sample_data")
	if err != nil {
		return "", err
	}

	sampleData, err := t.Manager.GetSampleData(slug, tableName)
	if err != nil {
		return "", fmt.Errorf("get_sample_data failed: %w", err)
	}

	out, err := json.Marshal(map[string]any{
		"slug":        slug,
		"table":       tableName,
		"sample_data": sampleData,
	})
	if err != nil {
		return "", fmt.Errorf("get_sample_data: failed to marshal response: %w", err)
	}
	return string(out), nil
}
