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
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relychan/gohttpc/authc/authscheme"
)

// newTokenServerCredential creates a credential that fetches tokens from the handler.
func newTokenServerCredential(
	t *testing.T,
	server *httptest.Server,
	options *authscheme.HTTPClientAuthenticatorOptions,
) *OAuth2Credential {
	t.Helper()

	cred, err := NewOAuth2Credential(NewOAuth2Config(OAuth2Flows{
		ClientCredentials: ClientCredentialsOAuthFlow{
			TokenURL:     ptrEnvString(server.URL + "/token"),
			ClientID:     ptrEnvString("client-id"),
			ClientSecret: ptrEnvString("client-secret"),
		},
	}), options)
	if err != nil {
		t.Fatalf("failed to create the credential: %v", err)
	}

	return cred
}

func TestOAuth2Credential_WaitingRequestStopsAtDeadline(t *testing.T) {
	release := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	cred := newTokenServerCredential(t, server, nil)

	// The first request has no deadline and waits for the token server, which does not answer.
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()

	firstReq := httptest.NewRequestWithContext(firstCtx, http.MethodGet, "http://localhost", nil)

	go func() { _ = cred.Authenticate(firstReq) }()

	// Wait until the first request holds the fetch.
	deadline := time.Now().Add(2 * time.Second)
	for len(cred.tokenCache.fetching) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)

	start := time.Now()
	err := cred.Authenticate(req)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected the deadline error, got %v", err)
	}

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("expected the request to stop at its deadline, waited %s", elapsed)
	}
}

func TestOAuth2Credential_UsesConfiguredHTTPClient(t *testing.T) {
	// The TLS token server is trusted only by its own client, not by http.DefaultClient.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tls-token","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()

	cred := newTokenServerCredential(
		t,
		server,
		authscheme.NewHTTPClientAuthenticatorOptions(authscheme.WithHTTPClient(server.Client())),
	)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)

	err := cred.Authenticate(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := req.Header.Get("Authorization"); got != "Bearer tls-token" {
		t.Errorf("expected Bearer tls-token, got %q", got)
	}
}

func TestOAuth2Credential_InvalidateCredential(t *testing.T) {
	var fetches atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := fetches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"token-` + strconv.Itoa(int(n)) + `","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()

	cred := newTokenServerCredential(t, server, nil)

	authenticate := func() *http.Request {
		t.Helper()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)

		err := cred.Authenticate(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		return req
	}

	first := authenticate()
	if got := first.Header.Get("Authorization"); got != "Bearer token-1" {
		t.Fatalf("expected Bearer token-1, got %q", got)
	}

	// A request sent with another credential does not invalidate the cached token.
	other := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost", nil)
	other.Header.Set("Authorization", "Bearer custom")
	cred.InvalidateCredential(other)

	if got := authenticate().Header.Get("Authorization"); got != "Bearer token-1" {
		t.Errorf("expected the cached token to be kept, got %q", got)
	}

	// The rejected token is removed, and the next request fetches a new one.
	cred.InvalidateCredential(first)

	second := authenticate()
	if got := second.Header.Get("Authorization"); got != "Bearer token-2" {
		t.Errorf("expected a new token after the invalidation, got %q", got)
	}

	// A late rejection of the old token does not remove the new one.
	cred.InvalidateCredential(first)

	if got := authenticate().Header.Get("Authorization"); got != "Bearer token-2" {
		t.Errorf("expected the new token to be kept, got %q", got)
	}

	if fetches.Load() != 2 {
		t.Errorf("expected 2 token requests, got %d", fetches.Load())
	}
}
