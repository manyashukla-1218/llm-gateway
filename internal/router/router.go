package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/manyashukla-1218/llm-gateway/internal/provider"
)

var (
	// ErrNoProviders is returned when the router has nothing to call.
	ErrNoProviders = errors.New("router: no providers configured")
	// ErrAllFailed is returned when every provider failed.
	ErrAllFailed = errors.New("router: all providers failed")
	// ErrStreamInterrupted is returned when a provider failed after it had already sent data to the client.
	ErrStreamInterrupted = errors.New("router: stream interrupted after data was sent")
)

// Router tries providers in order and falls back to the next one on failure.
type Router struct {
	providers []provider.Provider
	timeout   time.Duration
}

// New creates a router. timeout is the limit for each single provider attempt.
func New(timeout time.Duration, providers ...provider.Provider) *Router {
	return &Router{providers: providers, timeout: timeout}
}

// Result is the answer plus the providers that failed before it.
type Result struct {
	Response provider.ChatResponse
	Failed   []string
}

// Chat calls the providers in order until one succeeds.
func (r *Router) Chat(ctx context.Context, req provider.ChatRequest) (Result, error) {
	if len(r.providers) == 0 {
		return Result{}, ErrNoProviders
	}

	var res Result
	var msgs []string

	for _, p := range r.providers {
		attemptCtx, cancel := context.WithTimeout(ctx, r.timeout)
		resp, err := p.Chat(attemptCtx, req)
		cancel()

		if err == nil {
			res.Response = resp
			return res, nil
		}

		slog.Warn("provider failed", "provider", p.Name(), "error", err)
		res.Failed = append(res.Failed, p.Name())
		msgs = append(msgs, fmt.Sprintf("%s: %v", p.Name(), err))

		// If the client gave up, do not bother the next provider.
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
	}

	return res, fmt.Errorf("%w (%s)", ErrAllFailed, strings.Join(msgs, "; "))
}

// ChatStream works like Chat but streams the answer through emit.
// Falling back to the next provider is only possible while nothing has been sent yet.
func (r *Router) ChatStream(ctx context.Context, req provider.ChatRequest, emit provider.StreamFunc) (Result, error) {
	if len(r.providers) == 0 {
		return Result{}, ErrNoProviders
	}

	var res Result
	var msgs []string

	for _, p := range r.providers {
		attemptCtx, cancel := context.WithTimeout(ctx, r.timeout)

		started := false
		wrapped := func(delta string) error {
			started = true
			return emit(delta)
		}

		resp, err := provider.ChatStream(attemptCtx, p, req, wrapped)
		cancel()

		if err == nil {
			res.Response = resp
			return res, nil
		}

		slog.Warn("provider failed", "provider", p.Name(), "error", err, "stream_started", started)
		res.Failed = append(res.Failed, p.Name())
		msgs = append(msgs, fmt.Sprintf("%s: %v", p.Name(), err))

		// The client already received part of the answer: another provider cannot continue it.
		if started {
			return res, fmt.Errorf("%w (%s: %v)", ErrStreamInterrupted, p.Name(), err)
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
	}

	return res, fmt.Errorf("%w (%s)", ErrAllFailed, strings.Join(msgs, "; "))
}
