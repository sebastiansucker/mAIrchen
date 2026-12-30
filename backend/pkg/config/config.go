package config

import (
	"fmt"
	"os"
)

// Config holds all application configuration
type Config struct {
	AIProvider    string
	OpenAIAPIKey  string
	OpenAIBaseURL string
	DefaultModel  string
}

// LoadConfig loads configuration from environment variables
func LoadConfig() *Config {
	aiProvider := getEnv("AI_PROVIDER", "openai")
	
	cfg := &Config{
		AIProvider: aiProvider,
	}
	
	// Provider-specific configuration
	switch aiProvider {
	case "ollama-cloud":
		cfg.OpenAIAPIKey = getEnv("OLLAMA_API_KEY", "dummy-key")
		cfg.OpenAIBaseURL = "https://ollama.com/v1"
		cfg.DefaultModel = getEnv("OLLAMA_MODEL", "gpt-oss:120b")
	case "ollama-local":
		cfg.OpenAIAPIKey = getEnv("OLLAMA_API_KEY", "dummy-key") // needed behind an authenticating proxy, e.g. Open WebUI
		cfg.OpenAIBaseURL = getEnv("OLLAMA_BASE_URL", "http://localhost:11434/v1")
		cfg.DefaultModel = getEnv("OLLAMA_MODEL", "gemma4:latest")
	case "openai": // any OpenAI-compatible API
		cfg.OpenAIAPIKey = getEnv("OPENAI_API_KEY", "")
		cfg.OpenAIBaseURL = getEnv("OPENAI_BASE_URL", "https://api.openai.com/v1")
		cfg.DefaultModel = getEnv("OPENAI_MODEL", "gpt-4o-mini")
	default:
		// Falling back would silently send user input to an external API.
		panic(fmt.Sprintf("unknown AI_PROVIDER %q, use ollama-local, ollama-cloud or openai", aiProvider))
	}
	
	return cfg
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
