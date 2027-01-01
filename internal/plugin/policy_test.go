// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPolicyConfiguration(t *testing.T) {
	t.Setenv("AI_TASK_TIMEOUT", "30m")
	t.Setenv("AI_MAX_TASK_TIMEOUT", "48h")
	t.Setenv("AGENT_DEFAULT_MAX_TURNS", "12")
	t.Setenv("AGENT_MAX_TURNS", "150")
	p, err := loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fields  string
		timeout time.Duration
		turns   int
	}{
		{"", 30 * time.Minute, 12},
		{`,"timeout":"","maxTurns":""`, 30 * time.Minute, 12},
		{`,"timeout":"48h","maxTurns":150`, 48 * time.Hour, 150},
		{`,"timeout":"2m","maxTurns":"4"`, 2 * time.Minute, 4},
		{`,"timeout":"49h"`, 0, 0},
		{`,"maxTurns":151`, 0, 0},
		{`,"maxTurns":0`, 0, 0},
		{`,"maxTurns":"-1"`, 0, 0},
		{`,"maxTurns":1.5`, 0, 0},
		{`,"maxTurns":"bad"`, 0, 0},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			raw := json.RawMessage(`{"runtime":"agent","provider":"dashscope","model":"m","task":"review","taskId":"review","tools":["list_files"]` + tc.fields + `}`)
			spec, err := parseSpec(&Template{Plugin: map[string]json.RawMessage{"agent": raw}})
			var d time.Duration
			if err == nil {
				d, err = p.apply(spec)
			}
			if err == nil {
				err = spec.ValidateAgent()
			}
			if tc.timeout == 0 {
				if err == nil {
					t.Error("accepted invalid override")
				}
				return
			}
			if err != nil || d != tc.timeout || spec.MaxTurns != tc.turns {
				t.Fatalf("unexpected policy: %v %v %v", spec, d, err)
			}
		})
	}
	for key, value := range map[string]string{"AI_MAX_TASK_AGE": "0s", "AI_REQUEUE_INTERVAL": "bad", "AI_TASK_TIMEOUT": "49h", "AI_MAX_TASK_TIMEOUT": "bad", "AGENT_DEFAULT_MAX_TURNS": "151", "AGENT_MAX_TURNS": "0"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := loadPolicy(); err == nil {
				t.Fatal("accepted invalid deployment policy")
			}
		})
	}
}
