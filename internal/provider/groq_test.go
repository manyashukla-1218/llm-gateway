package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroqChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"model":"test-model","choices":[{"message":{"role":"assistant","content":"hello from fake groq"}}],"usage":{"prompt_tokens":5,"completion_tokens":7}}`))
	}))
	defer srv.Close()

	g := NewGroq("test-key", "test-model")
	g.baseURL = srv.URL

	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	resp, err := g.Chat(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello from fake groq" {
		t.Errorf("Content = %q", resp.Content)
	}
	if resp.InputTokens != 5 || resp.OutputTokens != 7 {
		t.Errorf("tokens = %d/%d, want 5/7", resp.InputTokens, resp.OutputTokens)
	}
}

func TestGroqChatErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"invalid key"}`))
	}))
	defer srv.Close()

	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}

	t.Run("missing key", func(t *testing.T) {
		g := NewGroq("", "m")
		if _, err := g.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error for missing key")
		}
	})

	t.Run("api returns 401", func(t *testing.T) {
		g := NewGroq("wrong-key", "m")
		g.baseURL = srv.URL
		if _, err := g.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error for 401")
		}
	})
}
