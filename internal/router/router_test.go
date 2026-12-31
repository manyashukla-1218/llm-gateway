package router

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/provider"
)

// fake is a controllable provider for tests.
type fake struct {
	name  string
	resp  string
	err   error
	delay time.Duration
	calls int
}

func (f *fake) Name() string { return f.name }

func (f *fake) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	f.calls++
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return provider.ChatResponse{}, ctx.Err()
		}
	}
	if f.err != nil {
		return provider.ChatResponse{}, f.err
	}
	return provider.ChatResponse{Provider: f.name, Content: f.resp}, nil
}

var testReq = provider.ChatRequest{Messages: []provider.Message{{Role: "user", Content: "hi"}}}

func TestFirstProviderWins(t *testing.T) {
	a := &fake{name: "a", resp: "from a"}
	b := &fake{name: "b", resp: "from b"}
	r := New(time.Second, a, b)

	res, err := r.Chat(context.Background(), testReq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Response.Provider != "a" || len(res.Failed) != 0 {
		t.Errorf("got provider %q, failed %v", res.Response.Provider, res.Failed)
	}
	if b.calls != 0 {
		t.Errorf("b was called %d times, want 0", b.calls)
	}
}

func TestFallbackOnError(t *testing.T) {
	a := &fake{name: "a", err: errors.New("boom")}
	b := &fake{name: "b", resp: "from b"}
	r := New(time.Second, a, b)

	res, err := r.Chat(context.Background(), testReq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Response.Provider != "b" {
		t.Errorf("provider = %q, want b", res.Response.Provider)
	}
	if len(res.Failed) != 1 || res.Failed[0] != "a" {
		t.Errorf("Failed = %v, want [a]", res.Failed)
	}
}

func TestFallbackOnTimeout(t *testing.T) {
	slow := &fake{name: "slow", resp: "late", delay: 500 * time.Millisecond}
	fast := &fake{name: "fast", resp: "quick"}
	r := New(20*time.Millisecond, slow, fast)

	res, err := r.Chat(context.Background(), testReq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Response.Provider != "fast" {
		t.Errorf("provider = %q, want fast", res.Response.Provider)
	}
}

func TestAllFailed(t *testing.T) {
	a := &fake{name: "a", err: errors.New("boom a")}
	b := &fake{name: "b", err: errors.New("boom b")}
	r := New(time.Second, a, b)

	res, err := r.Chat(context.Background(), testReq)
	if !errors.Is(err, ErrAllFailed) {
		t.Fatalf("error = %v, want ErrAllFailed", err)
	}
	if len(res.Failed) != 2 {
		t.Errorf("Failed = %v, want 2 entries", res.Failed)
	}
}

func TestNoProviders(t *testing.T) {
	r := New(time.Second)
	if _, err := r.Chat(context.Background(), testReq); !errors.Is(err, ErrNoProviders) {
		t.Fatalf("error = %v, want ErrNoProviders", err)
	}
}

func TestStopsWhenClientCancels(t *testing.T) {
	a := &fake{name: "a", err: errors.New("boom")}
	b := &fake{name: "b", resp: "from b"}
	r := New(time.Second, a, b)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // client already gave up

	_, err := r.Chat(ctx, testReq)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if b.calls != 0 {
		t.Errorf("b was called %d times, want 0", b.calls)
	}
}
