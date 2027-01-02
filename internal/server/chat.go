package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/middleware"
	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
	"github.com/manyashukla-1218/llm-gateway/internal/store"
)

const (
	maxBodyBytes = 1 << 20 // 1 MB

	// statusClientClosed is the (unofficial) status that is recorded when the client left before an answer was sent.
	statusClientClosed = 499
)

// Chatter is anything that can answer a chat request (the router, or a fake in tests).
type Chatter interface {
	Chat(ctx context.Context, req provider.ChatRequest) (router.Result, error)
	ChatStream(ctx context.Context, req provider.ChatRequest, emit provider.StreamFunc) (router.Result, error)
}

// Recorder saves usage records (the store, or a fake in tests). Record must not block.
type Recorder interface {
	Record(store.Record)
}

// chatRequest is the JSON body of POST /v1/chat.
type chatRequest struct {
	provider.ChatRequest
	Stream bool `json:"stream"`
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

// ChatHandler handles POST /v1/chat without saving usage records.
func ChatHandler(c Chatter) http.HandlerFunc {
	return ChatHandlerWithRecorder(c, nil)
}

// ChatHandlerWithRecorder handles POST /v1/chat and saves one usage record per request.
// With "stream": true the answer is sent as Server-Sent Events. A nil recorder disables recording.
func ChatHandlerWithRecorder(c Chatter, rec Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		user := middleware.UserFromContext(r.Context())

		// save writes one usage record. It never blocks and does nothing without a recorder.
		save := func(status int, stream bool, res router.Result) {
			if rec == nil {
				return
			}
			name := res.Response.Provider
			if name == "" {
				name = "none"
			}
			rec.Record(store.Record{
				Time:         start,
				User:         user,
				Provider:     name,
				Model:        res.Response.Model,
				Status:       status,
				Stream:       stream,
				FallbackUsed: status < 400 && len(res.Failed) > 0,
				LatencyMS:    time.Since(start).Milliseconds(),
				InputTokens:  res.Response.InputTokens,
				OutputTokens: res.Response.OutputTokens,
			})
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
			save(http.StatusBadRequest, false, router.Result{})
			return
		}
		if msg := validate(req.ChatRequest); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": msg})
			save(http.StatusBadRequest, req.Stream, router.Result{})
			return
		}

		if req.Stream {
			status, res := streamChat(w, r, c, req.ChatRequest)
			save(status, true, res)
			return
		}

		res, err := c.Chat(r.Context(), req.ChatRequest)
		if err != nil {
			slog.Error("chat failed", "error", err)
			writeBadGateway(w, res)
			save(http.StatusBadGateway, false, res)
			return
		}

		w.Header().Set("X-Provider", res.Response.Provider)
		writeJSON(w, http.StatusOK, toChatResponse(res))
		save(http.StatusOK, false, res)
	}
}

// streamChat sends the answer as Server-Sent Events:
//
//	data: {"delta":"..."}          one event per piece of text
//	event: done                    the final event, with provider, usage and fallback info
//	event: error                   sent if the stream breaks after data was already sent
//
// The response headers are written only when the first piece arrives. Until then a failure can still
// be answered with a normal JSON error, and the router can still fall back to another provider.
// It returns the status to record and the result of the router.
func streamChat(w http.ResponseWriter, r *http.Request, c Chatter, req provider.ChatRequest) (int, router.Result) {
	rc := http.NewResponseController(w)
	started := false

	start := func() {
		if started {
			return
		}
		started = true
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // stops proxies such as nginx from buffering the stream
		w.WriteHeader(http.StatusOK)
	}

	emit := func(delta string) error {
		start()
		if err := writeEvent(w, "", map[string]string{"delta": delta}); err != nil {
			return err
		}
		return rc.Flush()
	}

	res, err := c.ChatStream(r.Context(), req, emit)
	if err != nil {
		if started {
			slog.Error("stream interrupted", "error", err)
			writeEvent(w, "error", map[string]string{"error": "stream interrupted"})
			rc.Flush()
			return http.StatusBadGateway, res
		}
		if r.Context().Err() != nil {
			return statusClientClosed, res // the client went away, nobody is listening
		}
		slog.Error("chat failed", "error", err)
		writeBadGateway(w, res)
		return http.StatusBadGateway, res
	}

	start()
	writeEvent(w, "done", toChatResponse(res))
	rc.Flush()
	return http.StatusOK, res
}

func toChatResponse(res router.Result) chatResponse {
	failed := res.Failed
	if failed == nil {
		failed = []string{}
	}
	return chatResponse{
		Provider: res.Response.Provider,
		Model:    res.Response.Model,
		Content:  res.Response.Content,
		Usage: usage{
			InputTokens:  res.Response.InputTokens,
			OutputTokens: res.Response.OutputTokens,
		},
		Fallback: fallback{Used: len(failed) > 0, Failed: failed},
	}
}

// writeBadGateway answers 502 without revealing the internal errors of the providers.
func writeBadGateway(w http.ResponseWriter, res router.Result) {
	tried := res.Failed
	if tried == nil {
		tried = []string{}
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{
		"error": "all providers failed",
		"tried": tried,
	})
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

// writeEvent writes one Server-Sent Event. An empty event name means a plain "message" event.
func writeEvent(w io.Writer, event string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if event != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", event); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", data)
	return err
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
