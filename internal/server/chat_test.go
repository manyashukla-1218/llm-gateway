package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
)

type fakeChatter struct {
	res router.Result
	err error
}

func (f fakeChatter) Chat(ctx context.Context, req provider.ChatRequest) (router.Result, error) {
	return f.res, f.err
}

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const validBody = `{"messages":[{"role":"user","content":"hi"}]}`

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
	if strings.Contains(rec.Body.String(), "boom") {
		t.Error("internal error details leaked to the client")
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
