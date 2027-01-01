// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

// Package runtime defines the common per-attempt model execution contract.
package runtime

import "context"

// Runner executes inside the process that owns the model credentials.
type Runner interface {
	Run(context.Context, *Spec) (*Result, error)
}

type Spec struct {
	TaskID       string   `json:"taskId,omitempty"`
	Attempt      string   `json:"attempt,omitempty"`
	MaxTurns     int      `json:"maxTurns,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	Workspace    string   `json:"workspace,omitempty"`
	Timeout      string   `json:"timeout,omitempty"`
	Runtime      string   `json:"runtime,omitempty"`
	Provider     string   `json:"provider,omitempty"`
	Model        string   `json:"model"`
	SystemPrompt string   `json:"systemPrompt,omitempty"`
	Task         string   `json:"task"`
	Image        string   `json:"image,omitempty"`
	Temperature  float64  `json:"temperature,omitempty"`
	TopP         float64  `json:"topP,omitempty"`
	MaxTokens    int      `json:"maxTokens,omitempty"`
	Seed         int      `json:"seed,omitempty"`
	Stream       bool     `json:"stream,omitempty"`
	OutputFormat string   `json:"outputFormat,omitempty"`
}

type Result struct {
	Turns                                       int
	Model, Task, Content                        string
	PromptTokens, CompletionTokens, TotalTokens int
}
