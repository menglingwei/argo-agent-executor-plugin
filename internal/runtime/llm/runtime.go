// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
)

type Runner struct{ Provider ai.Provider }

var _ runtime.Runner = Runner{}

func (r Runner) Run(ctx context.Context, spec *runtime.Spec) (*runtime.Result, error) {
	p := r.Provider
	messages, err := buildMessages(spec)
	if err != nil {
		return nil, err
	}
	resp, err := spec.Complete(ctx, p, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("AI API: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}
	content, err := finalText(resp.Choices[0], spec.OutputFormat)
	if err != nil {
		return nil, err
	}
	return &runtime.Result{
		Model: resp.Model, Task: spec.Task, Content: content,
		PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens, TotalTokens: resp.Usage.TotalTokens,
	}, nil
}

func buildMessages(spec *runtime.Spec) ([]ai.ChatMessage, error) {
	task := spec.Task
	if spec.OutputFormat == "json" {
		task += "\n\nOutput in valid JSON format only."
	}
	var content any = task
	if spec.Image != "" {
		imageURL, err := resolveImage(spec.Image)
		if err != nil {
			return nil, fmt.Errorf("resolve image: %w", err)
		}
		content = []ai.ContentPart{
			{Type: "image_url", ImageURL: &ai.ImageURL{URL: imageURL}},
			{Type: "text", Text: task},
		}
	}
	var messages []ai.ChatMessage
	if spec.SystemPrompt != "" {
		messages = append(messages, ai.ChatMessage{Role: "system", Content: spec.SystemPrompt})
	}
	return append(messages, ai.ChatMessage{Role: "user", Content: content}), nil
}

func resolveImage(image string) (string, error) {
	if strings.HasPrefix(image, "http://") || strings.HasPrefix(image, "https://") || strings.HasPrefix(image, "data:") {
		return image, nil
	}
	return "", fmt.Errorf("image must be an HTTP(S) or data URL")
}

func finalText(choice ai.Choice, format string) (string, error) {
	if err := ai.CheckFinish(choice.FinishReason, false); err != nil {
		return "", err
	}
	content := extractContent(choice.Message.Content)
	if strings.TrimSpace(content) == "" {
		return "", ai.ErrEmptyResponse
	}
	if format == "json" && !json.Valid([]byte(content)) {
		return "", ai.ErrInvalidJSON
	}
	return content, nil
}

func extractContent(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var text strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]interface{}); ok && m["type"] == "text" {
				if t, ok := m["text"].(string); ok {
					text.WriteString(t)
				}
			}
		}
		return text.String()
	}
	return ""
}
