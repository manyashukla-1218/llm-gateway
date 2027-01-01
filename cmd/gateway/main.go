package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/config"
	"github.com/manyashukla-1218/llm-gateway/internal/middleware"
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

	if len(cfg.GatewayKeys) == 0 {
		log.Println("warning: GATEWAY_API_KEYS is empty, /v1/chat will reject every request")
	} else {
		log.Printf("auth: %d gateway key(s) loaded", len(cfg.GatewayKeys))
	}
	log.Printf("rate limit: %d requests/minute per user, burst %d", cfg.RateLimitPerMin, cfg.RateLimitBurst)

	rt := router.New(60*time.Second, providers...)
	limiter := middleware.NewRateLimiter(cfg.RateLimitPerMin, cfg.RateLimitBurst)

	mux := http.NewServeMux()

	// Public: deploy hosts and uptime checks call this without a key.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// Protected: auth first (so we know the user), then the per-user rate limit.
	chat := middleware.Chain(
		server.ChatHandler(rt),
		middleware.Auth(cfg.GatewayKeys),
		limiter.Middleware,
	)
	mux.Handle("POST /v1/chat", chat)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           middleware.Logging(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("Gateway running on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
