package plugin

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/menglingwei/argo-agent-executor-plugin/internal/ai"
)

type ExecuteTemplateArgs struct {
	Workflow *Workflow `json:"workflow"`
	Template *Template `json:"template"`
}

type ExecuteTemplateReply struct {
	Node    NodeResult `json:"node"`
	Requeue string     `json:"requeue,omitempty"`
}

type Workflow struct {
	Metadata *WorkflowMetadata `json:"metadata"`
}

type WorkflowMetadata struct {
	Name string `json:"name"`
}

type Template struct {
	Name   string                     `json:"name"`
	Plugin map[string]json.RawMessage `json:"plugin"`
}

type NodeResult struct {
	Phase   string   `json:"phase"`
	Message string   `json:"message,omitempty"`
	Outputs *Outputs `json:"outputs,omitempty"`
}

type Outputs struct {
	Parameters []Parameter `json:"parameters,omitempty"`
}

type Parameter struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type AgentPluginSpec struct {
	Runtime      string  `json:"runtime,omitempty"`
	Provider     string  `json:"provider,omitempty"`
	Model        string  `json:"model"`
	Task         string  `json:"task"`
	Image        string  `json:"image,omitempty"`
	Temperature  float64 `json:"temperature,omitempty"`
	TopP         float64 `json:"topP,omitempty"`
	MaxTokens    int     `json:"maxTokens,omitempty"`
	Seed         int     `json:"seed,omitempty"`
	Stream       bool    `json:"stream,omitempty"`
	OutputFormat string  `json:"outputFormat,omitempty"`
}

const (
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
	PhaseError     = "Error"
	PhaseRunning   = "Running"
)

type taskState struct {
	phase   string
	message string
	result  string
	done    chan struct{}
	started time.Time
}

type Executor struct {
	defaultProvider ai.Provider
	tasks           map[string]*taskState
	mu              sync.Mutex
	maxTaskAge      time.Duration
	requeueEvery    time.Duration
}

func NewExecutor(defaultProvider ai.Provider) *Executor {
	return &Executor{
		defaultProvider: defaultProvider,
		tasks:           make(map[string]*taskState),
		maxTaskAge:      envDuration("AI_MAX_TASK_AGE", 24*time.Hour),
		requeueEvery:    envDuration("AI_REQUEUE_INTERVAL", 5*time.Second),
	}
}

func envDuration(key string, defaultVal time.Duration) time.Duration {
	s := os.Getenv(key)
	if s == "" {
		return defaultVal
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return defaultVal
	}
	return d
}

// Execute handles both first-time and re-queue calls from the Argo Agent.
// Mock/echo providers return immediately. Real providers launch the AI call in a
// goroutine and return Running + requeue, then deliver the result on the next poll.
func (e *Executor) Execute(ctx context.Context, args *ExecuteTemplateArgs) (*ExecuteTemplateReply, error) {
	e.cleanupExpired()

	spec, err := parseSpec(args.Template)
	if err != nil {
		return &ExecuteTemplateReply{Node: NodeResult{Phase: PhaseError, Message: fmt.Sprintf("parse plugin spec: %v", err)}}, nil
	}

	if spec.Provider == "mock" || spec.Provider == "echo" {
		return echoResult(spec), nil
	}

	key := taskKey(args)
	return e.executeAsync(key, spec)
}

