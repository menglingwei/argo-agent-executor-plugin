// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
)

// chatModel bridges one Eino conversation to the shared chat protocol.
type chatModel struct {
	provider ai.Provider
	spec     *runtime.Spec
	result   *runtime.Result
	tools    []ai.Tool
}

var ErrTurns = errors.New("maxTurns exhausted")

func (m chatModel) WithTools(infos []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m.tools = make([]ai.Tool, 0, len(infos))
	for _, info := range infos {
		params, err := info.ParamsOneOf.ToJSONSchema()
		if err != nil {
			return nil, err
		}
		raw := json.RawMessage(`{"type":"object","properties":{}}`)
		if params != nil {
			raw, err = json.Marshal(params)
			if err != nil {
				return nil, err
			}
		}
		m.tools = append(m.tools, ai.Tool{Type: "function", Function: ai.FunctionDefinition{Name: info.Name, Description: info.Desc, Parameters: raw}})
	}
	return m, nil
}

func history(in []*schema.Message) []ai.ChatMessage {
	messages := make([]ai.ChatMessage, 0, len(in))
	for _, item := range in {
		msg := ai.ChatMessage{Role: string(item.Role), Content: item.Content, ToolCallID: item.ToolCallID, ReasoningContent: item.ReasoningContent}
		for _, c := range item.ToolCalls {
			msg.ToolCalls = append(msg.ToolCalls, ai.ToolCall{ID: c.ID, Type: c.Type, Function: ai.FunctionCall{Name: c.Function.Name, Arguments: c.Function.Arguments}})
		}
		messages = append(messages, msg)
	}
	return messages
}

// MaxStep counts graph nodes. Check model decisions separately before dispatch.
func (m chatModel) Generate(ctx context.Context, in []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if m.result.Turns >= m.spec.MaxTurns {
		return nil, ErrTurns
	}
	m.result.Turns++
	resp, err := m.spec.Complete(ctx, m.provider, history(in), m.tools)
	if err != nil {
		return nil, err
	}
	if resp == nil || len(resp.Choices) != 1 {
		return nil, errors.New("expected a single agent response")
	}
	choice := resp.Choices[0]
	if err := ai.CheckFinish(choice.FinishReason, true); err != nil {
		return nil, err
	}
	calls := choice.Message.ToolCalls
	if len(calls) > 0 && m.result.Turns >= m.spec.MaxTurns {
		return nil, ErrTurns
	}
	if len(calls) > 8 {
		return nil, errors.New("too many tool calls in turn")
	}
	u := resp.Usage
	m.result.TotalTokens += u.TotalTokens
	m.result.PromptTokens += u.PromptTokens
	m.result.CompletionTokens += u.CompletionTokens
	text, _ := choice.Message.Content.(string)
	msg := &schema.Message{
		Role: schema.Assistant, Content: text,
		ReasoningContent: choice.Message.ReasoningContent,
		ResponseMeta: &schema.ResponseMeta{
			FinishReason: choice.FinishReason,
			Usage:        &schema.TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: u.TotalTokens},
		},
	}
	for _, call := range calls {
		if !m.bound(call.Function.Name) {
			return nil, ErrTool
		}
		msg.ToolCalls = append(msg.ToolCalls, schema.ToolCall{ID: call.ID, Type: call.Type, Function: schema.FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments}})
	}
	return msg, nil
}

func (m chatModel) bound(name string) bool {
	for _, t := range m.tools {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

// The Provider consumes SSE when requested. Expose only the validated turn
// to Eino so a partial stream cannot trigger side effects.
func (m chatModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, in, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{msg}), nil
}
