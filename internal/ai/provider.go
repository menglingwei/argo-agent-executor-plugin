// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Provider sends chat completion requests to an AI backend.
type Provider interface {
	ChatCompletion(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error)
	// ChatCompletionStream sends a streaming request and accumulates all chunks.
	// Returns a single response identical to ChatCompletion.
	ChatCompletionStream(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error)
}

// openAICompatProvider implements Provider for any OpenAI-compatible API.
type openAICompatProvider struct {
	cfg        ProviderConfig
	httpClient *http.Client
	maxRetries int
}

// NewProvider creates a Provider from config.
func NewProvider(cfg ProviderConfig) (Provider, error) {
	// The executor supplies one deadline covering retries and response streaming.
	return NewProviderWithOptions(cfg, 0, 3)
}

// NewProviderWithOptions creates a Provider with custom settings.
func NewProviderWithOptions(cfg ProviderConfig, timeout time.Duration, maxRetries int) (Provider, error) {
	cfg, err := cfg.Normalize()
	if err != nil {
		return nil, err
	}
	return &openAICompatProvider{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		maxRetries: maxRetries,
	}, nil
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

		if raw.status == http.StatusTooManyRequests || raw.status >= 500 {
			lastErr = &HTTPError{Status: raw.status}
			continue
		}
		if raw.status != http.StatusOK {
			return nil, &HTTPError{Status: raw.status}
		}

		var resp ChatCompletionResponse
		if err := json.Unmarshal(raw.body, &resp); err != nil {
			return nil, fmt.Errorf("unmarshal response: %w", err)
		}
		return checkedResponse(&resp)
	}
	return nil, fmt.Errorf("max retries (%d) exceeded: %w", p.maxRetries, lastErr)
}

// HTTPError deliberately excludes provider response text.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("provider HTTP %d", e.Status) }

type rawResponse struct {
	status int
	body   []byte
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

	if resp.StatusCode != http.StatusOK {
		return &rawResponse{status: resp.StatusCode}, nil
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(respBody) > 4<<20 {
		return nil, fmt.Errorf("response exceeds 4 MiB")
	}
	return &rawResponse{status: resp.StatusCode, body: respBody}, nil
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

	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{Status: resp.StatusCode}
	}

	return accumulateStream(resp.Body, streamReq.Model)
}
