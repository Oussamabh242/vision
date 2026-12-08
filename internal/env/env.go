package env

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Envek/godotenv"
)

type Env struct {
	// Azure OpenAI settings (kept for existing .env files).
	BaseURL string
	ApiKey  string
	Version string
	Model   string

	// AIProvider is azure, openai, anthropic or ollama. Empty picks one from
	// whichever credentials are present.
	AIProvider      string
	OpenAIKey       string
	OpenAIBaseURL   string
	AnthropicKey    string
	OllamaURL       string
	AIModelOverride string

	// Addr is the listen address. Defaults to loopback only.
	Addr string
	// DBPath is Vision's own SQLite file (saved connections, history).
	DBPath string
	// QueryTimeout bounds every query sent to a user database.
	QueryTimeout time.Duration
}

func NewEnv() *Env {
	// Best effort: load .env if present. This allows callers to only use env.NewEnv().
	_ = godotenv.Load()

	e := &Env{
		BaseURL:         getEnv("BASE_URL", ""),
		ApiKey:          getEnv("API_KEY", ""),
		Version:         getEnv("VERSION", ""),
		Model:           getEnv("MODEL", ""),
		AIProvider:      strings.ToLower(getEnv("AI_PROVIDER", "")),
		OpenAIKey:       getEnv("OPENAI_API_KEY", ""),
		OpenAIBaseURL:   getEnv("OPENAI_BASE_URL", ""),
		AnthropicKey:    getEnv("ANTHROPIC_API_KEY", ""),
		OllamaURL:       getEnv("OLLAMA_HOST", ""),
		AIModelOverride: getEnv("AI_MODEL", ""),
		Addr:            getEnv("VISION_ADDR", ""),
		DBPath:          getEnv("VISION_DB", ""),
	}
	if e.Addr == "" {
		e.Addr = "127.0.0.1:" + getEnv("PORT", "3000")
	}
	if e.DBPath == "" {
		e.DBPath = defaultDBPath()
	}
	e.QueryTimeout = 60 * time.Second
	if d, err := time.ParseDuration(getEnv("VISION_QUERY_TIMEOUT", "")); err == nil && d > 0 {
		e.QueryTimeout = d
	}
	return e
}

// defaultDBPath keeps Vision's data outside the repository, in the user's
// config directory.
func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".vision", "vision.db")
	}
	return filepath.Join(dir, "vision", "vision.db")
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return strings.TrimSpace(value)
	}
	return defaultValue
}
