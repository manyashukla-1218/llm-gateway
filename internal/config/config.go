package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds all settings for the gateway.
type Config struct {
	Port         string
	GroqAPIKey   string
	GroqModel    string
	GeminiAPIKey string
	GeminiModel  string
	OllamaURL    string
	OllamaModel  string

	// GatewayKeys maps an API key to the user name it belongs to.
	GatewayKeys     map[string]string
	RateLimitPerMin int
	RateLimitBurst  int

	// DatabasePath is the SQLite file where usage is stored.
	DatabasePath string
}

// Load reads settings from the environment. A .env file is used if present.
func Load() Config {
	_ = godotenv.Load() // fine if .env does not exist (for example in production)

	return Config{
		Port:         getEnv("PORT", "8080"),
		GroqAPIKey:   os.Getenv("GROQ_API_KEY"),
		GroqModel:    getEnv("GROQ_MODEL", "openai/gpt-oss-20b"),
		GeminiAPIKey: os.Getenv("GEMINI_API_KEY"),
		GeminiModel:  getEnv("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		OllamaURL:    getEnv("OLLAMA_URL", "http://localhost:11434"),
		OllamaModel:  getEnv("OLLAMA_MODEL", "tinyllama"),

		GatewayKeys:     parseKeys(os.Getenv("GATEWAY_API_KEYS")),
		RateLimitPerMin: getEnvInt("RATE_LIMIT_PER_MINUTE", 20),
		RateLimitBurst:  getEnvInt("RATE_LIMIT_BURST", 5),

		DatabasePath: getEnv("DATABASE_PATH", "data/gateway.db"),
	}
}

// parseKeys parses "name:key,name2:key2" into a map of key to name.
// Malformed entries are skipped.
func parseKeys(raw string) map[string]string {
	keys := make(map[string]string)
	for _, entry := range strings.Split(raw, ",") {
		name, key, ok := strings.Cut(strings.TrimSpace(entry), ":")
		name, key = strings.TrimSpace(name), strings.TrimSpace(key)
		if !ok || name == "" || key == "" {
			continue
		}
		keys[key] = name
	}
	return keys
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// getEnvInt returns the positive integer in the variable, or fallback if it is missing or invalid.
func getEnvInt(key string, fallback int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
