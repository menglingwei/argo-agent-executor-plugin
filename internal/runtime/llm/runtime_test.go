// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"testing"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
)

func TestResolveImage_URL(t *testing.T) {
	url, err := resolveImage("https://example.com/img.png")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://example.com/img.png" {
		t.Errorf("expected same URL, got %s", url)
	}
}

func TestExtractContent_String(t *testing.T) {
	if got := extractContent("hello"); got != "hello" {
		t.Errorf("expected 'hello', got %q", got)
	}
}

func TestExtractContent_Multimodal(t *testing.T) {
	content := []interface{}{
		map[string]interface{}{"type": "image_url"},
		map[string]interface{}{"type": "text", "text": "world"},
	}
	if got := extractContent(content); got != "world" {
		t.Errorf("expected 'world', got %q", got)
	}
}

func TestSystemPromptMessages(t *testing.T) {
	for _, image := range []string{"", "https://example.com/input.png"} {
		for _, prompt := range []string{"", "Review Go.\nUse Chinese."} {
			messages, err := buildMessages(&runtime.Spec{SystemPrompt: prompt, Task: "Review this", Image: image})
			if err != nil {
				t.Fatal(err)
			}
			if prompt != "" {
				if len(messages) != 2 || messages[0].Role != "system" || messages[0].Content != prompt {
					t.Fatal("invalid system message")
				}
				messages = messages[1:]
			}
			if len(messages) != 1 || messages[0].Role != "user" {
				t.Fatal("invalid user message")
			}
			if image == "" {
				if messages[0].Content != "Review this" {
					t.Fatal("unexpected task")
				}
			} else {
				parts, ok := messages[0].Content.([]ai.ContentPart)
				if !ok || len(parts) != 2 || parts[0].ImageURL == nil || parts[0].ImageURL.URL != image || parts[1].Text != "Review this" {
					t.Fatal("invalid multimodal message")
				}
			}
		}
	}
}

func TestFinalText(t *testing.T) {
	for _, tc := range []struct {
		content              any
		finish, format, want string
		problem              error
	}{
		{nil, "stop", "", "", ai.ErrEmptyResponse},
		{"   ", "stop", "", "", ai.ErrEmptyResponse},
		{"partial", "length", "", "", ai.ErrOutputLimit},
		{"", "content_filter", "", "", ai.ErrIncomplete},
		{"{}", "tool_calls", "", "", ai.ErrIncomplete},
		{"broken", "stop", "json", "", ai.ErrInvalidJSON},
		{"{}", "stop", "json", "{}", nil},
		{[]any{map[string]any{"type": "text", "text": "A"}, map[string]any{"type": "text", "text": "B"}}, "", "", "AB", nil},
	} {
		got, err := finalText(ai.Choice{Message: ai.ChatMessage{Content: tc.content}, FinishReason: tc.finish}, tc.format)
		if got != tc.want || err != tc.problem {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
}
