package config

import (
	"os"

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
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
