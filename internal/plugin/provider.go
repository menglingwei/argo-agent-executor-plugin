// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"fmt"
	"os"
	"strings"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/ai"
)

// ValidateStartup checks the operator's primary profile before opening the
// HTTP listener. It never supplies a missing template field.
func ValidateStartup() error {
	name := os.Getenv("AI_DEFAULT_PROVIDER")
	if !ai.ValidProviderName(name) {
		return fmt.Errorf("AI_DEFAULT_PROVIDER is required and must be a valid provider name")
	}
	_, err := resolveProvider(name)
	return err
}

// Resolve only the profile explicitly requested by the template.
func resolveProvider(name string) (ai.Provider, error) {
	if !ai.ValidProviderName(name) {
		return nil, fmt.Errorf("invalid provider name")
	}
	prefix := "AI_" + strings.ToUpper(name)
	p, err := ai.NewProvider(ai.ProviderConfig{BaseURL: os.Getenv(prefix + "_BASE_URL"), APIKey: os.Getenv(prefix + "_API_KEY")})
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", name, err)
	}
	return p, nil
}
