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

package oauth2scheme

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/goutils"
)

func TestNewOAuth2Credential(t *testing.T) {
	t.Run("creates config with correct type", func(t *testing.T) {
		flows := OAuth2Flows{
			ClientCredentials: ClientCredentialsOAuthFlow{
				TokenURL:     ptrEnvString("https://example.com/token"),
				ClientID:     ptrEnvString("client-id"),
				ClientSecret: ptrEnvString("client-secret"),
			},
		}

		config := NewOAuth2Config(flows)

		if config.Type != authscheme.OAuth2Scheme {
			t.Errorf("expected type %s, got %s", authscheme.OAuth2Scheme, config.Type)
		}

		if config.Flows.ClientCredentials.TokenURL == nil {
			t.Error("expected TokenURL to be set")
		}

		cred, err := NewOAuth2Credential(config, nil)
		if err != nil {
			t.Errorf("expected nil error, got: %s", err)
		}

		if !cred.Equal(*cred) {
			t.Errorf("expected self equality, got 'false'")
		}

		if goutils.EqualPtr(cred, nil) {
			t.Errorf("expected not equal, got 'true'")
		}
	})

	t.Run("returns errors instead of panicking on missing fields", func(t *testing.T) {
		testCases := []struct {
			name     string
			config   *OAuth2Config
			expected error
		}{
			{
				name:     "nil config",
				config:   nil,
				expected: authscheme.ErrAuthConfigRequired,
			},
			{
				name:     "empty flows",
				config:   NewOAuth2Config(OAuth2Flows{}),
				expected: ErrTokenURLRequired,
			},
			{
				name: "nil client id",
				config: NewOAuth2Config(OAuth2Flows{
					ClientCredentials: ClientCredentialsOAuthFlow{
						TokenURL:     ptrEnvString("https://example.com/token"),
						ClientSecret: ptrEnvString("client-secret"),
					},
				}),
				expected: ErrClientIDRequired,
			},
			{
				name: "nil client secret",
				config: NewOAuth2Config(OAuth2Flows{
					ClientCredentials: ClientCredentialsOAuthFlow{
						TokenURL: ptrEnvString("https://example.com/token"),
						ClientID: ptrEnvString("client-id"),
					},
				}),
				expected: ErrClientSecretRequired,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := NewOAuth2Credential(tc.config, nil)
				if !errors.Is(err, tc.expected) {
					t.Errorf("expected error %v, got: %v", tc.expected, err)
				}
			})
		}
	})
}

func TestOAuth2Credential_AuthenticateLocations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"test-token","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()

	newCredential := func(t *testing.T, location authscheme.TokenLocation) *OAuth2Credential {
		t.Helper()

		config := NewOAuth2Config(OAuth2Flows{
			ClientCredentials: ClientCredentialsOAuthFlow{
				TokenURL:     ptrEnvString(server.URL),
				ClientID:     ptrEnvString("client-id"),
				ClientSecret: ptrEnvString("client-secret"),
			},
		})
		config.TokenLocation = &location

		cred, err := NewOAuth2Credential(config, nil)
		if err != nil {
			t.Fatalf("expected nil error, got: %s", err)
		}

		return cred
	}

	t.Run("query", func(t *testing.T) {
		cred := newCredential(t, authscheme.TokenLocation{In: authscheme.InQuery, Name: "access_token"})
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)

		err := cred.Authenticate(req)
		if err != nil {
			t.Fatalf("expected nil error, got: %s", err)
		}

		if got := req.URL.Query().Get("access_token"); got != "test-token" {
			t.Errorf("expected access_token=test-token, got: %q", got)
		}
	})

	t.Run("cookie", func(t *testing.T) {
		cred := newCredential(t, authscheme.TokenLocation{In: authscheme.InCookie, Name: "token"})
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)

		err := cred.Authenticate(req)
		if err != nil {
			t.Fatalf("expected nil error, got: %s", err)
		}

		cookie, err := req.Cookie("token")
		if err != nil || cookie.Value != "test-token" {
			t.Errorf("expected token cookie test-token, got: %v, %v", cookie, err)
		}
	})
}

func TestOAuth2Credential_Authenticate(t *testing.T) {
	var tokenRequests atomic.Int32

	var audience atomic.Value

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenRequests.Add(1)

		_ = r.ParseForm()
		audience.Store(r.PostForm.Get("audience"))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"test-token","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()

	config := NewOAuth2Config(OAuth2Flows{
		ClientCredentials: ClientCredentialsOAuthFlow{
			TokenURL:     ptrEnvString(server.URL),
			ClientID:     ptrEnvString("client-id"),
			ClientSecret: ptrEnvString("client-secret"),
			EndpointParams: map[string]goenvconf.EnvString{
				"audience": goenvconf.NewEnvStringValue("test-api"),
			},
		},
	})

	cred, err := NewOAuth2Credential(config, nil)
	if err != nil {
		t.Fatalf("expected nil error, got: %s", err)
	}

	const concurrency = 20

	var wg sync.WaitGroup

	headers := make([]string, concurrency)
	errs := make([]error, concurrency)

	for i := range concurrency {
		wg.Go(func() {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)
			errs[i] = cred.Authenticate(req)
			headers[i] = req.Header.Get("Authorization")
		})
	}

	wg.Wait()

	for i := range concurrency {
		if errs[i] != nil {
			t.Fatalf("request %d: expected nil error, got: %s", i, errs[i])
		}

		if headers[i] != "Bearer test-token" {
			t.Errorf("request %d: expected header 'Bearer test-token', got: %q", i, headers[i])
		}
	}

	if got := tokenRequests.Load(); got != 1 {
		t.Errorf("expected the token to be fetched once and reused, got %d token requests", got)
	}

	if got := audience.Load(); got != "test-api" {
		t.Errorf("expected endpoint param audience=test-api, got: %v", got)
	}
}
