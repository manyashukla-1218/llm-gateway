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

const geminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// Gemini calls Google's Gemini generateContent API.
type Gemini struct {
	apiKey  string
	model   string
	baseURL string
	client  *http.Client
}

// Compile-time checks that Gemini satisfies Provider and Streamer.
var (
	_ Provider = (*Gemini)(nil)
	_ Streamer = (*Gemini)(nil)
)

// NewGemini creates a Gemini provider with a 30 second timeout.
func NewGemini(apiKey, model string) *Gemini {
	return &Gemini{
		apiKey:  apiKey,
		model:   model,
		baseURL: geminiBaseURL,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (g *Gemini) Name() string { return "gemini" }

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
}

type geminiUsage struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
}

type geminiResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
	UsageMetadata geminiUsage `json:"usageMetadata"`
	ModelVersion  string      `json:"modelVersion"`
}

// toGeminiRequest converts our messages to Gemini's format:
// "assistant" becomes "model", and "system" messages become systemInstruction.
func toGeminiRequest(msgs []Message) geminiRequest {
	var out geminiRequest
	var system []string

	for _, m := range msgs {
		switch m.Role {
		case "system":
			system = append(system, m.Content)
		case "assistant":
			out.Contents = append(out.Contents, geminiContent{
				Role:  "model",
				Parts: []geminiPart{{Text: m.Content}},
			})
		default:
			out.Contents = append(out.Contents, geminiContent{
				Role:  "user",
				Parts: []geminiPart{{Text: m.Content}},
			})
		}
	}

	if len(system) > 0 {
		out.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: strings.Join(system, "\n")}},
		}
	}
	return out
}

// send posts the payload to url and returns the open response.
// The caller must close the body. A non-200 status is turned into an error.
func (g *Gemini) send(ctx context.Context, url string, payload any) (*http.Response, error) {
	if g.apiKey == "" {
		return nil, errors.New("gemini: GEMINI_API_KEY is not set")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("gemini: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("gemini: build request: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", g.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: call api: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("gemini: status %d: %s", resp.StatusCode, data)
	}
	return resp, nil
}

func (g *Gemini) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = g.model
	}

	url := fmt.Sprintf("%s/models/%s:generateContent", g.baseURL, model)
	resp, err := g.send(ctx, url, toGeminiRequest(req.Messages))
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("gemini: read response: %w", err)
	}

	var out geminiResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return ChatResponse{}, fmt.Errorf("gemini: decode response: %w", err)
	}
	if len(out.Candidates) == 0 {
		return ChatResponse{}, errors.New("gemini: response has no candidates")
	}

	var text strings.Builder
	for _, p := range out.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}

	respModel := out.ModelVersion
	if respModel == "" {
		respModel = model
	}

	return ChatResponse{
		Provider:     g.Name(),
		Model:        respModel,
		Content:      text.String(),
		InputTokens:  out.UsageMetadata.PromptTokenCount,
		OutputTokens: out.UsageMetadata.CandidatesTokenCount,
	}, nil
}

// ChatStream streams the answer piece by piece through emit.
func (g *Gemini) ChatStream(ctx context.Context, req ChatRequest, emit StreamFunc) (ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = g.model
	}

	url := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", g.baseURL, model)
	resp, err := g.send(ctx, url, toGeminiRequest(req.Messages))
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	var text strings.Builder
	var usage geminiUsage
	respModel := model

	err = readSSE(resp.Body, func(data string) (bool, error) {
		var chunk geminiResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("decode stream chunk: %w", err)
		}
		if chunk.ModelVersion != "" {
			respModel = chunk.ModelVersion
		}
		if chunk.UsageMetadata.PromptTokenCount > 0 || chunk.UsageMetadata.CandidatesTokenCount > 0 {
			usage = chunk.UsageMetadata
		}

		if len(chunk.Candidates) == 0 {
			return false, nil
		}
		for _, p := range chunk.Candidates[0].Content.Parts {
			if p.Text == "" {
				continue
			}
			text.WriteString(p.Text)
			if err := emit(p.Text); err != nil {
				return false, err
			}
		}
		return false, nil
	})
	if err != nil {
		return ChatResponse{}, fmt.Errorf("gemini: read stream: %w", err)
	}
	if text.Len() == 0 {
		return ChatResponse{}, errors.New("gemini: stream returned no text")
	}

	return ChatResponse{
		Provider:     g.Name(),
		Model:        respModel,
		Content:      text.String(),
		InputTokens:  usage.PromptTokenCount,
		OutputTokens: usage.CandidatesTokenCount,
	}, nil
}
