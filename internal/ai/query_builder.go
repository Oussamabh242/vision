package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/tmc/langchaingo/agents"
	"github.com/tmc/langchaingo/chains"
)

func BuildSQLFromNaturalLanguage(
	ctx context.Context,
	executor *agents.Executor,
	slug string,
	userRequest string,
) (string, error) {
	if executor == nil {
		return "", fmt.Errorf("ai executor is nil")
	}
	if strings.TrimSpace(slug) == "" {
		return "", fmt.Errorf("slug is required")
	}
	if strings.TrimSpace(userRequest) == "" {
		return "", fmt.Errorf("user request is required")
	}

	result, err := chains.Run(ctx, executor, BuildSQLBuilderInput(slug, userRequest))
	if err != nil {
		return "", fmt.Errorf("failed to build sql: %w", err)
	}

	sql := sanitizeSQLResponse(result)
	if sql == "" {
		return "", fmt.Errorf("model returned empty sql")
	}

	return sql, nil
}

func sanitizeSQLResponse(s string) string {
	trimmed := strings.TrimSpace(s)
	trimmed = strings.TrimPrefix(trimmed, "```sql")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	return strings.TrimSpace(trimmed)
}
