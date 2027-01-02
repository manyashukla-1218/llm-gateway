package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
)

// fakeChatter answers with fixed values. In streaming mode it emits pieces first, then returns res and err.
type fakeChatter struct {
	res    router.Result
	err    error
	pieces []string
}

func (f fakeChatter) Chat(ctx context.Context, req provider.ChatRequest) (router.Result, error) {
	return f.res, f.err
}

func (f fakeChatter) ChatStream(ctx context.Context, req provider.ChatRequest, emit provider.StreamFunc) (router.Result, error) {
	for _, p := range f.pieces {
		if err := emit(p); err != nil {
			return f.res, err
		}
	}
	return f.res, f.err
}

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	validBody  = `{"messages":[{"role":"user","content":"hi"}]}`
	streamBody = `{"messages":[{"role":"user","content":"hi"}],"stream":true}`
)

func TestChatSuccessWithFallback(t *testing.T) {
	h := ChatHandler(fakeChatter{res: router.Result{
		Response: provider.ChatResponse{Provider: "gemini", Model: "m", Content: "hello", InputTokens: 2, OutputTokens: 3},
		Failed:   []string{"groq"},
	}})

	rec := post(h, validBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Provider") != "gemini" {
		t.Errorf("X-Provider = %q", rec.Header().Get("X-Provider"))
	}

	var got chatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if got.Content != "hello" || got.Usage.OutputTokens != 3 {
		t.Errorf("unexpected body: %+v", got)
	}
	if !got.Fallback.Used || len(got.Fallback.Failed) != 1 || got.Fallback.Failed[0] != "groq" {
		t.Errorf("unexpected fallback info: %+v", got.Fallback)
	}
}

func TestChatBadRequests(t *testing.T) {
	h := ChatHandler(fakeChatter{})

	tests := []struct {
		name string
		body string
	}{
		{"invalid json", `{not json`},
		{"empty messages", `{"messages":[]}`},
		{"bad role", `{"messages":[{"role":"robot","content":"hi"}]}`},
		{"empty content", `{"messages":[{"role":"user","content":"   "}]}`},
		{"streaming with empty messages", `{"messages":[],"stream":true}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(h, tt.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestChatAllProvidersFailed(t *testing.T) {
	h := ChatHandler(fakeChatter{
		res: router.Result{Failed: []string{"groq", "gemini", "ollama"}},
		err: router.ErrAllFailed,
	})

	rec := post(h, validBody)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if body["error"] != "all providers failed" {
		t.Errorf("error = %v", body["error"])
	}
}

func TestChatInternalErrorIsHidden(t *testing.T) {
	h := ChatHandler(fakeChatter{err: errors.New("boom: secret detail")})

	rec := post(h, validBody)

	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Error("internal error details leaked to the client")
	}
}

func TestChatStreamSuccess(t *testing.T) {
	h := ChatHandler(fakeChatter{
		pieces: []string{"Hel", "lo"},
		res: router.Result{
			Response: provider.ChatResponse{Provider: "groq", Model: "m", Content: "Hello", InputTokens: 4, OutputTokens: 2},
			Failed:   []string{"gemini"},
		},
	})

	rec := post(h, streamBody)
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}
	if !rec.Flushed {
		t.Error("response was not flushed")
	}

	for _, want := range []string{
		`data: {"delta":"Hel"}`,
		`data: {"delta":"lo"}`,
		"event: done",
		`"provider":"groq"`,
		`"output_tokens":2`,
		`"failed":["gemini"]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q:\n%s", want, body)
		}
	}

	if strings.Index(body, `"delta":"Hel"`) > strings.Index(body, `"delta":"lo"`) ||
		strings.Index(body, `"delta":"lo"`) > strings.Index(body, "event: done") {
		t.Errorf("events are in the wrong order:\n%s", body)
	}
}

func TestChatStreamErrorBeforeFirstPiece(t *testing.T) {
	h := ChatHandler(fakeChatter{
		res: router.Result{Failed: []string{"groq", "gemini"}},
		err: fmt.Errorf("%w (groq: secret detail)", router.ErrAllFailed),
	})

	rec := post(h, streamBody)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Error("internal error details leaked to the client")
	}
}

func TestChatStreamErrorAfterData(t *testing.T) {
	h := ChatHandler(fakeChatter{
		pieces: []string{"par"},
		err:    fmt.Errorf("%w (groq: secret detail)", router.ErrStreamInterrupted),
	})

	rec := post(h, streamBody)
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (headers were already sent)", rec.Code)
	}
	if !strings.Contains(body, `data: {"delta":"par"}`) {
		t.Errorf("first piece missing:\n%s", body)
	}
	if !strings.Contains(body, "event: error") {
		t.Errorf("error event missing:\n%s", body)
	}
	if strings.Contains(body, "event: done") {
		t.Errorf("done event must not be sent after an error:\n%s", body)
	}
	if strings.Contains(body, "secret detail") {
		t.Error("internal error details leaked to the client")
	}
}

// brokenWriter simulates a client that has disconnected: every write fails.
type brokenWriter struct{ header http.Header }

func (b *brokenWriter) Header() http.Header       { return b.header }
func (b *brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }
func (b *brokenWriter) WriteHeader(int)           {}

func TestChatStreamClientDisconnects(t *testing.T) {
	h := ChatHandler(fakeChatter{pieces: []string{"a", "b"}})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(streamBody))

	// The handler must stop quietly and must not panic.
	h.ServeHTTP(&brokenWriter{header: http.Header{}}, req)
}
