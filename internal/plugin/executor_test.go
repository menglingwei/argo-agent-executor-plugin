// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseSpec_Valid(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"agent": json.RawMessage(`{"provider":"test","model":"qwen-max","task":"hello"}`),
		},
	}
	spec, err := parseSpec(tmpl)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spec.Model != "qwen-max" {
		t.Errorf("expected model qwen-max, got %s", spec.Model)
	}
	if spec.Task != "hello" {
		t.Errorf("expected task hello, got %s", spec.Task)
	}
}

func TestParseSpec_MissingPlugin(t *testing.T) {
	_, err := parseSpec(&Template{})
	if err == nil {
		t.Fatal("expected error for missing plugin")
	}
}

func TestParseSpec_MissingAgentKey(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"other": json.RawMessage(`{}`),
		},
	}
	_, err := parseSpec(tmpl)
	if err == nil {
		t.Fatal("expected error for missing agent key")
	}
}

func TestParseSpec_MissingModel(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"agent": json.RawMessage(`{"provider":"test","task":"hello"}`),
		},
	}
	_, err := parseSpec(tmpl)
	if err == nil {
		t.Fatal("expected error for missing model")
	}
}

func TestParseSpec_MissingTask(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"agent": json.RawMessage(`{"provider":"test","model":"qwen-max"}`),
		},
	}
	_, err := parseSpec(tmpl)
	if err == nil {
		t.Fatal("expected error for missing task")
	}
}

func TestExecute_MissingPlugin(t *testing.T) {
	exec := newTestExecutor(t)
	args := &ExecuteTemplateArgs{Template: &Template{}}
	reply, err := exec.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply.Node.Phase != PhaseError {
		t.Errorf("expected Error phase, got %s", reply.Node.Phase)
	}
}

func TestExecute_RealProviderStartsAsync(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"model": "qwen-max",
			"choices": []map[string]interface{}{
				{
					"index":         0,
					"finish_reason": "stop",
					"message":       map[string]interface{}{"role": "assistant", "content": "world"},
				},
			},
			"usage": map[string]interface{}{
				"prompt_tokens":     5,
				"completion_tokens": 1,
				"total_tokens":      6,
			},
		})
	}))
	defer srv.Close()

	exec := testExecutor(t, srv.URL)
	args := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf-async"}},
		Template: &Template{
			Name: "agent-task",
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"qwen-max","task":"hello"}`),
			},
		},
	}

	// First call: should return Running with requeue
	reply, err := exec.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply.Node.Phase != PhaseRunning {
		t.Errorf("expected Running, got %s", reply.Node.Phase)
	}
	if reply.Requeue == "" {
		t.Error("expected requeue on first async call")
	}

	// Second call immediately: should still be Running (server sleeps 300ms)
	reply, err = exec.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply.Node.Phase != PhaseRunning {
		t.Errorf("expected Running on second call, got %s", reply.Node.Phase)
	}

	// Wait for AI call to finish
	time.Sleep(400 * time.Millisecond)

	// Third call: should return Succeeded with result
	reply, err = exec.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply.Node.Phase != PhaseSucceeded {
		t.Errorf("expected Succeeded, got %s (msg=%s)", reply.Node.Phase, reply.Node.Message)
	}
	if reply.Node.Outputs == nil || len(reply.Node.Outputs.Parameters) != 1 {
		t.Fatalf("expected 1 output parameter, got %v", reply.Node.Outputs)
	}
	if reply.Node.Outputs.Parameters[0].Value != "world" {
		t.Errorf("expected 'world', got %q", reply.Node.Outputs.Parameters[0].Value)
	}
	if reply.Requeue != "" {
		t.Error("should not have requeue after completion")
	}
}

func TestExecute_RealProviderFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("private response"))
	}))
	defer srv.Close()

	exec := testExecutor(t, srv.URL)
	args := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf-fail"}},
		Template: &Template{
			Name: "agent-task",
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"qwen-max","task":"hello"}`),
			},
		},
	}

	// First call: Running
	reply, _ := exec.Execute(context.Background(), args)
	if reply.Node.Phase != PhaseRunning {
		t.Fatalf("expected Running, got %s", reply.Node.Phase)
	}

	// Poll until Failed
	var err error
	for i := 0; i < 20; i++ {
		time.Sleep(50 * time.Millisecond)
		reply, err = exec.Execute(context.Background(), args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if reply.Node.Phase == PhaseFailed {
			if reply.Node.Message != "task failed: provider_http (HTTP 400)" {
				t.Fatal("unexpected provider failure message")
			}
			return
		}
		if reply.Node.Phase != PhaseRunning {
			t.Fatalf("unexpected phase: %s", reply.Node.Phase)
		}
	}
	t.Errorf("expected Failed after polling, got %s (msg=%s)", reply.Node.Phase, reply.Node.Message)
}

