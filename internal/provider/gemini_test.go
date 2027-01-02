package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestToGeminiRequest(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "be brief"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "bye"},
	}

	got := toGeminiRequest(msgs)

	if got.SystemInstruction == nil || got.SystemInstruction.Parts[0].Text != "be brief" {
		t.Fatalf("systemInstruction not set correctly: %+v", got.SystemInstruction)
	}
	if len(got.Contents) != 3 {
		t.Fatalf("len(Contents) = %d, want 3", len(got.Contents))
	}
	if got.Contents[1].Role != "model" {
		t.Errorf("assistant role = %q, want model", got.Contents[1].Role)
	}
	if got.Contents[0].Role != "user" {
		t.Errorf("user role = %q, want user", got.Contents[0].Role)
	}
}

func TestGeminiChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/models/test-model:generateContent" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"hello from "},{"text":"fake gemini"}]}}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":6},"modelVersion":"test-model"}`))
	}))
	defer srv.Close()

	g := NewGemini("test-key", "test-model")
	g.baseURL = srv.URL

	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	resp, err := g.Chat(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello from fake gemini" {
		t.Errorf("Content = %q", resp.Content)
	}
	if resp.InputTokens != 4 || resp.OutputTokens != 6 {
		t.Errorf("tokens = %d/%d, want 4/6", resp.InputTokens, resp.OutputTokens)
	}
}

func TestGeminiChatErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"bad key"}`))
	}))
	defer srv.Close()

	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}

	t.Run("missing key", func(t *testing.T) {
		g := NewGemini("", "m")
		if _, err := g.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error for missing key")
		}
	})

	t.Run("api returns 403", func(t *testing.T) {
		g := NewGemini("wrong-key", "m")
		g.baseURL = srv.URL
		if _, err := g.Chat(context.Background(), req); err == nil {
			t.Fatal("expected error for 403")
		}
	})
}

const geminiStreamBody = `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Hel"}]}}],"modelVersion":"v1"}

data: {"candidates":[{"content":{"role":"model","parts":[{"text":"lo"}]}}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2},"modelVersion":"v1"}

`

func TestGeminiChatStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/models/test-model:streamGenerateContent" || r.URL.Query().Get("alt") != "sse" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, geminiStreamBody)
	}))
	defer srv.Close()

	g := NewGemini("test-key", "test-model")
	g.baseURL = srv.URL

	got, emit := collectPieces()
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	resp, err := g.ChatStream(context.Background(), req, emit)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !slices.Equal(*got, []string{"Hel", "lo"}) {
		t.Errorf("pieces = %v, want [Hel lo]", *got)
	}
	if resp.Content != "Hello" || resp.Model != "v1" || resp.Provider != "gemini" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if resp.InputTokens != 3 || resp.OutputTokens != 2 {
		t.Errorf("tokens = %d/%d, want 3/2", resp.InputTokens, resp.OutputTokens)
	}
}

func TestGeminiChatStreamErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"no text", http.StatusOK, "data: {\"candidates\":[]}\n\n"},
		{"bad json", http.StatusOK, "data: {not json\n\n"},
		{"http 403", http.StatusForbidden, `{"error":"bad key"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := sseServer(tt.status, tt.body)
			defer srv.Close()

			g := NewGemini("k", "m")
			g.baseURL = srv.URL

			_, emit := collectPieces()
			req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
			if _, err := g.ChatStream(context.Background(), req, emit); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestGeminiChatStreamMissingKey(t *testing.T) {
	g := NewGemini("", "m")

	_, emit := collectPieces()
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	if _, err := g.ChatStream(context.Background(), req, emit); err == nil {
		t.Fatal("expected error for missing key")
	}
}

func TestGeminiChatStreamStopsWhenEmitFails(t *testing.T) {
	srv := sseServer(http.StatusOK, geminiStreamBody)
	defer srv.Close()

	g := NewGemini("k", "m")
	g.baseURL = srv.URL

	clientGone := errors.New("client gone")
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	_, err := g.ChatStream(context.Background(), req, func(string) error { return clientGone })

	if !errors.Is(err, clientGone) {
		t.Fatalf("error = %v, want clientGone", err)
	}
}
