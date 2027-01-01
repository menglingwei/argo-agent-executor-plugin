package ai

import (
	"encoding/json"
	"errors"
	"strings"
)

// Validate a whole batch before allowing the first tool to run.
func checkedResponse(resp *ChatCompletionResponse) (*ChatCompletionResponse, error) {
	if len(resp.Choices) == 0 {
		return nil, errors.New("no choices in response")
	}
	for _, choice := range resp.Choices {
		calls := choice.Message.ToolCalls
		if (choice.FinishReason == "tool_calls") != (len(calls) > 0) {
			return nil, errors.New("inconsistent tool call finish reason")
		}
		seen := make(map[string]bool)
		for _, call := range calls {
			if strings.TrimSpace(call.ID) == "" || seen[call.ID] || call.Type != "function" || strings.TrimSpace(call.Function.Name) == "" {
				return nil, errors.New("invalid or duplicate tool call")
			}
			seen[call.ID] = true
			args := strings.TrimSpace(call.Function.Arguments)
			if !strings.HasPrefix(args, "{") || !json.Valid([]byte(args)) {
				return nil, errors.New("invalid tool arguments")
			}
		}
	}
	return resp, nil
}
