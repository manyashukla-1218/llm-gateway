package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Ollama calls a local Ollama server. No API key is needed.
type Ollama struct {
	baseURL string
	model   string
	client  *http.Client
}

// Compile-time checks that Ollama satisfies Provider and Streamer.
var (
	_ Provider = (*Ollama)(nil)
	_ Streamer = (*Ollama)(nil)
)

// NewOllama creates an Ollama provider. Local models can be slow, so the timeout is 120 seconds.
func NewOllama(baseURL, model string) *Ollama {
	return &Ollama{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		client:  &http.Client{Timeout: 120 * time.Second},
	}
}

func (o *Ollama) Name() string { return "ollama" }

type ollamaRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

// ollamaResponse is both the full answer (stream false) and one line of a stream (stream true).
type ollamaResponse struct {
	Model           string  `json:"model"`
	Message         Message `json:"message"`
	Done            bool    `json:"done"`
	Error           string  `json:"error"`
	PromptEvalCount int     `json:"prompt_eval_count"`
	EvalCount       int     `json:"eval_count"`
}

// send posts the payload to /api/chat and returns the open response.
// The caller must close the body. A non-200 status is turned into an error.
func (o *Ollama) send(ctx context.Context, payload any) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("ollama: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ollama: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("ollama: call api (is Ollama running?): %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, data)
	}
	return resp, nil
}

func (o *Ollama) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = o.model
	}

	resp, err := o.send(ctx, ollamaRequest{Model: model, Messages: req.Messages, Stream: false})
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("ollama: read response: %w", err)
	}

	var out ollamaResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return ChatResponse{}, fmt.Errorf("ollama: decode response: %w", err)
	}

	return ChatResponse{
		Provider:     o.Name(),
		Model:        out.Model,
		Content:      out.Message.Content,
		InputTokens:  out.PromptEvalCount,
		OutputTokens: out.EvalCount,
	}, nil
}

// ChatStream streams the answer piece by piece through emit.
// Ollama sends one JSON object per line; the last one has done set to true.
func (o *Ollama) ChatStream(ctx context.Context, req ChatRequest, emit StreamFunc) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = o.model
	}

	resp, err := o.send(ctx, ollamaRequest{Model: model, Messages: req.Messages, Stream: true})
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var text strings.Builder
	var last ollamaResponse
	done := false

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var chunk ollamaResponse
		if err := json.Unmarshal(line, &chunk); err != nil {
			return ChatResponse{}, fmt.Errorf("ollama: decode stream line: %w", err)
		}
		if chunk.Error != "" {
			return ChatResponse{}, fmt.Errorf("ollama: %s", chunk.Error)
		}

		if piece := chunk.Message.Content; piece != "" {
			text.WriteString(piece)
			if err := emit(piece); err != nil {
				return ChatResponse{}, err
			}
		}
		if chunk.Done {
			last = chunk
			done = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResponse{}, fmt.Errorf("ollama: read stream: %w", err)
	}
	if !done {
		return ChatResponse{}, errors.New("ollama: stream ended before done")
	}
	if text.Len() == 0 {
		return ChatResponse{}, errors.New("ollama: stream returned no text")
	}

	respModel := last.Model
	if respModel == "" {
		respModel = model
	}

	return ChatResponse{
		Provider:     o.Name(),
		Model:        respModel,
		Content:      text.String(),
		InputTokens:  last.PromptEvalCount,
		OutputTokens: last.EvalCount,
	}, nil
}
