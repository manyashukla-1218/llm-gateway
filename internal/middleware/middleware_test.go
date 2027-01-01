package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var keys = map[string]string{"secret-1": "alice", "secret-2": "bob"}

// okHandler answers 200 and echoes the authenticated user name.
var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(UserFromContext(r.Context())))
})

func send(h http.Handler, authHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuth(t *testing.T) {
	h := Auth(keys)(okHandler)

	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantBody   string
	}{
		{"valid key", "Bearer secret-1", http.StatusOK, "alice"},
		{"other user", "Bearer secret-2", http.StatusOK, "bob"},
		{"lowercase scheme", "bearer secret-1", http.StatusOK, "alice"},
		{"no header", "", http.StatusUnauthorized, ""},
		{"wrong key", "Bearer nope", http.StatusUnauthorized, ""},
		{"wrong scheme", "Basic secret-1", http.StatusUnauthorized, ""},
		{"empty token", "Bearer ", http.StatusUnauthorized, ""},
		{"scheme only", "Bearer", http.StatusUnauthorized, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(h, tt.header)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
			if tt.wantStatus == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("missing WWW-Authenticate header")
			}
		})
	}
}

func TestAuthNoKeysConfiguredRejectsEverything(t *testing.T) {
	h := Auth(nil)(okHandler)
	if rec := send(h, "Bearer anything"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(60, 2) // 1 token per second, bursts of 2
	h := Chain(okHandler, Auth(keys), rl.Middleware)

	for i := 0; i < 2; i++ {
		if rec := send(h, "Bearer secret-1"); rec.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i+1, rec.Code)
		}
	}

	rec := send(h, "Bearer secret-1")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("third request: status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After header")
	}

	// Another user has their own bucket.
	if rec := send(h, "Bearer secret-2"); rec.Code != http.StatusOK {
		t.Errorf("other user: status = %d, want 200", rec.Code)
	}
}

func TestLogging(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	teapot := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	h := Chain(teapot, Logging, Auth(keys))

	rec := send(h, "Bearer secret-1")

	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("missing X-Request-ID header")
	}
	out := buf.String()
	for _, want := range []string{"status=418", "path=/v1/chat", "method=POST", "user=alice"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q does not contain %q", out, want)
		}
	}
	if strings.Contains(out, "secret-1") {
		t.Error("API key leaked into the logs")
	}
}

func TestLoggingRecordsRejectedRequests(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	h := Chain(okHandler, Logging, Auth(keys))
	send(h, "Bearer wrong")

	if !strings.Contains(buf.String(), "status=401") {
		t.Errorf("log %q does not contain status=401", buf.String())
	}
}
