// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
)

func TestConfiguredProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prefix/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("wrong path or credentials")
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	t.Setenv("AI_DEFAULT_PROVIDER", "custom")
	t.Setenv("AI_CUSTOM_BASE_URL", srv.URL+"/prefix/v1/")
	t.Setenv("AI_CUSTOM_API_KEY", "fixture")
	if err := ValidateStartup(); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveProvider(""); err == nil {
		t.Fatal("implicit provider accepted")
	}
	p, err := resolveProvider("custom")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ChatCompletion(context.Background(), &ai.ChatCompletionRequest{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_OTHER_BASE_URL", srv.URL)
	t.Setenv("AI_OTHER_API_KEY", "")
	if _, err := resolveProvider("other"); err == nil {
		t.Fatal("incomplete named profile used default")
	}
	t.Setenv("AI_DEFAULT_PROVIDER", "")
	if err := ValidateStartup(); err == nil {
		t.Fatal("missing default accepted")
	}
}

func TestValidateStartupRequiresCompleteProfile(t *testing.T) {
	t.Setenv("AI_TEST_BASE_URL", "http://model/v1")
	t.Setenv("AI_TEST_API_KEY", "")
	t.Setenv("AI_MOCK_API_KEY", "")
	t.Setenv("AI_ECHO_API_KEY", "")
	for _, name := range []string{"", " ", "bad/name", "test", "mock", "echo"} {
		t.Setenv("AI_DEFAULT_PROVIDER", name)
		if err := ValidateStartup(); err == nil {
			t.Errorf("invalid startup configuration accepted for %q", name)
		}
	}
}
