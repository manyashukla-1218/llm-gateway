package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/middleware"
	"github.com/manyashukla-1218/llm-gateway/internal/store"
)

const (
	defaultUsageWindow = 24 * time.Hour
	minUsageWindow     = time.Minute
	maxUsageWindow     = 30 * 24 * time.Hour
)

// UsageReader returns usage totals (the store, or a fake in tests).
type UsageReader interface {
	Summary(ctx context.Context, since time.Time, user string) (store.Summary, error)
}

type usageResponse struct {
	User   string `json:"user"`
	Window string `json:"window"`
	store.Summary
}

// UsageHandler handles GET /v1/usage. Every user sees only their own usage.
// The optional query parameter "window" sets how far back to look, for example ?window=2h (default 24h).
func UsageHandler(u UsageReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if user == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing or invalid API key"})
			return
		}

		window := defaultUsageWindow
		if raw := r.URL.Query().Get("window"); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d < minUsageWindow || d > maxUsageWindow {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": "window must be a duration between 1m and 720h, for example 24h",
				})
				return
			}
			window = d
		}

		sum, err := u.Summary(r.Context(), time.Now().Add(-window), user)
		if err != nil {
			slog.Error("usage summary failed", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not read usage"})
			return
		}

		writeJSON(w, http.StatusOK, usageResponse{User: user, Window: window.String(), Summary: sum})
	}
}
