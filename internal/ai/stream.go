// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package ai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type partialCall struct {
	id, kind   string
	name, args strings.Builder
}

type partialChoice struct {
	content, reasoning strings.Builder
	calls              map[int]*partialCall
	finish             string
}

func (c *partialChoice) append(d ChunkChoice) error {
	if c.finish != "" {
		return errors.New("delta after finish_reason")
	}
	if text, ok := d.Delta.Content.(string); ok {
		c.content.WriteString(text)
	}
	c.reasoning.WriteString(d.Delta.ReasoningContent)
	for _, delta := range d.Delta.ToolCalls {
		if delta.Index == nil || *delta.Index < 0 {
			return errors.New("missing or invalid tool call index")
		}
		index := *delta.Index
		call := c.calls[index]
		if call == nil {
			call = &partialCall{}
			c.calls[index] = call
		}
		if delta.ID != "" {
			if call.id != "" && call.id != delta.ID {
				return errors.New("conflicting tool call IDs")
			}
			call.id = delta.ID
		}
		if delta.Type != "" {
			if delta.Type != "function" {
				return errors.New("unsupported tool call type")
			}
			call.kind = delta.Type
		}
		call.name.WriteString(delta.Function.Name)
		call.args.WriteString(delta.Function.Arguments)
	}
	if d.FinishReason != nil {
		c.finish = *d.FinishReason
	}
	return nil
}

// Accumulate each choice and tool index independently. No partial tool call
// is returned to a dispatcher, even when the connection ends on valid JSON.
func accumulateStream(r io.Reader, model string) (*ChatCompletionResponse, error) {
	result := &ChatCompletionResponse{Model: model}
	choices := make(map[int]*partialChoice)
	const maxBytes = 4 << 20
	scanner := bufio.NewScanner(io.LimitReader(r, maxBytes+1))
	scanner.Buffer(make([]byte, 64<<10), maxBytes)
	done := false
	for scanner.Scan() {
		line, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data := strings.TrimSpace(line)
		if data == "[DONE]" {
			done = true
			break
		}
		if data == "" {
			continue
		}
		var chunk ChatCompletionChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil, fmt.Errorf("invalid SSE data: %w", err)
		}
		if chunk.Choices == nil && chunk.Usage == nil {
			return nil, errors.New("unexpected SSE response")
		}
		if chunk.ID != "" {
			result.ID = chunk.ID
		}
		if chunk.Model != "" {
			result.Model = chunk.Model
		}
		if chunk.Usage != nil {
			result.Usage = *chunk.Usage
		}
		for _, delta := range chunk.Choices {
			part := choices[delta.Index]
			if part == nil {
				part = &partialChoice{calls: make(map[int]*partialCall)}
				choices[delta.Index] = part
			}
			if err := part.append(delta); err != nil {
				return nil, err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan stream: %w", err)
	}
	if !done {
		return nil, fmt.Errorf("stream ended before [DONE]: %w", io.ErrUnexpectedEOF)
	}
	for i := 0; i < len(choices); i++ {
		part := choices[i]
		if part == nil {
			return nil, errors.New("invalid choice indices")
		}
		msg := ChatMessage{Role: "assistant", Content: part.content.String(), ReasoningContent: part.reasoning.String()}
		for j := 0; j < len(part.calls); j++ {
			call := part.calls[j]
			if call == nil {
				return nil, errors.New("invalid tool call indices")
			}
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{ID: call.id, Type: call.kind, Function: FunctionCall{Name: call.name.String(), Arguments: call.args.String()}})
		}
		result.Choices = append(result.Choices, Choice{Index: i, Message: msg, FinishReason: part.finish})
	}
	return checkedResponse(result)
}
