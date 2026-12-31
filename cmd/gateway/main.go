package main

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/manyashukla-1218/llm-gateway/internal/config"
)

func main() {
	cfg := config.Load()
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	addr := ":" + cfg.Port
	log.Printf("Gateway running on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
