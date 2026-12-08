// Package ai turns natural language into SQL and explains or repairs queries.
// It makes one model call per request, with a compact schema summary as
// context, so it works with any chat model langchaingo supports.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Oussamabh242/vision/internal/env"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/anthropic"
	"github.com/tmc/langchaingo/llms/ollama"
	"github.com/tmc/langchaingo/llms/openai"
)

var ErrDisabled = errors.New("AI is not configured: set AI_PROVIDER and its key in .env (see README)")

type Assistant struct {
	llm      llms.Model
	Provider string
	Model    string
}

// New builds an assistant from the environment. It returns a disabled
// assistant (never nil) when no provider is configured.
func New(e *env.Env) (*Assistant, error) {
	provider := e.AIProvider
	if provider == "" {
		switch {
		case e.BaseURL != "" && e.ApiKey != "":
			provider = "azure"
		case e.AnthropicKey != "":
			provider = "anthropic"
		case e.OpenAIKey != "":
			provider = "openai"
		case e.OllamaURL != "":
			provider = "ollama"
		default:
			return &Assistant{}, nil
		}
	}
	model := e.AIModelOverride
	if model == "" {
		model = e.Model
	}

	a := &Assistant{Provider: provider}
	var err error
	switch provider {
	case "azure":
		a.llm, err = openai.New(
			openai.WithToken(e.ApiKey),
			openai.WithBaseURL(e.BaseURL),
			openai.WithAPIVersion(e.Version),
			openai.WithModel(model),
			openai.WithAPIType(openai.APITypeAzure),
		)
	case "openai":
		if model == "" {
			model = "gpt-4.1-mini"
		}
		opts := []openai.Option{openai.WithToken(e.OpenAIKey), openai.WithModel(model)}
		if e.OpenAIBaseURL != "" {
			opts = append(opts, openai.WithBaseURL(e.OpenAIBaseURL))
		}
		a.llm, err = openai.New(opts...)
	case "anthropic":
		if model == "" {
			model = "claude-sonnet-5-5"
		}
		a.llm, err = anthropic.New(anthropic.WithToken(e.AnthropicKey), anthropic.WithModel(model))
	case "ollama":
		if model == "" {
			model = "llama3.1"
		}
		opts := []ollama.Option{ollama.WithModel(model)}
		if e.OllamaURL != "" {
			opts = append(opts, ollama.WithServerURL(e.OllamaURL))
		}
		a.llm, err = ollama.New(opts...)
	default:
		return &Assistant{}, fmt.Errorf("unknown AI_PROVIDER %q", provider)
	}
	if err != nil {
		return &Assistant{}, fmt.Errorf("failed to initialize %s llm: %w", provider, err)
	}
	a.Model = model
	return a, nil
}

func (a *Assistant) Enabled() bool { return a != nil && a.llm != nil }

func (a *Assistant) complete(ctx context.Context, system, user string) (string, error) {
	if !a.Enabled() {
		return "", ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	resp, err := a.llm.GenerateContent(ctx, []llms.MessageContent{
		llms.TextParts(llms.ChatMessageTypeSystem, system),
		llms.TextParts(llms.ChatMessageTypeHuman, user),
	}, llms.WithTemperature(0.1), llms.WithMaxTokens(2000))
	if err != nil {
		return "", fmt.Errorf("%s: %w", a.Provider, err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("%s returned no answer", a.Provider)
	}
	return strings.TrimSpace(resp.Choices[0].Content), nil
}

// GenerateSQL drafts one query for request. current, if set, is the query in
// the editor, so requests like "only last month" can refine it.
func (a *Assistant) GenerateSQL(ctx context.Context, dialect, schema, request, current string) (string, error) {
	user := "Database schema:\n" + schema + "\n\nRequest: " + request
	if strings.TrimSpace(current) != "" {
		user += "\n\nThe editor currently contains this query. If the request refines it, return the refined query:\n" + current
	}
	out, err := a.complete(ctx, generatePrompt(dialect), user)
	if err != nil {
		return "", err
	}
	sql := sanitizeSQL(out)
	if sql == "" {
		return "", fmt.Errorf("the model returned an empty query")
	}
	return sql, nil
}

func (a *Assistant) ExplainSQL(ctx context.Context, dialect, schema, query string) (string, error) {
	return a.complete(ctx, explainPrompt(dialect), "Database schema:\n"+schema+"\n\nQuery:\n"+query)
}

// FixSQL repairs query given the database error it produced.
func (a *Assistant) FixSQL(ctx context.Context, dialect, schema, query, dbError string) (string, error) {
	out, err := a.complete(ctx, fixPrompt(dialect), "Database schema:\n"+schema+"\n\nQuery:\n"+query+"\n\nError:\n"+dbError)
	if err != nil {
		return "", err
	}
	return sanitizeSQL(out), nil
}

// Insights answers a question about a result set the user is looking at.
func (a *Assistant) Insights(ctx context.Context, query, question, resultCSV string) (string, error) {
	user := "Query:\n" + query + "\n\nResult (CSV, possibly truncated):\n" + resultCSV + "\n\nQuestion: " + question
	return a.complete(ctx, insightsPrompt, user)
}

func sanitizeSQL(s string) string {
	trimmed := strings.TrimSpace(s)
	if i := strings.Index(trimmed, "```"); i >= 0 {
		rest := trimmed[i+3:]
		rest = strings.TrimPrefix(rest, "sql")
		rest = strings.TrimPrefix(rest, "SQL")
		if j := strings.Index(rest, "```"); j >= 0 {
			rest = rest[:j]
		}
		trimmed = rest
	}
	return strings.TrimSpace(trimmed)
}
