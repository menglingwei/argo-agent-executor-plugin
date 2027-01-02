// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime/agent"
)

func TestAgentFailureLoggedOnceBeforePoll(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private-response", http.StatusForbidden)
	}))
	defer srv.Close()
	t.Setenv("AI_TEST_BASE_URL", srv.URL)
	t.Setenv("AI_TEST_API_KEY", "private-key")
	t.Setenv("AGENT_TOOLS", "read_file")
	e := newTestExecutor(t)
	defer e.Close()
	args := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Namespace: "demo", Name: "wf", UID: "uid"}},
		Template: &Template{Name: "review", Plugin: map[string]json.RawMessage{"agent": json.RawMessage(`{"runtime":"agent","taskId":"report","model":"fixture","provider":"test","tools":["read_file"],"task":"private-prompt"}`)}}}
	reply, err := e.Execute(t.Context(), args)
	if err != nil || reply.Node.Phase != PhaseRunning {
		t.Fatalf("start: %v %v", reply, err)
	}
	select {
	case <-e.tasks["agent:uid:report:0"].done:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
	before := logs.String()
	for _, field := range []string{"level=ERROR", "namespace=demo", "workflow=wf", "template=review", "task_id=report", "attempt=0", "runtime=agent", "provider=test", "model=fixture", "http_status=403", "reason=provider_http", "phase=Failed", "elapsed="} {
		if !strings.Contains(before, field) {
			t.Errorf("missing %s in %s", field, before)
		}
	}
	for range 2 {
		reply, err = e.Execute(t.Context(), args)
		if err != nil || reply.Node.Phase != PhaseFailed {
			t.Fatal("expected failed poll")
		}
	}
	if logs.String() != before || strings.Count(before, "task failed") != 1 || strings.Contains(before, "private-") {
		t.Fatal("duplicate or unsafe logs")
	}
}

func TestFailureReason(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "deadline_exceeded"},
		{context.Canceled, "canceled"},
		{agent.ErrTurns, "max_turns"},
		{agent.ErrTool, "tool_error"},
		{agent.ErrMCP, "mcp_setup"},
		{&net.DNSError{Name: "private-host"}, "dns_error"},
		{&net.OpError{Op: "dial", Err: io.EOF}, "network_error"},
		{io.ErrUnexpectedEOF, "incomplete_response"},
		{&json.SyntaxError{}, "invalid_json"},
		{errors.New("private-detail"), "runtime_error"},
	} {
		if got := failureReason(fmt.Errorf("private-context: %w", tc.err)); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
