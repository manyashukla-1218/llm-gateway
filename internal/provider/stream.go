package provider

import "context"

// StreamFunc receives each piece of text as the model produces it.
// Returning an error (for example because the client disconnected) stops the stream.
type StreamFunc func(delta string) error

// Streamer is implemented by providers that can stream their answer.
type Streamer interface {
	ChatStream(ctx context.Context, req ChatRequest, emit StreamFunc) (ChatResponse, error)
}

// ChatStream streams the answer of p. A provider that cannot stream is called
// normally and its whole answer is emitted as one piece.
func ChatStream(ctx context.Context, p Provider, req ChatRequest, emit StreamFunc) (ChatResponse, error) {
	if s, ok := p.(Streamer); ok {
		return s.ChatStream(ctx, req, emit)
	}

	resp, err := p.Chat(ctx, req)
	if err != nil {
		return ChatResponse{}, err
	}
	if err := emit(resp.Content); err != nil {
		return ChatResponse{}, err
	}
	return resp, nil
}
