package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/config"
	"github.com/manyashukla-1218/llm-gateway/internal/middleware"
	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
	"github.com/manyashukla-1218/llm-gateway/internal/server"
	"github.com/manyashukla-1218/llm-gateway/internal/store"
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

	st, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("open database %q: %v", cfg.DatabasePath, err)
	}
	log.Printf("usage database: %s", cfg.DatabasePath)

	rt := router.New(60*time.Second, providers...)
	chatLimiter := middleware.NewRateLimiter(cfg.RateLimitPerMin, cfg.RateLimitBurst)
	usageLimiter := middleware.NewRateLimiter(60, 10) // usage checks must not use up the chat quota

	mux := http.NewServeMux()

	// Public: deploy hosts and uptime checks call this without a key.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// Protected: auth first (so we know the user), then the per-user rate limit.
	mux.Handle("POST /v1/chat", middleware.Chain(
		server.ChatHandlerWithRecorder(rt, st),
		middleware.Auth(cfg.GatewayKeys),
		chatLimiter.Middleware,
	))
	mux.Handle("GET /v1/usage", middleware.Chain(
		server.UsageHandler(st),
		middleware.Auth(cfg.GatewayKeys),
		usageLimiter.Middleware,
	))

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           middleware.Logging(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Ctrl+C or a stop signal from the host cancels this context.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("Gateway running on %s", srv.Addr)
		serverErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		// The server stopped by itself, for example because the port is already in use.
		st.Close()
		log.Fatalf("server error: %v", err)
	case <-ctx.Done():
		log.Println("shutting down: finishing running requests")
	}

	// Stop accepting new requests and give running ones (including streams) time to finish.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown did not finish: %v", err)
	}

	// Only now is it safe to close the store: no handler can record anything any more.
	if err := st.Close(); err != nil {
		log.Printf("close database: %v", err)
	}
	log.Println("stopped")
}
