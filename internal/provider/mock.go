package provider

import (
	"context"
	"errors"
)

// Mock is a fake provider for tests and local runs without API keys.
type Mock struct {
	Fail bool // set true to simulate a provider outage
}

// Compile-time check that Mock satisfies Provider.
var _ Provider = (*Mock)(nil)

func (m *Mock) Name() string { return "mock" }

func (m *Mock) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if m.Fail {
		return ChatResponse{}, errors.New("mock provider: simulated failure")
	}
	if err := ctx.Err(); err != nil {
		return ChatResponse{}, err
	}

	last := ""
	if len(req.Messages) > 0 {
		last = req.Messages[len(req.Messages)-1].Content
	}

	return ChatResponse{
		Provider:     m.Name(),
		Model:        "mock-1",
		Content:      "mock reply to: " + last,
		InputTokens:  len(last),
		OutputTokens: len(last) + 15,
	}, nil
}
