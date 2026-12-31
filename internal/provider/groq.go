package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// Compile-time check that Groq satisfies Provider.
var _ Provider = (*Groq)(nil)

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

type groqResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (g *Groq) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if g.apiKey == "" {
		return ChatResponse{}, errors.New("groq: GROQ_API_KEY is not set")
	}

	model := req.Model
	if model == "" {
		model = g.model
	}

	body, err := json.Marshal(groqRequest{Model: model, Messages: req.Messages})
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: build request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: call api: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("groq: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		if len(data) > 300 {
			data = data[:300]
		}
		return ChatResponse{}, fmt.Errorf("groq: status %d: %s", resp.StatusCode, data)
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
