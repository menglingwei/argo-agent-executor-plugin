// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package ai

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var providerName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]*$")

func ValidProviderName(name string) bool { return providerName.MatchString(name) }

// ProviderConfig contains an operator-supplied endpoint and its matching key.
type ProviderConfig struct {
	BaseURL string
	APIKey  string
}

// Normalize is shared by the native HTTP client and the Eino adapter.
// Never include the supplied URL or credentials in validation errors.
func (c ProviderConfig) Normalize() (ProviderConfig, error) {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(c.BaseURL, "#") {
		return ProviderConfig{}, errors.New("base-url must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	c.APIKey = strings.TrimSpace(c.APIKey)
	if c.APIKey == "" || strings.ContainsAny(c.APIKey, "\r\n") {
		return ProviderConfig{}, errors.New("missing or invalid api-key")
	}
	return c, nil
}
