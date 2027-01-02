package provider

import (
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

const groqBaseURL = "https://api.groq.com/openai/v1"

// Groq calls Groq's OpenAI-compatible chat completions API.
type Groq struct {
	apiKey  string
	model   string
	baseURL string
	client  *http.Client
}

// Compile-time checks that Groq satisfies Provider and Streamer.
var (
	_ Provider = (*Groq)(nil)
	_ Streamer = (*Groq)(nil)
)

// NewGroq creates a Groq provider with a 30 second timeout.
func NewGroq(apiKey, model string) *Groq {
	return &Groq{
		apiKey:  apiKey,
		model:   model,
		baseURL: groqBaseURL,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (g *Groq) Name() string { return "groq" }

type groqRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type groqStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type groqStreamRequest struct {
	Model         string            `json:"model"`
	Messages      []Message         `json:"messages"`
	Stream        bool              `json:"stream"`
	StreamOptions groqStreamOptions `json:"stream_options"`
}

type groqUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type groqResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Usage groqUsage `json:"usage"`
}

type groqChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *groqUsage `json:"usage"`
	XGroq *struct {
		Usage *groqUsage `json:"usage"`
	} `json:"x_groq"`
}

// send posts the payload to the chat completions endpoint and returns the open response.
// The caller must close the body. A non-200 status is turned into an error.
func (g *Groq) send(ctx context.Context, payload any) (*http.Response, error) {
	if g.apiKey == "" {
		return nil, errors.New("groq: GROQ_API_KEY is not set")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("groq: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("groq: build request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("groq: call api: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("groq: status %d: %s", resp.StatusCode, data)
	}
	return resp, nil
}

func (g *Groq) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = g.model
	}

	resp, err := g.send(ctx, groqRequest{Model: model, Messages: req.Messages})
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: read response: %w", err)
	}

	var out groqResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return ChatResponse{}, fmt.Errorf("groq: decode response: %w", err)
	}
	if len(out.Choices) == 0 {
		return ChatResponse{}, errors.New("groq: response has no choices")
	}

	return ChatResponse{
		Provider:     g.Name(),
		Model:        out.Model,
		Content:      out.Choices[0].Message.Content,
		InputTokens:  out.Usage.PromptTokens,
		OutputTokens: out.Usage.CompletionTokens,
	}, nil
}

// ChatStream streams the answer piece by piece through emit.
func (g *Groq) ChatStream(ctx context.Context, req ChatRequest, emit StreamFunc) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = g.model
	}

	resp, err := g.send(ctx, groqStreamRequest{
		Model:         model,
		Messages:      req.Messages,
		Stream:        true,
		StreamOptions: groqStreamOptions{IncludeUsage: true},
	})
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	var text strings.Builder
	var usage groqUsage
	respModel := model
	done := false

	err = readSSE(resp.Body, func(data string) (bool, error) {
		if data == "[DONE]" {
			done = true
			return true, nil
		}

		var chunk groqChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("decode stream chunk: %w", err)
		}
		if chunk.Model != "" {
			respModel = chunk.Model
		}
		if chunk.Usage != nil {
			usage = *chunk.Usage
		}
		if chunk.XGroq != nil && chunk.XGroq.Usage != nil {
			usage = *chunk.XGroq.Usage
		}

		for _, c := range chunk.Choices {
			piece := c.Delta.Content
			if piece == "" {
				continue
			}
			text.WriteString(piece)
			if err := emit(piece); err != nil {
				return false, err
			}
		}
		return false, nil
	})
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: read stream: %w", err)
	}
	if !done {
		return ChatResponse{}, errors.New("groq: stream ended before [DONE]")
	}
	if text.Len() == 0 {
		return ChatResponse{}, errors.New("groq: stream returned no text")
	}

	return ChatResponse{
		Provider:     g.Name(),
		Model:        respModel,
		Content:      text.String(),
		InputTokens:  usage.PromptTokens,
		OutputTokens: usage.CompletionTokens,
	}, nil
}
