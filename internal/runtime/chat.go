// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package runtime

import (
	"context"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
)

// Complete sends one model turn using the same sampling and transport settings for both runtimes.
func (spec *Spec) Complete(ctx context.Context, p ai.Provider, messages []ai.ChatMessage, tools []ai.Tool) (*ai.ChatCompletionResponse, error) {
	req := &ai.ChatCompletionRequest{Model: spec.Model, Messages: messages, Tools: tools}
	if spec.Temperature > 0 {
		req.Temperature = &spec.Temperature
	}
	if spec.TopP > 0 {
		req.TopP = &spec.TopP
	}
	if spec.MaxTokens > 0 {
		req.MaxTokens = &spec.MaxTokens
	}
	if spec.Seed > 0 {
		req.Seed = &spec.Seed
	}
	if spec.OutputFormat == "json" {
		req.ResponseFormat = &ai.ResponseFormat{Type: "json_object"}
	}

	if spec.Stream {
		return p.ChatCompletionStream(ctx, req)
	}
	return p.ChatCompletion(ctx, req)
}
