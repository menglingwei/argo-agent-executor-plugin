// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
)

func TestReAct(t *testing.T) {
	for _, tc := range []struct {
		name      string
		turns     int
		bad       bool
		stream    bool
		wantCalls int
	}{
		{"multi", 3, false, false, 3}, {"limit", 1, false, false, 1}, {"escape", 3, true, false, 1}, {"stream", 3, false, true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"note": "WORKSPACE_OK"}
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				var req struct {
					Messages []struct {
						Role, Content string
						ID            string `json:"tool_call_id"`
					}
					Tools  []any
					Stream bool
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Tools) != 2 || len(req.Messages) < 2 || req.Stream != tc.stream {
					t.Errorf("request %d: %v", n, err)
					w.WriteHeader(400)
					return
				}
				last := req.Messages[len(req.Messages)-1]
				msg := map[string]any{"role": "assistant"}
				finish := "tool_calls"
				if n <= 2 {
					name, path := "list_files", "."
					if tc.bad {
						name, path = "read_file", "../outside"
					}
					if n == 2 {
						if last.Role != "tool" || last.ID != "call1" || !strings.Contains(last.Content, "note") {
							t.Errorf("bad listing: %+v", last)
						}
						name, path = "read_file", "note"
					}
					msg["tool_calls"] = []any{map[string]any{"index": 0, "id": fmt.Sprintf("call%d", n), "type": "function", "function": map[string]any{"name": name, "arguments": fmt.Sprintf(`{"path":%q}`, path)}}}
				} else {
					if last.ID != "call2" || !strings.Contains(last.Content, "WORKSPACE_OK") {
						t.Errorf("missing file: %+v", last)
					}
					msg["content"] = "REPORT_OK"
					finish = "stop"
				}
				if req.Stream {
					w.Header().Set("Content-Type", "text/event-stream")
					b, _ := json.Marshal(msg)
					fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", b, finish)
				} else {
					json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}})
				}
			}))
			defer srv.Close()
			tools := []string{"read_file", "list_files"}
			provider, err := ai.NewProvider(ai.ProviderConfig{BaseURL: srv.URL + "/v1", APIKey: "local-test"})
			if err != nil {
				t.Fatal(err)
			}
			runner := Runner{Provider: provider, Files: files, Allowed: tools}
			res, err := runner.Run(context.Background(), &runtime.Spec{TaskID: "test", Runtime: "agent", Provider: "test", Tools: tools, Task: "review", Model: "fixture", MaxTurns: tc.turns, Stream: tc.stream})
			if tc.wantCalls == 3 {
				if err != nil || res.Content != "REPORT_OK" || res.Turns != 3 {
					t.Fatalf("unexpected result %+v: %v", res, err)
				}
			} else if err == nil {
				t.Fatal("expected rejection")
			}
			if int(calls.Load()) != tc.wantCalls {
				t.Fatalf("calls %d, want %d, err %v", calls.Load(), tc.wantCalls, err)
			}
		})
	}
}

func TestLocalPolicy(t *testing.T) {
	r := Runner{Allowed: []string{"shell", "git", "write_file", "read_file"}}
	for _, path := range []string{"../a", "/etc/passwd", "link", ".git/config", "AI_DEFAULT_PROVIDER"} {
		r.Files = map[string]string{path: "secret"}
		if path == "link" || path == "AI_DEFAULT_PROVIDER" {
			r.Files = nil
		}
		if _, err := r.read(context.Background(), fileArg{Path: path}); err == nil {
			t.Errorf("allowed %s", path)
		}
	}
	for _, name := range []string{"write_file", "shell", "git", "mcp_unknown", "list_files"} {
		if _, err := r.Selection([]string{name}); err == nil {
			t.Errorf("allowed %s", name)
		}
	}
}

func TestProviderRetryWithinTurn(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ai.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Tools) != 1 || req.Tools[0].Type != "function" || req.Tools[0].Function.Name != "read_file" || req.MaxTokens == nil || *req.MaxTokens != 25 {
			t.Error("missing tool definition or sampling options")
			w.WriteHeader(400)
			return
		}
		var params struct{ Properties map[string]json.RawMessage }
		if err := json.Unmarshal(req.Tools[0].Function.Parameters, &params); err != nil || params.Properties["path"] == nil {
			t.Error("missing path schema")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"total_tokens":9}}`)
	}))
	defer srv.Close()
	p, err := ai.NewProvider(ai.ProviderConfig{BaseURL: srv.URL, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	runner := Runner{Provider: p, Allowed: []string{"read_file"}}
	res, err := runner.Run(context.Background(), &runtime.Spec{Runtime: "agent", TaskID: "retry", Provider: "test", Model: "fixture", Task: "review", Tools: runner.Allowed, MaxTurns: 1, MaxTokens: 25})
	if err != nil || res.Turns != 1 || res.TotalTokens != 9 || calls.Load() != 2 {
		t.Fatalf("result %+v after %d requests: %v", res, calls.Load(), err)
	}
}

func TestRejectInvalidBatch(t *testing.T) {
	for _, name := range []string{"unbound", "bad_args", "last_turn"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				extra := ""
				switch name {
				case "unbound":
					extra = `,{"id":"b","type":"function","function":{"name":"unbound","arguments":"{}"}}`
				case "bad_args":
					extra = `,{"id":"b","type":"function","function":{"name":"read_file","arguments":"{"}}`
				}
				fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"note\"}"}}%s]}}]}`, extra)
			}))
			defer srv.Close()
			p, err := ai.NewProvider(ai.ProviderConfig{BaseURL: srv.URL, APIKey: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			runner := Runner{Files: map[string]string{"note": "ok"}, Provider: p, Allowed: []string{"read_file"}}
			turns := 2
			if name == "last_turn" {
				turns = 1
			}
			_, err = runner.Run(context.Background(), &runtime.Spec{Runtime: "agent", TaskID: "test", Provider: "test", Model: "fixture", Task: "review", Tools: runner.Allowed, MaxTurns: turns})
			if err == nil {
				t.Fatal("invalid call accepted")
			}
			if calls.Load() != 1 {
				t.Fatal("unexpected additional request")
			}
		})
	}
}

func TestSystemPromptAgentHistory(t *testing.T) {
	for _, prompt := range []string{"", "Review Go.\nUse Chinese."} {
		messages := history(initialMessages(&runtime.Spec{SystemPrompt: prompt, Task: "Review this"}))
		want := toolPolicy
		if prompt != "" {
			want += "\n\n" + prompt
		}
		if len(messages) != 2 || messages[0].Role != "system" || messages[0].Content != want || messages[1].Role != "user" || messages[1].Content != "Review this" {
			t.Fatal("tool policy or user/system boundary lost")
		}
	}
}
