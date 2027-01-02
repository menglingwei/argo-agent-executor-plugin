// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime/agent"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime/llm"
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
	Namespace string `json:"namespace"`
	UID       string `json:"uid"`
	Name      string `json:"name"`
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

const (
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
	PhaseError     = "Error"
	PhaseRunning   = "Running"
)

type taskState struct {
	fingerprint [32]byte
	phase       string
	message     string
	result      string
	done        chan struct{}
	started     time.Time
	finished    time.Time
}

type Executor struct {
	ctx    context.Context
	cancel context.CancelFunc
	agent  agent.Runner
	tasks  map[string]*taskState
	mu     sync.Mutex
	policy executionPolicy
}

func NewExecutor() (*Executor, error) {
	policy, err := loadPolicy()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	files := make(map[string]string)
	for _, pair := range os.Environ() {
		key, value, _ := strings.Cut(pair, "=")
		if name, ok := strings.CutPrefix(key, "AGENT_INPUT_"); ok {
			files[name] = value
		}
	}
	allowed, ok := os.LookupEnv("AGENT_TOOLS")
	if !ok {
		allowed = "list_files,read_file"
	}
	names := strings.Split(allowed, ",")
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}
	return &Executor{
		ctx: ctx, cancel: cancel, agent: agent.Runner{Files: files, Allowed: names, MCPURL: os.Getenv("AGENT_MCP_URL")},
		tasks:  make(map[string]*taskState),
		policy: policy,
	}, nil
}

func (e *Executor) Close() { e.cancel() }

// Execute handles both first-time and re-queue calls from the Argo Agent.
func (e *Executor) Execute(ctx context.Context, args *ExecuteTemplateArgs) (*ExecuteTemplateReply, error) {
	e.cleanupExpired()
	logger := args.Logger()

	spec, err := parseSpec(args.Template)
	if err != nil {
		reason, _, _ := strings.Cut(err.Error(), ":")
		if strings.HasPrefix(reason, "unsupported runtime") {
			reason = "unsupported runtime"
		}
		return reject(logger, reason, "parse plugin spec: "+err.Error())
	}

	logger = logger.With("runtime", spec.Runtime, "provider", spec.Provider, "model", spec.Model)
	timeout, err := e.policy.apply(spec)
	if err != nil {
		return reject(logger, "invalid_policy_override", err.Error())
	}
	if spec.Runtime == "agent" {
		invalid := func(msg string) (*ExecuteTemplateReply, error) {
			return reject(logger, msg, msg)
		}
		if err := spec.ValidateAgent(); err != nil {
			return invalid(err.Error())
		}
		logger = logger.With("task_id", spec.TaskID, "attempt", spec.Attempt)
		if args.Workflow == nil || args.Workflow.Metadata == nil || args.Workflow.Metadata.UID == "" {
			return invalid("missing workflow UID")
		}
		if _, err := e.agent.Selection(spec.Tools); err != nil {
			return reject(logger, "tool_denied", err.Error())
		}
		key := fmt.Sprintf("agent:%s:%s:%s", args.Workflow.Metadata.UID, spec.TaskID, spec.Attempt)
		return e.executeAsync(logger, key, spec, timeout)
	}
	key := taskKey(args)
	return e.executeAsync(logger, key, spec, timeout)
}

