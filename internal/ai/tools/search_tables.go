package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Oussamabh242/vision/internal/databases/manager"
)

type SearchTablesTool struct {
	Manager *manager.Manager
}

func NewSearchTablesTool(mgr *manager.Manager) SearchTablesTool {
	return SearchTablesTool{Manager: mgr}
}

func (t SearchTablesTool) Name() string {
	return "search_tables"
}

func (t SearchTablesTool) Description() string {
	return `Search tables for a connected database.
	Input must be a JSON object: {"slug":"<connection-slug>","query":"<natural language or keyword>"}.
	The slug field is required. The query field is optional: pass an empty string to list tables broadly.
Returns a JSON object with matched table names, for example: {"tables":["users","orders"]}.
Use this tool first when you need to discover which table to inspect.`
}

func (t SearchTablesTool) Call(ctx context.Context, args string) (string, error) {
	_ = ctx
	if t.Manager == nil {
		return "", errors.New("search_tables: manager is not configured")
	}

	slug, query, err := parseSearchTablesArgs(args)
	if err != nil {
		return "", err
	}

	tables, err := t.Manager.SearchTables(slug, query)
	if err != nil {
		return "", fmt.Errorf("search_tables failed: %w", err)
	}

	out, err := json.Marshal(map[string]any{
		"slug":   slug,
		"query":  query,
		"tables": tables,
		"count":  len(tables),
	})
	if err != nil {
		return "", fmt.Errorf("search_tables: failed to marshal response: %w", err)
	}
	return string(out), nil
}

func parseSearchTablesArgs(args string) (slug string, query string, err error) {
	parsed, err := parseToolArgs(args)
	if err != nil {
		return "", "", fmt.Errorf("search_tables: invalid args: %w", err)
	}

	slug = firstString(parsed, "slug", "connection_slug", "connection", "db_slug")
	query = firstString(parsed, "query", "q", "search")

	if strings.TrimSpace(slug) == "" {
		return "", "", errors.New("search_tables: missing required field 'slug'")
	}

	// query is intentionally optional; empty string means broad listing.
	return slug, strings.TrimSpace(query), nil
}
