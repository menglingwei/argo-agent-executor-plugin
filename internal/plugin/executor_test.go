package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/menglingwei/argo-agent-executor-plugin/internal/ai"
)

func testProvider(baseURL string) ai.Provider {
	return ai.NewProvider(ai.ProviderConfig{
		Name:    "test",
		BaseURL: baseURL,
		APIKey:  "test-key",
	})
}

func TestParseSpec_Valid(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"agent": json.RawMessage(`{"model":"qwen-max","task":"hello"}`),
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
			"agent": json.RawMessage(`{"task":"hello"}`),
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
			"agent": json.RawMessage(`{"model":"qwen-max"}`),
		},
	}
	_, err := parseSpec(tmpl)
	if err == nil {
		t.Fatal("expected error for missing task")
	}
}

func TestExecute_MockProvider(t *testing.T) {
	exec := NewExecutor(ai.NewMockProvider("echo"))
	args := &ExecuteTemplateArgs{
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"provider":"mock","model":"test","task":"hello"}`),
			},
		},
	}
	reply, err := exec.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply.Node.Phase != PhaseSucceeded {
		t.Errorf("expected Succeeded, got %s", reply.Node.Phase)
	}
	if reply.Requeue != "" {
		t.Error("mock should not return requeue")
	}
}

func TestExecute_MissingPlugin(t *testing.T) {
	exec := NewExecutor(nil)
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

	exec := NewExecutor(testProvider(srv.URL))
	args := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf-async"}},
		Template: &Template{
			Name: "agent-task",
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"model":"qwen-max","task":"hello"}`),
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
	}))
	defer srv.Close()

	exec := NewExecutor(testProvider(srv.URL))
	args := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf-fail"}},
		Template: &Template{
			Name: "agent-task",
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"model":"qwen-max","task":"hello"}`),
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
			return
		}
		if reply.Node.Phase != PhaseRunning {
			t.Fatalf("unexpected phase: %s", reply.Node.Phase)
		}
	}
	t.Errorf("expected Failed after polling, got %s (msg=%s)", reply.Node.Phase, reply.Node.Message)
}

func TestResolveImage_URL(t *testing.T) {
	url, err := resolveImage("https://example.com/img.png")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://example.com/img.png" {
		t.Errorf("expected same URL, got %s", url)
	}
}

func TestExtractContent_String(t *testing.T) {
	if got := extractContent("hello"); got != "hello" {
		t.Errorf("expected 'hello', got %q", got)
	}
}

func TestExtractContent_Multimodal(t *testing.T) {
	content := []interface{}{
		map[string]interface{}{"type": "image_url"},
		map[string]interface{}{"type": "text", "text": "world"},
	}
	if got := extractContent(content); got != "world" {
		t.Errorf("expected 'world', got %q", got)
	}
}

func TestParseSpec_MockProviderSkipsValidation(t *testing.T) {
	tmpl := &Template{
		Plugin: map[string]json.RawMessage{
			"agent": json.RawMessage(`{"provider":"mock"}`),
		},
	}
	spec, err := parseSpec(tmpl)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spec.Provider != "mock" {
		t.Errorf("expected provider mock, got %s", spec.Provider)
	}
}

func TestTaskKey_DifferentTasks(t *testing.T) {
	args1 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"model":"a","task":"review code"}`),
			},
		},
	}
	args2 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"model":"a","task":"fix code"}`),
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
				"agent": json.RawMessage(`{"model":"a","task":"hello"}`),
			},
		},
	}
	args2 := &ExecuteTemplateArgs{
		Workflow: &Workflow{Metadata: &WorkflowMetadata{Name: "wf"}},
		Template: &Template{
			Plugin: map[string]json.RawMessage{
				"agent": json.RawMessage(`{"model":"a","task":"hello"}`),
			},
		},
	}
	if taskKey(args1) != taskKey(args2) {
		t.Error("expected same task key for identical tasks")
	}
}

func TestAgentTemperature(t *testing.T) {
	for _, value := range []string{`0.1`, `"0.1"`} {
		spec, err := parseSpec(&Template{Plugin: map[string]json.RawMessage{"agent": json.RawMessage(`{"provider":"mock","temperature":` + value + `}`)}})
		if err != nil {
			t.Fatal(err)
		}
		if spec.Temperature != 0.1 || spec.Runtime != "llm" {
			t.Fatalf("unexpected defaults or temperature: %+v", spec)
		}
	}
}
