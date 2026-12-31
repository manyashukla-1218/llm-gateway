package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
)

const maxBodyBytes = 1 << 20 // 1 MB

// Chatter is anything that can answer a chat request (the router, or a fake in tests).
type Chatter interface {
	Chat(ctx context.Context, req provider.ChatRequest) (router.Result, error)
}

type chatResponse struct {
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Content  string   `json:"content"`
	Usage    usage    `json:"usage"`
	Fallback fallback `json:"fallback"`
}

type usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type fallback struct {
	Used   bool     `json:"used"`
	Failed []string `json:"failed"`
}

// ChatHandler handles POST /v1/chat.
func ChatHandler(c Chatter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

		var req provider.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
			return
		}
		if msg := validate(req); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": msg})
			return
		}

		res, err := c.Chat(r.Context(), req)
		failed := res.Failed
		if failed == nil {
			failed = []string{}
		}
		if err != nil {
			slog.Error("chat failed", "error", err)
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": "all providers failed",
				"tried": failed,
			})
			return
		}

		w.Header().Set("X-Provider", res.Response.Provider)
		writeJSON(w, http.StatusOK, chatResponse{
			Provider: res.Response.Provider,
			Model:    res.Response.Model,
			Content:  res.Response.Content,
			Usage: usage{
				InputTokens:  res.Response.InputTokens,
				OutputTokens: res.Response.OutputTokens,
			},
			Fallback: fallback{Used: len(failed) > 0, Failed: failed},
		})
	}
}

func validate(req provider.ChatRequest) string {
	if len(req.Messages) == 0 {
		return "messages must not be empty"
	}
	for i, m := range req.Messages {
		switch m.Role {
		case "system", "user", "assistant":
		default:
			return fmt.Sprintf("messages[%d]: role must be system, user or assistant", i)
		}
		if strings.TrimSpace(m.Content) == "" {
			return fmt.Sprintf("messages[%d]: content must not be empty", i)
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
