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

package httpconfig

import (
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc"
	"github.com/relychan/gohttpc/authc/oauth2scheme"
)

// newOAuth2TestServers starts a token server, which issues token-1, token-2 and so on,
// and an API server that accepts the tokens in accepted.
func newOAuth2TestServers(
	t *testing.T,
	useTLS bool,
	accepted func(token string) bool,
) (tokenServer, apiServer *httptest.Server, tokenFetches *atomic.Int32) {
	t.Helper()

	newServer := httptest.NewServer
	if useTLS {
		newServer = httptest.NewTLSServer
	}

	tokenFetches = &atomic.Int32{}

	tokenServer = newServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := tokenFetches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"token-` + strconv.Itoa(int(n)) + `","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(tokenServer.Close)

	apiServer = newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !accepted(token) {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(apiServer.Close)

	return tokenServer, apiServer, tokenFetches
}

// newOAuth2TestConfig creates an OAuth2 config for the token server. With TLS, it trusts only
// the certificate of the test servers, which share the same certificate.
func newOAuth2TestConfig(tokenServer *httptest.Server) *HTTPClientConfig {
	var tlsConfig *TLSConfig

	if tokenServer.TLS != nil {
		certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tokenServer.Certificate().Raw})
		tlsConfig = &TLSConfig{
			RootCAPem: []goenvconf.EnvString{
				goenvconf.NewEnvStringValue(base64.StdEncoding.EncodeToString(certPEM)),
			},
		}
	}

	return &HTTPClientConfig{
		TLS: tlsConfig,
		Authentication: &authc.HTTPClientAuthConfig{
			HTTPClientAuthenticatorConfig: oauth2scheme.NewOAuth2Config(oauth2scheme.OAuth2Flows{
				ClientCredentials: oauth2scheme.ClientCredentialsOAuthFlow{
					TokenURL:     new(goenvconf.NewEnvStringValue(tokenServer.URL + "/token")),
					ClientID:     new(goenvconf.NewEnvStringValue("client-id")),
					ClientSecret: new(goenvconf.NewEnvStringValue("client-secret")),
				},
			}),
		},
	}
}

func TestNewClientFromConfig_OAuth2TokenUsesClientTLS(t *testing.T) {
	tokenServer, apiServer, _ := newOAuth2TestServers(t, true, func(token string) bool {
		return token == "token-1"
	})

	client, err := NewClientFromConfig(newOAuth2TestConfig(tokenServer))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer client.Close()

	resp, err := client.R(http.MethodGet, apiServer.URL).Execute(t.Context())
	if err != nil {
		t.Fatalf("expected the token request to trust the configured CA, got: %v", err)
	}

	_ = resp.Body.Close()
}

func TestNewClientFromConfig_OAuth2RefetchesRejectedToken(t *testing.T) {
	// The API revoked token-1 and accepts only token-2.
	tokenServer, apiServer, tokenFetches := newOAuth2TestServers(t, false, func(token string) bool {
		return token == "token-2"
	})

	client, err := NewClientFromConfig(newOAuth2TestConfig(tokenServer))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer client.Close()

	_, err = client.R(http.MethodGet, apiServer.URL).Execute(t.Context())
	if err == nil {
		t.Fatal("expected the first request to be rejected")
	}

	resp, err := client.R(http.MethodGet, apiServer.URL).Execute(t.Context())
	if err != nil {
		t.Fatalf("expected the second request to use a new token, got: %v", err)
	}

	_ = resp.Body.Close()

	if tokenFetches.Load() != 2 {
		t.Errorf("expected 2 token requests, got %d", tokenFetches.Load())
	}
}

func TestNewClientFromConfig_ValidatesTLS(t *testing.T) {
	testCases := []struct {
		name     string
		tls      *TLSConfig
		expected error
	}{
		{
			name:     "min version greater than max version",
			tls:      &TLSConfig{MinVersion: "1.3", MaxVersion: "1.2"},
			expected: errTLSMinVersionGreaterThanMaxVersion,
		},
		{
			name: "certificate PEM and file",
			tls: &TLSConfig{
				Certificates: []TLSClientCertificate{
					{
						CertPem:  new(goenvconf.NewEnvStringValue("Y2VydA==")),
						CertFile: new(goenvconf.NewEnvStringValue("cert.pem")),
						KeyPem:   new(goenvconf.NewEnvStringValue("a2V5")),
					},
				},
			},
			expected: errCertificateRequireEitherFileOrPEM,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewClientFromConfig(&HTTPClientConfig{TLS: tc.tls})
			if !errors.Is(err, tc.expected) {
				t.Errorf("expected error %v, got %v", tc.expected, err)
			}
		})
	}
}
