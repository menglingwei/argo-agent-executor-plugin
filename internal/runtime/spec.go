// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package runtime

import (
	"errors"
	"regexp"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
)

var taskName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")
var retryNumber = regexp.MustCompile("^(0|[1-9][0-9]{0,8})$")

func (s *Spec) ValidateProvider() error {
	if s.Provider == "" {
		return errors.New("plugin.agent.provider is required")
	}
	if !ai.ValidProviderName(s.Provider) {
		return errors.New("invalid plugin.agent.provider")
	}
	return nil
}

// ValidateAgent normalizes defaults before deriving the immutable attempt spec.
// Repeat at each trust boundary. No user-selected mount or arbitrary provider URL.
func (s *Spec) ValidateAgent() error {
	if s.Runtime != "agent" || !taskName.MatchString(s.TaskID) || s.Model == "" || s.Task == "" {
		return errors.New("agent requires taskId, model and task")
	}
	if s.Attempt == "" {
		s.Attempt = "0"
	}
	if !retryNumber.MatchString(s.Attempt) {
		return errors.New("invalid attempt")
	}
	if s.MaxTurns < 1 {
		return errors.New("maxTurns must be positive")
	}
	if s.Workspace == "" {
		s.Workspace = "/workspace"
	}
	if s.Workspace != "/workspace" {
		return errors.New("workspace must be /workspace")
	}
	if err := s.ValidateProvider(); err != nil {
		return err
	}
	if s.Image != "" || s.OutputFormat != "" || s.Seed != 0 {
		return errors.New("agent requires text mode without image, seed or outputFormat")
	}
	if len(s.Tools) == 0 || len(s.Tools) > 16 {
		return errors.New("select 1..16 tools")
	}
	if len(s.SystemPrompt) > 32768 || len(s.Task) > 32768 || len(s.Model) > 128 {
		return errors.New("agent input too large")
	}
	return nil
}
