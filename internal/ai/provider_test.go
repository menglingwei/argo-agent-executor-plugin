package ai

import (
	"context"
	"testing"
)

func TestMockProvider_Echo(t *testing.T) {
	p := NewMockProvider("echo")
	resp, err := p.ChatCompletion(context.Background(), &ChatCompletionRequest{
		Model:    "qwen3.8-max",
		Messages: []ChatMessage{{Role: "user", Content: "hello"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Model != "qwen3.8-max" {
		t.Errorf("expected model qwen3.8-max, got %s", resp.Model)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	content := resp.Choices[0].Message.Content.(string)
	if content == "" {
		t.Error("expected non-empty content")
	}
}

func TestMockProvider_Error(t *testing.T) {
	p := NewMockProvider("error")
	_, err := p.ChatCompletion(context.Background(), &ChatCompletionRequest{
		Model:    "qwen3.8-max",
		Messages: []ChatMessage{{Role: "user", Content: "hello"}},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestProviderConfig(t *testing.T) {
	p := NewProvider(ProviderConfig{
		Name:    "test",
		BaseURL: "http://localhost:9999",
		APIKey:  "sk-test",
	})
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
	// Verify it fails to connect (expected, no server at localhost:9999)
	_, err := p.ChatCompletion(context.Background(), &ChatCompletionRequest{
		Model:    "test",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected connection error, got nil")
	}
}
