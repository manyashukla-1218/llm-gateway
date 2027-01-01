package router

import (
	"context"
	"errors"
	"strings"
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

// fakeStream is a provider that streams a list of pieces.
type fakeStream struct {
	name      string
	chunks    []string
	failAfter int // the attempt fails when it is about to send the piece at this index; -1 means never fail
	calls     int
}

func (f *fakeStream) Name() string { return f.name }

func (f *fakeStream) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	return provider.ChatResponse{}, errors.New("Chat must not be called on a streaming provider")
}

func (f *fakeStream) ChatStream(ctx context.Context, req provider.ChatRequest, emit provider.StreamFunc) (provider.ChatResponse, error) {
	f.calls++
	for i, c := range f.chunks {
		if f.failAfter >= 0 && i == f.failAfter {
			return provider.ChatResponse{}, errors.New("stream broke")
		}
		if err := emit(c); err != nil {
			return provider.ChatResponse{}, err
		}
	}
	return provider.ChatResponse{Provider: f.name, Content: strings.Join(f.chunks, "")}, nil
}

// collect returns a slice that fills up with the emitted pieces, and the emit function that fills it.
func collect() (*[]string, provider.StreamFunc) {
	var got []string
	return &got, func(d string) error {
		got = append(got, d)
		return nil
	}
}

func TestChatStreamPassThrough(t *testing.T) {
	a := &fakeStream{name: "a", chunks: []string{"Hel", "lo"}, failAfter: -1}
	r := New(time.Second, a)

	got, emit := collect()
	res, err := r.ChatStream(context.Background(), testReq, emit)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*got) != 2 || strings.Join(*got, "") != "Hello" {
		t.Errorf("pieces = %v, want [Hel lo]", *got)
	}
	if res.Response.Content != "Hello" || len(res.Failed) != 0 {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestChatStreamFallbackBeforeFirstPiece(t *testing.T) {
	a := &fakeStream{name: "a", chunks: []string{"x"}, failAfter: 0} // fails before sending anything
	b := &fakeStream{name: "b", chunks: []string{"ok"}, failAfter: -1}
	r := New(time.Second, a, b)

	got, emit := collect()
	res, err := r.ChatStream(context.Background(), testReq, emit)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*got) != 1 || (*got)[0] != "ok" {
		t.Errorf("pieces = %v, want [ok]", *got)
	}
	if len(res.Failed) != 1 || res.Failed[0] != "a" {
		t.Errorf("Failed = %v, want [a]", res.Failed)
	}
}

func TestChatStreamNoFallbackAfterData(t *testing.T) {
	a := &fakeStream{name: "a", chunks: []string{"par", "tial"}, failAfter: 1} // sends "par", then fails
	b := &fakeStream{name: "b", chunks: []string{"never"}, failAfter: -1}
	r := New(time.Second, a, b)

	got, emit := collect()
	_, err := r.ChatStream(context.Background(), testReq, emit)
	if !errors.Is(err, ErrStreamInterrupted) {
		t.Fatalf("error = %v, want ErrStreamInterrupted", err)
	}
	if len(*got) != 1 || (*got)[0] != "par" {
		t.Errorf("pieces = %v, want [par]", *got)
	}
	if b.calls != 0 {
		t.Errorf("b was called %d times, want 0", b.calls)
	}
}

func TestChatStreamNonStreamingProvider(t *testing.T) {
	plain := &fake{name: "plain", resp: "whole answer"}
	r := New(time.Second, plain)

	got, emit := collect()
	res, err := r.ChatStream(context.Background(), testReq, emit)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*got) != 1 || (*got)[0] != "whole answer" {
		t.Errorf("pieces = %v, want one piece with the whole answer", *got)
	}
	if res.Response.Provider != "plain" {
		t.Errorf("provider = %q", res.Response.Provider)
	}
}

func TestChatStreamClientDisconnects(t *testing.T) {
	a := &fakeStream{name: "a", chunks: []string{"1", "2", "3"}, failAfter: -1}
	b := &fakeStream{name: "b", chunks: []string{"never"}, failAfter: -1}
	r := New(time.Second, a, b)

	emit := func(string) error { return errors.New("client gone") }
	_, err := r.ChatStream(context.Background(), testReq, emit)

	if !errors.Is(err, ErrStreamInterrupted) {
		t.Fatalf("error = %v, want ErrStreamInterrupted", err)
	}
	if b.calls != 0 {
		t.Errorf("b was called %d times, want 0", b.calls)
	}
}

func TestChatStreamNoProviders(t *testing.T) {
	r := New(time.Second)
	_, emit := collect()
	if _, err := r.ChatStream(context.Background(), testReq, emit); !errors.Is(err, ErrNoProviders) {
		t.Fatalf("error = %v, want ErrNoProviders", err)
	}
}
