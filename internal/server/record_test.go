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
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/middleware"
	"github.com/manyashukla-1218/llm-gateway/internal/provider"
	"github.com/manyashukla-1218/llm-gateway/internal/router"
	"github.com/manyashukla-1218/llm-gateway/internal/store"
)

var testKeys = map[string]string{"key-alice": "alice"}

// authed puts the real auth middleware in front of h, so the handler sees the user "alice".
func authed(h http.Handler) http.Handler { return middleware.Auth(testKeys)(h) }

func request(h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer key-alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type fakeRecorder struct{ records []store.Record }

func (f *fakeRecorder) Record(r store.Record) { f.records = append(f.records, r) }

func only(t *testing.T, f *fakeRecorder) store.Record {
	t.Helper()
	if len(f.records) != 1 {
		t.Fatalf("got %d records, want 1: %+v", len(f.records), f.records)
	}
	return f.records[0]
}

func TestRecordsSuccessfulRequest(t *testing.T) {
	rec := &fakeRecorder{}
	h := authed(ChatHandlerWithRecorder(fakeChatter{res: router.Result{
		Response: provider.ChatResponse{Provider: "gemini", Model: "m", Content: "hi", InputTokens: 7, OutputTokens: 9},
		Failed:   []string{"groq"},
	}}, rec))

	request(h, http.MethodPost, "/v1/chat", validBody)

	got := only(t, rec)
	if got.User != "alice" || got.Provider != "gemini" || got.Model != "m" {
		t.Errorf("identity fields wrong: %+v", got)
	}
	if got.Status != http.StatusOK || got.Stream || !got.FallbackUsed {
		t.Errorf("status/stream/fallback wrong: %+v", got)
	}
	if got.InputTokens != 7 || got.OutputTokens != 9 {
		t.Errorf("tokens wrong: %+v", got)
	}
	if got.LatencyMS < 0 || got.Time.IsZero() {
		t.Errorf("latency or time wrong: %+v", got)
	}
}

func TestRecordsBadRequest(t *testing.T) {
	rec := &fakeRecorder{}
	h := authed(ChatHandlerWithRecorder(fakeChatter{}, rec))

	request(h, http.MethodPost, "/v1/chat", `{"messages":[]}`)

	got := only(t, rec)
	if got.Status != http.StatusBadRequest || got.Provider != "none" || got.User != "alice" {
		t.Errorf("unexpected record: %+v", got)
	}
}

func TestRecordsAllProvidersFailed(t *testing.T) {
	rec := &fakeRecorder{}
	h := authed(ChatHandlerWithRecorder(fakeChatter{
		res: router.Result{Failed: []string{"groq", "gemini"}},
		err: router.ErrAllFailed,
	}, rec))

	request(h, http.MethodPost, "/v1/chat", validBody)

	got := only(t, rec)
	if got.Status != http.StatusBadGateway || got.Provider != "none" {
		t.Errorf("unexpected record: %+v", got)
	}
	if got.FallbackUsed {
		t.Error("FallbackUsed must be false when nobody answered")
	}
}

func TestRecordsStreamedRequest(t *testing.T) {
	rec := &fakeRecorder{}
	h := authed(ChatHandlerWithRecorder(fakeChatter{
		pieces: []string{"a", "b"},
		res: router.Result{
			Response: provider.ChatResponse{Provider: "groq", Model: "m", InputTokens: 3, OutputTokens: 4},
		},
	}, rec))

	request(h, http.MethodPost, "/v1/chat", streamBody)

	got := only(t, rec)
	if !got.Stream || got.Status != http.StatusOK || got.Provider != "groq" || got.OutputTokens != 4 {
		t.Errorf("unexpected record: %+v", got)
	}
}

func TestRecordsInterruptedStream(t *testing.T) {
	rec := &fakeRecorder{}
	h := authed(ChatHandlerWithRecorder(fakeChatter{
		pieces: []string{"par"},
		err:    fmt.Errorf("%w (groq: boom)", router.ErrStreamInterrupted),
	}, rec))

	request(h, http.MethodPost, "/v1/chat", streamBody)

	got := only(t, rec)
	if !got.Stream || got.Status != http.StatusBadGateway || got.Provider != "none" {
		t.Errorf("unexpected record: %+v", got)
	}
}

func TestChatHandlerWorksWithoutRecorder(t *testing.T) {
	h := ChatHandlerWithRecorder(fakeChatter{res: router.Result{
		Response: provider.ChatResponse{Provider: "groq", Content: "hi"},
	}}, nil)

	if rec := request(h, http.MethodPost, "/v1/chat", validBody); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// fakeUsage remembers how it was called.
type fakeUsage struct {
	sum      store.Summary
	err      error
	gotSince time.Time
	gotUser  string
}

func (f *fakeUsage) Summary(ctx context.Context, since time.Time, user string) (store.Summary, error) {
	f.gotSince, f.gotUser = since, user
	return f.sum, f.err
}

// near reports whether "since" is about the wanted duration in the past.
func near(since time.Time, want time.Duration) bool {
	d := time.Since(since) - want
	if d < 0 {
		d = -d
	}
	return d < time.Minute
}

func TestUsageReturnsOwnUsage(t *testing.T) {
	fu := &fakeUsage{sum: store.Summary{
		Requests:   3,
		ByProvider: []store.ProviderStat{{Provider: "groq", Requests: 3}},
	}}
	h := authed(UsageHandler(fu))

	rec := request(h, http.MethodGet, "/v1/usage", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if fu.gotUser != "alice" {
		t.Errorf("summary asked for user %q, want alice", fu.gotUser)
	}
	if !near(fu.gotSince, 24*time.Hour) {
		t.Errorf("default window is not about 24h: since = %v", fu.gotSince)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if body["user"] != "alice" || body["window"] != "24h0m0s" || body["requests"] != float64(3) {
		t.Errorf("unexpected body: %v", body)
	}
	if list, ok := body["by_provider"].([]any); !ok || len(list) != 1 {
		t.Errorf("by_provider = %v", body["by_provider"])
	}
}

func TestUsageWindowParameter(t *testing.T) {
	fu := &fakeUsage{}
	h := authed(UsageHandler(fu))

	rec := request(h, http.MethodGet, "/v1/usage?window=2h", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !near(fu.gotSince, 2*time.Hour) {
		t.Errorf("window is not about 2h: since = %v", fu.gotSince)
	}
}

func TestUsageRejectsBadWindow(t *testing.T) {
	h := authed(UsageHandler(&fakeUsage{}))

	for _, window := range []string{"abc", "1s", "1000h", "-5h"} {
		t.Run(window, func(t *testing.T) {
			rec := request(h, http.MethodGet, "/v1/usage?window="+window, "")
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestUsageHidesInternalErrors(t *testing.T) {
	h := authed(UsageHandler(&fakeUsage{err: errors.New("database is locked: secret detail")}))

	rec := request(h, http.MethodGet, "/v1/usage", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Error("internal error details leaked to the client")
	}
}

func TestUsageNeedsAuthenticatedUser(t *testing.T) {
	// Called without the auth middleware, so there is no user in the context.
	h := UsageHandler(&fakeUsage{})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/usage", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
