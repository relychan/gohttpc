// Copyright 2026 RelyChan Pte. Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package authc

import (
	"errors"
	"testing"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/gohttpc/authc/basicauth"
	"github.com/relychan/gohttpc/authc/httpauth"
	"github.com/relychan/gohttpc/authc/oauth2scheme"
)

// Helper function to create a pointer to EnvString
func ptrEnvString(value string) *goenvconf.EnvString {
	v := goenvconf.NewEnvStringValue(value)
	return &v
}

func TestNewAuthenticatorFromConfig_NilConfig(t *testing.T) {
	testCases := []struct {
		name     string
		config   *HTTPClientAuthConfig
		expected error
	}{
		{name: "nil config", config: nil, expected: errSecuritySchemeDefinitionRequired},
		{name: "nil scheme", config: &HTTPClientAuthConfig{}, expected: errSecuritySchemeDefinitionRequired},
		{
			name:     "nil basic config",
			config:   &HTTPClientAuthConfig{HTTPClientAuthenticatorConfig: (*basicauth.BasicAuthConfig)(nil)},
			expected: authscheme.ErrAuthConfigRequired,
		},
		{
			name:     "nil http config",
			config:   &HTTPClientAuthConfig{HTTPClientAuthenticatorConfig: (*httpauth.HTTPAuthConfig)(nil)},
			expected: authscheme.ErrAuthConfigRequired,
		},
		{
			name:     "nil oauth2 config",
			config:   &HTTPClientAuthConfig{HTTPClientAuthenticatorConfig: (*oauth2scheme.OAuth2Config)(nil)},
			expected: authscheme.ErrAuthConfigRequired,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewAuthenticatorFromConfig(tc.config, nil)
			if !errors.Is(err, tc.expected) {
				t.Errorf("expected error %v, got: %v", tc.expected, err)
			}
		})
	}
}

func TestNewAuthenticatorFromConfig(t *testing.T) {
	t.Run("creates basic auth authenticator from config", func(t *testing.T) {
		config := &HTTPClientAuthConfig{
			HTTPClientAuthenticatorConfig: &basicauth.BasicAuthConfig{
				Type:     authscheme.BasicAuthScheme,
				Username: new(goenvconf.NewEnvStringValue("testuser")),
				Password: new(goenvconf.NewEnvStringValue("testpass")),
			},
		}

		authenticator, err := NewAuthenticatorFromConfig(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if authenticator == nil {
			t.Error("expected authenticator to be created")
		}

		if _, ok := authenticator.(*basicauth.BasicCredential); !ok {
			t.Errorf("expected BasicCredential, got %T", authenticator)
		}
	})

	t.Run("creates http auth authenticator from config", func(t *testing.T) {
		config := &HTTPClientAuthConfig{
			HTTPClientAuthenticatorConfig: &httpauth.HTTPAuthConfig{
				Type: authscheme.HTTPAuthScheme,
				TokenLocation: authscheme.TokenLocation{
					In:   authscheme.InHeader,
					Name: "Authorization",
				},
				Value: goenvconf.NewEnvStringValue("test-token"),
			},
		}

		authenticator, err := NewAuthenticatorFromConfig(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if authenticator == nil {
			t.Error("expected authenticator to be created")
		}

		if _, ok := authenticator.(*httpauth.HTTPCredential); !ok {
			t.Errorf("expected HTTPCredential, got %T", authenticator)
		}
	})

	t.Run("creates oauth2 authenticator from config", func(t *testing.T) {
		config := &HTTPClientAuthConfig{
			HTTPClientAuthenticatorConfig: &oauth2scheme.OAuth2Config{
				Type: authscheme.OAuth2Scheme,
				Flows: oauth2scheme.OAuth2Flows{
					ClientCredentials: oauth2scheme.ClientCredentialsOAuthFlow{
						TokenURL:     ptrEnvString("https://example.com/token"),
						ClientID:     ptrEnvString("client-id"),
						ClientSecret: ptrEnvString("client-secret"),
					},
				},
			},
		}

		authenticator, err := NewAuthenticatorFromConfig(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if authenticator == nil {
			t.Error("expected authenticator to be created")
		}

		if _, ok := authenticator.(*oauth2scheme.OAuth2Credential); !ok {
			t.Errorf("expected OAuth2Client, got %T", authenticator)
		}
	})

	t.Run("returns error for unsupported auth type", func(t *testing.T) {
		// Create a mock config with unsupported type
		config := &HTTPClientAuthConfig{
			HTTPClientAuthenticatorConfig: &mockUnsupportedConfig{},
		}

		authenticator, err := NewAuthenticatorFromConfig(config, authscheme.NewHTTPClientAuthenticatorOptions())

		if err == nil {
			t.Error("expected error for unsupported auth type")
		}

		if authenticator != nil {
			t.Error("expected authenticator to be nil")
		}
	})
}

// mockUnsupportedConfig is a mock implementation for testing unsupported auth types
type mockUnsupportedConfig struct{}

func (m *mockUnsupportedConfig) GetType() authscheme.HTTPClientAuthType {
	return 255
}

// IsZero if the current instance is empty.
func (m mockUnsupportedConfig) IsZero() bool {
	return true
}

func (m *mockUnsupportedConfig) Validate(strict bool) error {
	return nil
}
