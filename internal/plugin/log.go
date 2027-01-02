// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime/agent"
)

func (args *ExecuteTemplateArgs) Logger() *slog.Logger {
	l := slog.Default()
	if args.Workflow != nil && args.Workflow.Metadata != nil {
		m := args.Workflow.Metadata
		l = l.With("namespace", m.Namespace, "workflow", m.Name, "uid", m.UID)
	}
	if args.Template != nil {
		l = l.With("template", args.Template.Name)
	}
	return l
}

// The Argo message can include user input. Log only a controlled diagnostic.
func reject(l *slog.Logger, reason, message string) (*ExecuteTemplateReply, error) {
	l.Error("task rejected", "phase", PhaseError, "reason", reason)
	return &ExecuteTemplateReply{Node: NodeResult{Phase: PhaseError, Message: message}}, nil
}

// Never log the error chain verbatim. It can contain HTTP bodies, URLs,
// model messages or tool arguments, even when wrapped by Eino.
func failureReason(err error) string {
	var api *ai.HTTPError
	var dns *net.DNSError
	var network net.Error
	var syntax *json.SyntaxError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &api):
		return "provider_http"
	case errors.Is(err, agent.ErrTurns):
		return "max_turns"
	case errors.Is(err, agent.ErrTool):
		return "tool_error"
	case errors.Is(err, agent.ErrMCP):
		return "mcp_setup"
	case errors.As(err, &dns):
		return "dns_error"
	case errors.As(err, &network):
		return "network_error"
	case errors.Is(err, ai.ErrEmptyResponse):
		return "empty_response"
	case errors.Is(err, ai.ErrOutputLimit):
		return "output_limit"
	case errors.Is(err, ai.ErrInvalidJSON):
		return "invalid_json_output"
	case errors.Is(err, ai.ErrIncomplete), errors.Is(err, io.ErrUnexpectedEOF):
		return "incomplete_response"
	case errors.As(err, &syntax):
		return "invalid_json"
	default:
		return "runtime_error"
	}
}
