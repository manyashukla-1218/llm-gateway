package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOllamaChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		var body ollamaRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Stream || body.Model != "test-model" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"model":"test-model","message":{"role":"assistant","content":"hello from fake ollama"},"prompt_eval_count":3,"eval_count":9}`))
	}))
	defer srv.Close()

	o := NewOllama(srv.URL+"/", "test-model")

	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	resp, err := o.Chat(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello from fake ollama" {
		t.Errorf("Content = %q", resp.Content)
	}
	if resp.InputTokens != 3 || resp.OutputTokens != 9 {
		t.Errorf("tokens = %d/%d, want 3/9", resp.InputTokens, resp.OutputTokens)
	}
}

func TestOllamaChatErrors(t *testing.T) {
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}

	t.Run("model not found", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"model 'x' not found"}`))
		}))
		defer srv.Close()

		o := NewOllama(srv.URL, "x")
		if _, err := o.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error for 404")
		}
	})

	t.Run("ollama not running", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL
		srv.Close() // nothing listens on this address any more

		o := NewOllama(url, "m")
		if _, err := o.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error when server is down")
		}
	})
}
