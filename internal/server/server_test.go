// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/plugin"
)

type stubExecutor struct {
	result *plugin.ExecuteTemplateReply
	err    error
}

func (e *stubExecutor) Execute(ctx context.Context, args *plugin.ExecuteTemplateArgs) (*plugin.ExecuteTemplateReply, error) {
	return e.result, e.err
}

func TestTemplateExecute_Success(t *testing.T) {
	executor := &stubExecutor{
		result: &plugin.ExecuteTemplateReply{
			Node: plugin.NodeResult{
				Phase:   plugin.PhaseSucceeded,
				Message: "done",
				Outputs: &plugin.Outputs{
					Parameters: []plugin.Parameter{{Name: "result", Value: "hi"}},
				},
			},
		},
	}
	srv := newTestServer(executor)
	defer srv.Close()

	body := `{"workflow":{"metadata":{"name":"test"}},"template":{"plugin":{"agent":{"model":"qwen-max","task":"test"}}}}`
	resp, err := http.Post(srv.URL+"/api/v1/template.execute", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var reply plugin.ExecuteTemplateReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if reply.Node.Phase != plugin.PhaseSucceeded {
		t.Errorf("expected Succeeded, got %s", reply.Node.Phase)
	}
}

func TestTemplateExecute_InvalidJSON(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/template.execute", "application/json", strings.NewReader("not json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	var reply plugin.ExecuteTemplateReply
	json.NewDecoder(resp.Body).Decode(&reply)
	if reply.Node.Phase != plugin.PhaseError {
		t.Errorf("expected Error phase, got %s", reply.Node.Phase)
	}
}

func TestTemplateExecute_NonMatchingPluginKey(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	body := `{"workflow":{"metadata":{"name":"test"}},"template":{"plugin":{"slack":{}}}}`
	resp, err := http.Post(srv.URL+"/api/v1/template.execute", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var reply plugin.ExecuteTemplateReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if reply.Node.Phase != "" {
		t.Errorf("expected empty phase (unsupported template), got %q", reply.Node.Phase)
	}
}

func TestTemplateExecute_NoPlugin(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	body := `{"workflow":{"metadata":{"name":"test"}},"template":{}}`
	resp, err := http.Post(srv.URL+"/api/v1/template.execute", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
}

func TestTemplateExecute_MethodNotAllowed(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/template.execute")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", resp.StatusCode)
	}
}

func TestTemplateExecute_NotFound(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/unknown", "application/json", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	executor := &stubExecutor{}
	srv := newTestServer(executor)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
}

func newTestServer(executor Executor) *httptest.Server {
	s := &Server{executor: executor}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/template.execute", s.handleTemplateExecute)
	mux.HandleFunc("/healthz", s.handleHealthz)
	return httptest.NewServer(mux)
}

func TestAgentRouting(t *testing.T) {
	t.Setenv("AI_ROUTING_BASE_URL", "")
	t.Setenv("AI_ROUTING_API_KEY", "")
	executor, err := plugin.NewExecutor()
	if err != nil {
		t.Fatal(err)
	}
	defer executor.Close()
	srv := newTestServer(executor)
	defer srv.Close()
	for _, tc := range []struct{ name, cfg, phase, reason string }{
		{"agent", `{"agent":{"runtime":"llm","provider":"routing","model":"test","task":"test"}}`, plugin.PhaseError, "provider routing:"},
		{"ignore ai", `{"ai":{"provider":"routing"}}`, "", ""},
		{"use only agent", `{"agent":{"provider":"routing","model":"test","task":"test"},"ai":{}}`, plugin.PhaseError, "provider routing:"},
		{"unsupported", `{"agent":{"runtime":"eino","provider":"routing"}}`, plugin.PhaseError, "unsupported runtime"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"template":{"plugin":` + tc.cfg + `}}`
			resp, err := http.Post(srv.URL+"/api/v1/template.execute", "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var reply plugin.ExecuteTemplateReply
			if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
				t.Fatal(err)
			}
			if reply.Node.Phase != tc.phase || !strings.Contains(reply.Node.Message, tc.reason) {
				t.Fatalf("want %s, got %+v", tc.phase, reply.Node)
			}
		})
	}
}

func TestRejectedRequestsDoNotLogInput(t *testing.T) {
	var logs strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	s := &Server{token: "Bearer private-token"}
	for _, token := range []string{"Bearer private-wrong", "Bearer private-token"} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/template.execute", strings.NewReader(`{"private-body":`))
		r.Header.Set("Authorization", token)
		s.handleTemplateExecute(httptest.NewRecorder(), r)
	}
	text := logs.String()
	if !strings.Contains(text, "reason=forbidden") || !strings.Contains(text, "reason=invalid_json") || strings.Contains(text, "private-") {
		t.Fatal("missing or unsafe request diagnostics")
	}
}