func (e *Executor) executeAsync(key string, spec *AgentPluginSpec) (*ExecuteTemplateReply, error) {
	e.mu.Lock()

	ts, exists := e.tasks[key]
	if exists {
		e.mu.Unlock()
		select {
		case <-ts.done:
			e.mu.Lock()
			delete(e.tasks, key)
			e.mu.Unlock()
			return &ExecuteTemplateReply{Node: NodeResult{
				Phase:   ts.phase,
				Message: ts.message,
				Outputs: &Outputs{Parameters: []Parameter{{Name: "result", Value: ts.result}}},
			}}, nil
		default:
			elapsed := time.Since(ts.started).Round(time.Second)
			return &ExecuteTemplateReply{
				Node:    NodeResult{Phase: PhaseRunning, Message: fmt.Sprintf("AI call in progress (elapsed %v)...", elapsed)},
				Requeue: e.requeueEvery.String(),
			}, nil
		}
	}

	ts = &taskState{
		done:    make(chan struct{}),
		started: time.Now(),
	}
	e.tasks[key] = ts
	e.mu.Unlock()

	provider := e.resolveProvider(spec.Provider)
	go func() {
		defer close(ts.done)

		result, err := callLLM(context.Background(), provider, spec)
		if err != nil {
			ts.phase = PhaseFailed
			ts.message = err.Error()
			return
		}
		ts.phase = PhaseSucceeded
		ts.message = fmt.Sprintf("model=%s tokens=%d", result.Model, result.TotalTokens)
		ts.result = result.Content
	}()

	return &ExecuteTemplateReply{
		Node:    NodeResult{Phase: PhaseRunning, Message: "AI call started — awaiting completion..."},
		Requeue: e.requeueEvery.String(),
	}, nil
}

func (e *Executor) cleanupExpired() {
	e.mu.Lock()
	defer e.mu.Unlock()
	cutoff := time.Now().Add(-e.maxTaskAge)
	for key, ts := range e.tasks {
		if ts.started.Before(cutoff) {
			delete(e.tasks, key)
		}
	}
}

func taskKey(args *ExecuteTemplateArgs) string {
	wfName := ""
	if args.Workflow != nil && args.Workflow.Metadata != nil {
		wfName = args.Workflow.Metadata.Name
	}
	raw, _ := json.Marshal(args.Template.config())
	return fmt.Sprintf("%s-%x", wfName, md5.Sum(raw))
}

func echoResult(spec *AgentPluginSpec) *ExecuteTemplateReply {
	return &ExecuteTemplateReply{Node: NodeResult{
		Phase: PhaseSucceeded, Message: "echo mode",
		Outputs: &Outputs{Parameters: []Parameter{{Name: "result", Value: fmt.Sprintf("echo: provider=%s model=%s task=%q", spec.Provider, spec.Model, spec.Task)}}},
	}}
}

type aiResult struct {
	Model, Task, Content                        string
	PromptTokens, CompletionTokens, TotalTokens int
}

