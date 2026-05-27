package env

import (
	"os"
	"strings"

	"github.com/Envek/godotenv"
)

type Env struct {
	BaseURL string
	ApiKey  string
	Version string
	Model   string
}

func NewEnv() *Env {
	// Best effort: load .env if present. This allows callers to only use env.NewEnv().
	_ = godotenv.Load()

	return &Env{
		BaseURL: getEnv("BASE_URL", ""),
		ApiKey:  getEnv("API_KEY", ""),
		Version: getEnv("VERSION", ""),
		Model:   getEnv("MODEL", ""),
	}
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return strings.TrimSpace(value)
	}
	return defaultValue
}
