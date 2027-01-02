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
		w.Write([]byte(`{"model":"test-model","message":{"role":"assistant","content":"hello from fake ollama"},"done":true,"prompt_eval_count":3,"eval_count":9}`))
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

const ollamaStreamBody = `{"model":"tl","message":{"role":"assistant","content":"Hel"},"done":false}
{"model":"tl","message":{"role":"assistant","content":"lo"},"done":false}
{"model":"tl","message":{"role":"assistant","content":""},"done":true,"prompt_eval_count":3,"eval_count":2}
`

func TestOllamaChatStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		var body ollamaRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream || body.Model != "test-model" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson")
		io.WriteString(w, ollamaStreamBody)
	}))
	defer srv.Close()

	o := NewOllama(srv.URL, "test-model")

	got, emit := collectPieces()
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	resp, err := o.ChatStream(context.Background(), req, emit)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !slices.Equal(*got, []string{"Hel", "lo"}) {
		t.Errorf("pieces = %v, want [Hel lo]", *got)
	}
	if resp.Content != "Hello" || resp.Model != "tl" || resp.Provider != "ollama" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if resp.InputTokens != 3 || resp.OutputTokens != 2 {
		t.Errorf("tokens = %d/%d, want 3/2", resp.InputTokens, resp.OutputTokens)
	}
}

func TestOllamaChatStreamErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"ends without done", http.StatusOK, `{"model":"tl","message":{"role":"assistant","content":"Hel"},"done":false}` + "\n"},
		{"error line", http.StatusOK, `{"error":"model crashed"}` + "\n"},
		{"no text", http.StatusOK, `{"model":"tl","message":{"content":""},"done":true}` + "\n"},
		{"bad json", http.StatusOK, "{not json\n"},
		{"http 404", http.StatusNotFound, `{"error":"model not found"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := sseServer(tt.status, tt.body)
			defer srv.Close()

			o := NewOllama(srv.URL, "m")

			_, emit := collectPieces()
			req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
			if _, err := o.ChatStream(context.Background(), req, emit); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestOllamaChatStreamStopsWhenEmitFails(t *testing.T) {
	srv := sseServer(http.StatusOK, ollamaStreamBody)
	defer srv.Close()

	o := NewOllama(srv.URL, "m")

	clientGone := errors.New("client gone")
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
	_, err := o.ChatStream(context.Background(), req, func(string) error { return clientGone })

	if !errors.Is(err, clientGone) {
		t.Fatalf("error = %v, want clientGone", err)
	}
}
