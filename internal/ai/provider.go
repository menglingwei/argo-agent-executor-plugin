package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Provider sends chat completion requests to an AI backend.
type Provider interface {
	ChatCompletion(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error)
	// ChatCompletionStream sends a streaming request and accumulates all chunks.
	// Returns a single response identical to ChatCompletion.
	ChatCompletionStream(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error)
}

// ProviderConfig describes how to connect to an AI backend.
type ProviderConfig struct {
	Name    string
	BaseURL string
	APIKey  string
}

// DefaultBaseURL returns the default API endpoint for well-known providers.
func DefaultBaseURL(name string) string {
	switch name {
	case "dashscope":
		return "https://dashscope.aliyuncs.com/compatible-mode/v1"
	case "openai":
		return "https://api.openai.com/v1"
	default:
		return ""
	}
}

// openAICompatProvider implements Provider for any OpenAI-compatible API.
type openAICompatProvider struct {
	cfg        ProviderConfig
	httpClient *http.Client
	maxRetries int
}

// NewProvider creates a Provider from config.
func NewProvider(cfg ProviderConfig) Provider {
	return &openAICompatProvider{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		maxRetries: 3,
	}
}

// NewProviderWithOptions creates a Provider with custom settings.
func NewProviderWithOptions(cfg ProviderConfig, timeout time.Duration, maxRetries int) Provider {
	return &openAICompatProvider{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: timeout},
		maxRetries: maxRetries,
	}
}

func (p *openAICompatProvider) ChatCompletion(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt <= p.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		raw, err := p.doRequest(ctx, body)
		if err != nil {
			lastErr = err
			continue
		}

		if raw.status == 429 {
			lastErr = fmt.Errorf("rate limited (429)")
			continue
		}
		if raw.status >= 500 {
			lastErr = fmt.Errorf("server error (%d): %s", raw.status, raw.body)
			continue
		}
		if raw.status != 200 {
			return nil, fmt.Errorf("API error (%d): %s", raw.status, raw.body)
		}

		var resp ChatCompletionResponse
		if err := json.Unmarshal([]byte(raw.body), &resp); err != nil {
			return nil, fmt.Errorf("unmarshal response: %w", err)
		}
		return &resp, nil
	}
	return nil, fmt.Errorf("max retries (%d) exceeded: %w", p.maxRetries, lastErr)
}

type rawResponse struct {
	status int
	body   string
}

func (p *openAICompatProvider) doRequest(ctx context.Context, body []byte) (*rawResponse, error) {
	url := p.cfg.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return &rawResponse{status: resp.StatusCode, body: string(respBody)}, nil
}

// ChatCompletionStream sends a streaming request and accumulates all chunks into a single response.
func (p *openAICompatProvider) ChatCompletionStream(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error) {
	streamReq := *req
	streamReq.Stream = true

	body, err := json.Marshal(streamReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := p.cfg.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if p.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("API error (%d): %s", resp.StatusCode, string(respBody))
	}

	return accumulateStream(resp.Body, streamReq.Model)
}

// accumulateStream reads SSE chunks and builds a final ChatCompletionResponse.
func accumulateStream(r io.Reader, model string) (*ChatCompletionResponse, error) {
	var (
		result  ChatCompletionResponse
		content strings.Builder
		scanner = bufio.NewScanner(r)
	)
	result.Model = model

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		var chunk ChatCompletionChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		result.ID = chunk.ID
		result.Model = chunk.Model
		if chunk.Usage != nil {
			result.Usage = *chunk.Usage
		}

		for _, c := range chunk.Choices {
			if s, ok := c.Delta.Content.(string); ok {
				content.WriteString(s)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan stream: %w", err)
	}

	result.Choices = []Choice{{
		Index:        0,
		Message:      ChatMessage{Role: "assistant", Content: content.String()},
		FinishReason: "stop",
	}}
	return &result, nil
}

func (m *MockProvider) ChatCompletionStream(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error) {
	return m.ChatCompletion(ctx, req)
}

// ---- Mock Provider ----

// MockProvider implements Provider for testing without real API calls.
type MockProvider struct {
	Mode string // "echo", "fixed", "error"
}

func NewMockProvider(mode string) *MockProvider {
	if mode == "" {
		mode = "echo"
	}
	return &MockProvider{Mode: mode}
}

func (m *MockProvider) ChatCompletion(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error) {
	switch m.Mode {
	case "error":
		return nil, fmt.Errorf("mock error")
	case "echo":
		return m.echoResponse(req), nil
	default:
		return m.echoResponse(req), nil
	}
}

func (m *MockProvider) echoResponse(req *ChatCompletionRequest) *ChatCompletionResponse {
	content := fmt.Sprintf("echo: model=%s", req.Model)
	for _, msg := range req.Messages {
		content += fmt.Sprintf(" content=%v", msg.Content)
	}
	return &ChatCompletionResponse{
		ID:    "mock-1",
		Model: req.Model,
		Choices: []Choice{
			{Index: 0, Message: ChatMessage{Role: "assistant", Content: content}, FinishReason: "stop"},
		},
		Usage: Usage{PromptTokens: 0, CompletionTokens: 0, TotalTokens: 0},
	}
}