func callLLM(ctx context.Context, p ai.Provider, spec *AgentPluginSpec) (*aiResult, error) {
	messages, err := buildMessages(spec)
	if err != nil {
		return nil, err
	}
	req := &ai.ChatCompletionRequest{Model: spec.Model, Messages: messages}
	if spec.Temperature > 0 {
		req.Temperature = &spec.Temperature
	}
	if spec.TopP > 0 {
		req.TopP = &spec.TopP
	}
	if spec.MaxTokens > 0 {
		req.MaxTokens = &spec.MaxTokens
	}
	if spec.Seed > 0 {
		req.Seed = &spec.Seed
	}
	if spec.OutputFormat == "json" {
		req.ResponseFormat = &ai.ResponseFormat{Type: "json_object"}
	}

	var resp *ai.ChatCompletionResponse
	if spec.Stream {
		resp, err = p.ChatCompletionStream(ctx, req)
	} else {
		resp, err = p.ChatCompletion(ctx, req)
	}
	if err != nil {
		return nil, fmt.Errorf("AI API: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}
	content := extractContent(resp.Choices[0].Message.Content)
	return &aiResult{
		Model: resp.Model, Task: spec.Task, Content: content,
		PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens, TotalTokens: resp.Usage.TotalTokens,
	}, nil
}

func (e *Executor) resolveProvider(name string) ai.Provider {
	if name == "" {
		name = os.Getenv("AI_DEFAULT_PROVIDER")
	}
	if name == "" {
		return e.defaultProvider
	}
	upper := strings.ToUpper(name)
	key := os.Getenv("AI_" + upper + "_API_KEY")
	if key == "" {
		key = os.Getenv("AI_" + name + "_API_KEY")
	}
	if key == "" {
		return e.defaultProvider
	}
	baseURL := os.Getenv("AI_" + upper + "_BASE_URL")
	if baseURL == "" {
		baseURL = os.Getenv("AI_" + name + "_BASE_URL")
	}
	if baseURL == "" {
		baseURL = ai.DefaultBaseURL(name)
	}
	return ai.NewProvider(ai.ProviderConfig{Name: name, BaseURL: baseURL, APIKey: key})
}

func buildMessages(spec *AgentPluginSpec) ([]ai.ChatMessage, error) {
	if ai.IsVisionModel(spec.Model) && spec.Image != "" {
		imageURL, err := resolveImage(spec.Image)
		if err != nil {
			return nil, fmt.Errorf("resolve image: %w", err)
		}
		return []ai.ChatMessage{{Role: "user", Content: []ai.ContentPart{
			{Type: "image_url", ImageURL: &ai.ImageURL{URL: imageURL}},
			{Type: "text", Text: spec.Task},
		}}}, nil
	}
	task := spec.Task
	if spec.OutputFormat == "json" {
		task += "\n\nOutput in valid JSON format only."
	}
	return []ai.ChatMessage{{Role: "user", Content: task}}, nil
}

func resolveImage(image string) (string, error) {
	if strings.HasPrefix(image, "http://") || strings.HasPrefix(image, "https://") || strings.HasPrefix(image, "data:") {
		return image, nil
	}
	data, err := os.ReadFile(image)
	if err != nil {
		return "", fmt.Errorf("read image file %s: %w", image, err)
	}
	ext := strings.ToLower(filepath.Ext(image))
	return fmt.Sprintf("data:%s;base64,%s", "image/"+strings.TrimPrefix(ext, "."), base64.StdEncoding.EncodeToString(data)), nil
}

func extractContent(content interface{}) string {
	switch v := content.(type) {
	case string:
		return v
	case []interface{}:
		for _, part := range v {
			if m, ok := part.(map[string]interface{}); ok && m["type"] == "text" {
				if t, ok := m["text"].(string); ok {
					return t
				}
			}
		}
	}
	return fmt.Sprintf("%v", content)
}

// Matches reports whether the template targets this executor, including the legacy alias.
func (t *Template) Matches() bool {
	if t == nil {
		return false
	}
	_, agent := t.Plugin["agent"]
	_, legacy := t.Plugin["ai"]
	return agent || legacy
}

func (t *Template) config() json.RawMessage {
	if raw, ok := t.Plugin["agent"]; ok {
		return raw
	}
	return t.Plugin["ai"]
}

func parseSpec(t *Template) (*AgentPluginSpec, error) {
	if t == nil || t.Plugin == nil {
		return nil, fmt.Errorf("template has no plugin config")
	}
	if !t.Matches() {
		return nil, fmt.Errorf("missing plugin.agent or plugin.ai")
	}
	_, agent := t.Plugin["agent"]
	_, legacy := t.Plugin["ai"]
	if agent && legacy {
		return nil, fmt.Errorf("specify only one of plugin.agent and plugin.ai")
	}
	raw := t.config()
	// Argo substitutes WorkflowTemplate parameters as strings, including numbers.
	var spec AgentPluginSpec
	wire := struct {
		*AgentPluginSpec
		Temperature json.Number `json:"temperature"`
	}{AgentPluginSpec: &spec}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("unmarshal agent spec: %w", err)
	}
	if wire.Temperature != "" {
		value, err := wire.Temperature.Float64()
		if err != nil {
			return nil, fmt.Errorf("invalid temperature: %w", err)
		}
		spec.Temperature = value
	}
	if spec.Runtime == "" {
		spec.Runtime = "llm"
	}
	if spec.Runtime != "llm" {
		return nil, fmt.Errorf("unsupported runtime %q", spec.Runtime)
	}
	if spec.Provider != "mock" {
		if spec.Model == "" {
			return nil, fmt.Errorf("model is required")
		}
		if spec.Task == "" {
			return nil, fmt.Errorf("task is required")
		}
	}
	return &spec, nil
}
