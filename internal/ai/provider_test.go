// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package ai

import (
	"strings"
	"testing"
)

func TestProviderConfig(t *testing.T) {
	for _, url := range []string{"", "/v1", "ftp://model", "https://", "https://secret@model", "https://model?key=secret", "https://model/#secret"} {
		p, err := NewProvider(ProviderConfig{BaseURL: url, APIKey: "secret"})
		if err == nil || p != nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a safe configuration error for %q", url)
		}
	}
	if _, err := NewProvider(ProviderConfig{BaseURL: "http://model/v1", APIKey: " "}); err == nil {
		t.Fatal("empty key accepted")
	}
}
