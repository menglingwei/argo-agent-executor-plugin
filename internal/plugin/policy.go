// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/runtime"
)

type executionPolicy struct {
	maxTaskAge, requeueEvery time.Duration
	taskTimeout, maxTimeout  time.Duration
	defaultTurns, maxTurns   int
}

func loadPolicy() (executionPolicy, error) {
	p := executionPolicy{
		taskTimeout: time.Hour, maxTimeout: 24 * time.Hour,
		maxTaskAge: 24 * time.Hour, requeueEvery: 5 * time.Second,
		defaultTurns: 8, maxTurns: 100,
	}
	for name, dst := range map[string]*time.Duration{
		"AI_TASK_TIMEOUT": &p.taskTimeout, "AI_MAX_TASK_TIMEOUT": &p.maxTimeout,
		"AI_MAX_TASK_AGE": &p.maxTaskAge, "AI_REQUEUE_INTERVAL": &p.requeueEvery,
	} {
		if raw, ok := os.LookupEnv(name); ok {
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				return p, fmt.Errorf("%s must be a positive duration", name)
			}
			*dst = d
		}
	}
	for name, dst := range map[string]*int{"AGENT_DEFAULT_MAX_TURNS": &p.defaultTurns, "AGENT_MAX_TURNS": &p.maxTurns} {
		if raw, ok := os.LookupEnv(name); ok {
			n, err := strconv.Atoi(raw)
			// The Eino graph uses 2*maxTurns+1 steps.
			if err != nil || n < 1 || n > (math.MaxInt-1)/2 {
				return p, fmt.Errorf("%s must be an integer in 1..%d", name, (math.MaxInt-1)/2)
			}
			*dst = n
		}
	}
	if p.taskTimeout > p.maxTimeout {
		return p, fmt.Errorf("AI_TASK_TIMEOUT exceeds AI_MAX_TASK_TIMEOUT")
	}
	if p.defaultTurns > p.maxTurns {
		return p, fmt.Errorf("AGENT_DEFAULT_MAX_TURNS exceeds AGENT_MAX_TURNS")
	}
	return p, nil
}

// Resolve once before fingerprinting or dispatch. The same deadline covers every turn.
func (p executionPolicy) apply(s *runtime.Spec) (time.Duration, error) {
	d := p.taskTimeout
	if s.Timeout != "" {
		parsed, err := time.ParseDuration(s.Timeout)
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("plugin.agent.timeout must be a positive duration, e.g. 30m")
		}
		d = parsed
	}
	if d > p.maxTimeout {
		return 0, fmt.Errorf("plugin.agent.timeout exceeds AI_MAX_TASK_TIMEOUT (%s)", p.maxTimeout)
	}
	s.Timeout = d.String()
	if s.Runtime == "agent" {
		if s.MaxTurns == 0 {
			s.MaxTurns = p.defaultTurns
		}
		if s.MaxTurns > p.maxTurns {
			return 0, fmt.Errorf("plugin.agent.maxTurns exceeds AGENT_MAX_TURNS (%d)", p.maxTurns)
		}
	} else if s.MaxTurns != 0 {
		return 0, fmt.Errorf("plugin.agent.maxTurns requires runtime agent")
	}
	return d, nil
}