func (e *Executor) executeAsync(logger *slog.Logger, key string, spec *runtime.Spec, timeout time.Duration) (*ExecuteTemplateReply, error) {
	data, _ := json.Marshal(spec)
	fingerprint := sha256.Sum256(data)
	e.mu.Lock()
	ts, exists := e.tasks[key]
	if exists {
		e.mu.Unlock()
		if ts.fingerprint != fingerprint {
			return reject(logger, "attempt_conflict", "taskId and attempt already used with different inputs")
		}
		select {
		case <-ts.done:
			e.mu.Lock()
			if spec.Runtime != "agent" && e.tasks[key] == ts {
				delete(e.tasks, key)
			}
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
				Requeue: e.policy.requeueEvery.String(),
			}, nil
		}
	}

	provider, err := resolveProvider(spec.Provider)
	if err != nil {
		e.mu.Unlock()
		return reject(logger, err.Error(), err.Error())
	}
	ts = &taskState{fingerprint: fingerprint,
		done:    make(chan struct{}),
		started: time.Now(),
	}
	e.tasks[key] = ts
	e.mu.Unlock()

	var runner runtime.Runner = llm.Runner{Provider: provider}
	if spec.Runtime == "agent" {
		r := e.agent
		r.Provider = provider
		runner = r
	}
	ctx, cancel := context.WithTimeout(e.ctx, timeout)
	go func() {
		defer func() { ts.finished = time.Now(); close(ts.done) }()
		defer cancel()
		result, err := runner.Run(ctx, spec)
		if cause := ctx.Err(); cause != nil {
			err = cause
		}
		if err != nil {
			ts.phase = PhaseFailed
			reason := failureReason(err)
			switch {
			case err == context.DeadlineExceeded:
				ts.message = fmt.Sprintf("AI task timed out after %s", timeout)
			case err == context.Canceled:
				ts.message = "task canceled"
			case reason == "max_turns":
				ts.message = fmt.Sprintf("Agent reached maxTurns (%d) before completing the task", spec.MaxTurns)
			default:
				ts.message = "task failed: " + reason
			}
			log := logger.With("phase", ts.phase, "elapsed", time.Since(ts.started).Round(time.Millisecond), "timeout", timeout, "stream", spec.Stream)
			var api *ai.HTTPError
			if errors.As(err, &api) {
				log = log.With("http_status", api.Status)
				ts.message += fmt.Sprintf(" (HTTP %d)", api.Status)
			}
			log.Error("task failed", "reason", reason)
			return
		}
		ts.phase = PhaseSucceeded
		ts.message = fmt.Sprintf("model=%s tokens=%d", result.Model, result.TotalTokens)
		if spec.Runtime == "agent" {
			ts.message = fmt.Sprintf("model=%s turns=%d tokens=%d", result.Model, result.Turns, result.TotalTokens)
		}
		ts.message += fmt.Sprintf(" timeout=%s", timeout)
		if spec.Runtime == "agent" {
			ts.message += fmt.Sprintf(" maxTurns=%d", spec.MaxTurns)
		}
		ts.result = result.Content
	}()

	return &ExecuteTemplateReply{
		Node:    NodeResult{Phase: PhaseRunning, Message: "AI call started — awaiting completion..."},
		Requeue: e.policy.requeueEvery.String(),
	}, nil
}

func (e *Executor) cleanupExpired() {
	e.mu.Lock()
	defer e.mu.Unlock()
	cutoff := time.Now().Add(-e.policy.maxTaskAge)
	for key, ts := range e.tasks {
		select {
		case <-ts.done:
			if ts.finished.Before(cutoff) {
				delete(e.tasks, key)
			}
		default:
			// Active tasks are governed by the execution deadline.
		}
	}
}

func taskKey(args *ExecuteTemplateArgs) string {
	wfName := ""
	if args.Workflow != nil && args.Workflow.Metadata != nil {
		wfName = args.Workflow.Metadata.Namespace + "/" + args.Workflow.Metadata.Name + "/" + args.Workflow.Metadata.UID
	}
	raw, _ := json.Marshal(args.Template.Plugin[agentKey])
	return fmt.Sprintf("%s-%x", wfName, sha256.Sum256(raw))
}

const agentKey = "agent"

// Matches reports whether the template targets this executor.
func (t *Template) Matches() bool {
	if t == nil {
		return false
	}
	_, ok := t.Plugin[agentKey]
	return ok
}

func parseSpec(t *Template) (*runtime.Spec, error) {
	if !t.Matches() {
		return nil, fmt.Errorf("missing plugin.agent")
	}
	raw := t.Plugin[agentKey]
	// Argo substitutes WorkflowTemplate parameters as strings, including numbers.
	var spec runtime.Spec
	wire := struct {
		*runtime.Spec
		MaxTurns    json.RawMessage `json:"maxTurns"`
		Temperature json.Number     `json:"temperature"`
	}{Spec: &spec}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("unmarshal agent spec: %w", err)
	}
	// An empty Workflow parameter means inherit. Explicit zero is invalid.
	if len(wire.MaxTurns) > 0 && string(wire.MaxTurns) != `""` {
		var number json.Number
		if err := json.Unmarshal(wire.MaxTurns, &number); err != nil {
			return nil, fmt.Errorf("maxTurns must be a positive integer")
		}
		n, err := strconv.Atoi(number.String())
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("maxTurns must be a positive integer")
		}
		spec.MaxTurns = n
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
	if spec.Runtime != "llm" && spec.Runtime != "agent" {
		return nil, fmt.Errorf("unsupported runtime %q", spec.Runtime)
	}
	if err := spec.ValidateProvider(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(spec.Model) == "" {
		return nil, fmt.Errorf("model is required")
	}
	if strings.TrimSpace(spec.SystemPrompt) == "" {
		spec.SystemPrompt = ""
	}
	if strings.TrimSpace(spec.Task) == "" {
		return nil, fmt.Errorf("task is required")
	}
	return &spec, nil
}
