package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/config"
	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
	"github.com/manyashukla-1218/llm-gateway/internal/server"
)

func main() {
	cfg := config.Load()

	// The order here is the fallback order: Groq, then Gemini, then local Ollama.
	var providers []provider.Provider
	if cfg.GroqAPIKey != "" {
		providers = append(providers, provider.NewGroq(cfg.GroqAPIKey, cfg.GroqModel))
	}
	if cfg.GeminiAPIKey != "" {
		providers = append(providers, provider.NewGemini(cfg.GeminiAPIKey, cfg.GeminiModel))
	}
	providers = append(providers, provider.NewOllama(cfg.OllamaURL, cfg.OllamaModel))

	for i, p := range providers {
		log.Printf("provider %d: %s", i+1, p.Name())
	}

	rt := router.New(60*time.Second, providers...)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.Handle("POST /v1/chat", server.ChatHandler(rt))

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("Gateway running on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