func TestParseSpec_RequiresModelForEveryProvider(t *testing.T) {
	for _, provider := range []string{"mock", "echo", "dashscope"} {
		for _, field := range []string{"", `,"model":"  "`, `,"model":null`} {
			raw := json.RawMessage(fmt.Sprintf(`{"provider":%q,"task":"test"%s}`, provider, field))
			if _, err := parseSpec(&Template{Plugin: map[string]json.RawMessage{"agent": raw}}); err == nil || err.Error() != "model is required" {
				t.Fatalf("unexpected validation for %s: %v", raw, err)
			}
		}
	}
}

func TestTaskKey_DifferentTasks(t *testing.T) {
	args1 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"a","task":"review code"}`),
			},
		},
	}
	args2 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"a","task":"fix code"}`),
			},
		},
	}
	if taskKey(args1) == taskKey(args2) {
		t.Error("expected different task keys for different tasks")
	}
}

func TestTaskKey_SameTask(t *testing.T) {
	args1 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"a","task":"hello"}`),
			},
		},
	}
	args2 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"test","model":"a","task":"hello"}`),
			},
		},
	}
	if taskKey(args1) != taskKey(args2) {
		t.Error("expected same task key for identical tasks")
	}
}

func TestAgentTemperature(t *testing.T) {
	for _, value := range []string{`0.1`, `"0.1"`} {
		spec, err := parseSpec(&Template{Plugin: map[string]json.RawMessage{"agent": json.RawMessage(`{"provider":"test","model":"test","task":"test","temperature":` + value + `}`)}})
		if err != nil {
			t.Fatal(err)
		}
		if spec.Temperature != 0.1 || spec.Runtime != "llm" {
			t.Fatalf("unexpected defaults or temperature: %+v", spec)
		}
	}
}

