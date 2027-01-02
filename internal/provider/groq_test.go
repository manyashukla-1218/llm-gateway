package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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

const groqStreamBody = `data: {"model":"m1","choices":[{"delta":{"role":"assistant","content":"Hel"}}]}

data: {"model":"m1","choices":[{"delta":{"content":"lo"}}]}

data: {"model":"m1","choices":[],"x_groq":{"usage":{"prompt_tokens":4,"completion_tokens":2}}}

data: [DONE]

`

func TestGroqChatStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		opts, _ := body["stream_options"].(map[string]any)
		if body["stream"] != true || opts["include_usage"] != true {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, groqStreamBody)
	}))
	defer srv.Close()

	g := NewGroq("test-key", "test-model")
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
	if resp.Content != "Hello" || resp.Model != "m1" || resp.Provider != "groq" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if resp.InputTokens != 4 || resp.OutputTokens != 2 {
		t.Errorf("tokens = %d/%d, want 4/2", resp.InputTokens, resp.OutputTokens)
	}
}

func TestGroqChatStreamErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"ends without DONE", http.StatusOK, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n"},
		{"no text", http.StatusOK, "data: [DONE]\n\n"},
		{"bad json", http.StatusOK, "data: {not json\n\n"},
		{"http 401", http.StatusUnauthorized, `{"error":"bad key"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := sseServer(tt.status, tt.body)
			defer srv.Close()

			g := NewGroq("k", "m")
			g.baseURL = srv.URL

			_, emit := collectPieces()
			req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
			if _, err := g.ChatStream(context.Background(), req, emit); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestGroqChatStreamMissingKey(t *testing.T) {
	g := NewGroq("", "m")

	_, emit := collectPieces()
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	if _, err := g.ChatStream(context.Background(), req, emit); err == nil {
		t.Fatal("expected error for missing key")
	}
}

func TestGroqChatStreamStopsWhenEmitFails(t *testing.T) {
	srv := sseServer(http.StatusOK, groqStreamBody)
	defer srv.Close()

	g := NewGroq("k", "m")
	g.baseURL = srv.URL

	clientGone := errors.New("client gone")
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	_, err := g.ChatStream(context.Background(), req, func(string) error { return clientGone })

	if !errors.Is(err, clientGone) {
		t.Fatalf("error = %v, want clientGone", err)
	}
}
