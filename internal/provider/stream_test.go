package provider

import (
	"context"
	"errors"
	"testing"
)

type streamingStub struct{}

func (streamingStub) Name() string { return "stub" }

func (streamingStub) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	return ChatResponse{}, errors.New("Chat must not be called on a streaming provider")
}

func (streamingStub) ChatStream(ctx context.Context, req ChatRequest, emit StreamFunc) (ChatResponse, error) {
	for _, piece := range []string{"Hel", "lo"} {
		if err := emit(piece); err != nil {
			return ChatResponse{}, err
		}
	}
	return ChatResponse{Provider: "stub", Content: "Hello"}, nil
}

var streamReq = ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}

func TestChatStreamUsesStreamer(t *testing.T) {
	var got []string
	resp, err := ChatStream(context.Background(), streamingStub{}, streamReq, func(d string) error {
		got = append(got, d)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != "Hel" || got[1] != "lo" {
		t.Errorf("pieces = %v, want [Hel lo]", got)
	}
	if resp.Content != "Hello" {
		t.Errorf("Content = %q", resp.Content)
	}
}

func TestChatStreamFallsBackToChat(t *testing.T) {
	var got []string
	resp, err := ChatStream(context.Background(), &Mock{}, streamReq, func(d string) error {
		got = append(got, d)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0] != "mock reply to: hi" {
		t.Errorf("pieces = %v, want one piece with the whole answer", got)
	}
	if resp.Content != "mock reply to: hi" {
		t.Errorf("Content = %q", resp.Content)
	}
}

func TestChatStreamStopsWhenEmitFails(t *testing.T) {
	clientGone := errors.New("client gone")
	_, err := ChatStream(context.Background(), &Mock{}, streamReq, func(d string) error {
		return clientGone
	})
	if !errors.Is(err, clientGone) {
		t.Fatalf("error = %v, want clientGone", err)
	}
}