func TestTaskTimeout(t *testing.T) {
	t.Setenv("AI_DEFAULT_PROVIDER", "")
	t.Setenv("AI_TASK_TIMEOUT", "3m")
	exec := newTestExecutor(t)
	if exec.policy.taskTimeout != 3*time.Minute {
		t.Fatal("default task timeout ignored")
	}
	for _, v := range []string{"0s", "-1m", "bad"} {
		args := &ExecuteTemplateArgs{Template: &Template{Plugin: map[string]json.RawMessage{"agent": json.RawMessage(`{"provider":"test","model":"test","task":"test","timeout":"` + v + `"}`)}}}
		reply, err := exec.Execute(context.Background(), args)
		if err != nil || reply.Node.Phase != PhaseError {
			t.Fatalf("accepted invalid timeout %q", v)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	exec = testExecutor(t, srv.URL)
	args := &ExecuteTemplateArgs{Template: &Template{Plugin: map[string]json.RawMessage{"agent": json.RawMessage(`{"provider":"test","model":"probe","task":"timeout","timeout":"100ms"}`)}}}
	first, err := exec.Execute(context.Background(), args)
	if err != nil || first.Node.Phase != PhaseRunning {
		t.Fatalf("start: %v %v", first, err)
	}
	select {
	case <-exec.tasks[taskKey(args)].done:
	case <-time.After(2 * time.Second):
		t.Fatal("task deadline did not interrupt retries")
	}
	reply, err := exec.Execute(context.Background(), args)
	if err != nil || reply.Node.Phase != PhaseFailed || reply.Node.Message != "AI task timed out after 100ms" || reply.Requeue != "" {
		t.Fatalf("unexpected timeout: %+v %v", reply, err)
	}
}

func TestCleanupUsesCompletionTime(t *testing.T) {
	e := newTestExecutor(t)
	old := time.Now().Add(-2 * e.policy.maxTaskAge)
	done := make(chan struct{})
	close(done)
	e.tasks["running"] = &taskState{started: old, done: make(chan struct{})}
	e.tasks["recent"] = &taskState{started: old, finished: time.Now(), done: done}
	e.tasks["stale"] = &taskState{started: old, finished: old, done: done}
	e.cleanupExpired()
	if len(e.tasks) != 2 || e.tasks["running"] == nil || e.tasks["recent"] == nil {
		t.Fatalf("unexpected retained tasks: %v", e.tasks)
	}
}

func testExecutor(t *testing.T, endpoint string) *Executor {
	t.Helper()
	t.Setenv("AI_DEFAULT_PROVIDER", "test")
	t.Setenv("AI_TEST_BASE_URL", endpoint)
	t.Setenv("AI_TEST_API_KEY", "test-key")
	return newTestExecutor(t)
}

func TestMissingProviderFailsBeforeDispatch(t *testing.T) {
	e := testExecutor(t, "http://model/v1")
	for _, runtime := range []string{"llm", "agent"} {
		for _, field := range []string{"", `"provider":"",`, `"provider":" ",`, `"provider":null,`} {
			raw := json.RawMessage(`{` + field + `"runtime":"` + runtime + `","taskId":"review","model":"m","task":"test","tools":["list_files"]}`)
			args := &ExecuteTemplateArgs{Template: &Template{Plugin: map[string]json.RawMessage{"agent": raw}}}
			reply, err := e.Execute(context.Background(), args)
			if err != nil || reply.Node.Phase != PhaseError || !strings.Contains(reply.Node.Message, "plugin.agent.provider") || reply.Requeue != "" || len(e.tasks) != 0 {
				t.Fatalf("invalid provider dispatched for %s: %+v %v", raw, reply, err)
			}
		}
	}
}

func TestAgentAttempt(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%v", stop), func(t *testing.T) {
			var calls atomic.Int32
			started := make(chan struct{})
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				if calls.Add(1) == 1 {
					close(started)
				}
				select {
				case <-release:
					fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
				case <-r.Context().Done():
				}
			}))
			defer srv.Close()
			t.Setenv("AI_TEST_BASE_URL", srv.URL)
			t.Setenv("AI_TEST_API_KEY", "fake")
			t.Setenv("AGENT_TOOLS", "read_file")
			e := newTestExecutor(t)
			defer e.Close()
			args := &ExecuteTemplateArgs{Workflow: &Workflow{Metadata: &WorkflowMetadata{UID: "uid"}}, Template: &Template{Plugin: map[string]json.RawMessage{}}}
			run := func(task string) string {
				args.Template.Plugin["agent"] = json.RawMessage(fmt.Sprintf(`{"runtime":"agent","taskId":"review","provider":"test","model":"fixture","tools":["read_file"],"task":%q}`, task))
				reply, err := e.Execute(t.Context(), args)
				if err != nil {
					t.Fatal(err)
				}
				return reply.Node.Phase
			}
			if run("check") != PhaseRunning {
				t.Fatal("not started")
			}
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("no model request")
			}
			if run("check") != PhaseRunning || run("other") != PhaseError {
				t.Fatal("attempt conflict")
			}
			want := PhaseSucceeded
			if stop {
				e.Close()
				want = PhaseFailed
			} else {
				close(release)
			}
			select {
			case <-e.tasks["agent:uid:review:0"].done:
			case <-time.After(5 * time.Second):
				t.Fatal("task did not stop")
			}
			// Both the first terminal poll and a replay must reuse the original call.
			for poll := range 2 {
				if got := run("check"); got != want || calls.Load() != 1 {
					t.Fatalf("poll %d: phase=%s, want %s with one model call, got %d", poll, got, want, calls.Load())
				}
			}
		})
	}
}

func newTestExecutor(t *testing.T) *Executor {
	t.Helper()
	e, err := NewExecutor()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}
