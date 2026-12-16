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

package basicauth

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/goutils"
)

func TestNewBasicCredential(t *testing.T) {
	t.Run("creates credential with valid config", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("testpass")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if cred == nil {
			t.Fatal("expected credential to be created")
		}

		if cred.username != "testuser" {
			t.Errorf("expected username 'testuser', got '%s'", cred.username)
		}

		if cred.password != "testpass" {
			t.Errorf("expected password 'testpass', got '%s'", cred.password)
		}

		if !goutils.EqualPtr(cred, cred) {
			t.Errorf("expected self equality, got 'false'")
		}

		if goutils.EqualPtr(cred, nil) {
			t.Errorf("expected not equal, got 'true'")
		}
	})

	t.Run("creates credential with custom header", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Header:   "X-Custom-Auth",
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("testpass")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if cred.header != "X-Custom-Auth" {
			t.Errorf("expected header 'X-Custom-Auth', got '%s'", cred.header)
		}
	})

	t.Run("returns error when username resolution fails", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringVariable("NONEXISTENT_VAR")),
			Password: new(goenvconf.NewEnvStringValue("testpass")),
		}

		_, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())

		if err == nil {
			t.Error("expected error when username resolution fails")
		}
	})

	t.Run("returns error when password resolution fails", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringVariable("NONEXISTENT_VAR")),
		}

		_, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())

		if err == nil {
			t.Error("expected error when password resolution fails")
		}
	})
}

func TestBasicCredential_Authenticate(t *testing.T) {
	t.Run("authenticates with standard Authorization header", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("testpass")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		err = cred.Authenticate(req)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		authHeader := req.Header.Get("Authorization")
		if authHeader == "" {
			t.Fatal("expected Authorization header to be set")
		}

		// Verify the header format
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:testpass"))
		if authHeader != expectedAuth {
			t.Errorf("expected Authorization header '%s', got '%s'", expectedAuth, authHeader)
		}
	})

	t.Run("authenticates with custom header", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Header:   "X-Custom-Auth",
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("testpass")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		err = cred.Authenticate(req, authscheme.WithAuthenticationName("test"))
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		authHeader := req.Header.Get("X-Custom-Auth")
		if authHeader == "" {
			t.Fatal("expected X-Custom-Auth header to be set")
		}

		// Verify the header format
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:testpass"))
		if authHeader != expectedAuth {
			t.Errorf("expected X-Custom-Auth header '%s', got '%s'", expectedAuth, authHeader)
		}
	})

	t.Run("returns error when both username and password are empty", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("")),
			Password: new(goenvconf.NewEnvStringValue("")),
		}

		_, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != authscheme.ErrAuthCredentialEmpty {
			t.Fatalf("expected failed credential, got: %v", err)
		}
	})

	t.Run("authenticates with username only (no password)", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		err = cred.Authenticate(req)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		authHeader := req.Header.Get("Authorization")
		if authHeader == "" {
			t.Fatal("expected Authorization header to be set")
		}
	})

	t.Run("authenticates with username only using custom header", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Header:   "X-Custom-Auth",
			Username: new(goenvconf.NewEnvStringValue("testuser")),
			Password: new(goenvconf.NewEnvStringValue("")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		err = cred.Authenticate(req)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		authHeader := req.Header.Get("X-Custom-Auth")
		if authHeader == "" {
			t.Fatal("expected X-Custom-Auth header to be set")
		}

		// RFC 7617 always separates the user-id and password with a colon, as SetBasicAuth does.
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:"))
		if authHeader != expectedAuth {
			t.Errorf("expected X-Custom-Auth header '%s', got '%s'", expectedAuth, authHeader)
		}
	})

	t.Run("does not URL-escape special characters using custom header", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Header:   "X-Custom-Auth",
			Username: new(goenvconf.NewEnvStringValue("user@example.com")),
			Password: new(goenvconf.NewEnvStringValue("p@ss:w0rd! #%")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)

		err = cred.Authenticate(req)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		// The custom header must carry the same value as the standard Authorization header.
		expected := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		expected.SetBasicAuth("user@example.com", "p@ss:w0rd! #%")

		if got, want := req.Header.Get("X-Custom-Auth"), expected.Header.Get("Authorization"); got != want {
			t.Errorf("expected X-Custom-Auth header '%s', got '%s'", want, got)
		}
	})

	t.Run("returns error for nil config", func(t *testing.T) {
		_, err := NewBasicCredential(nil, nil)
		if !errors.Is(err, authscheme.ErrAuthConfigRequired) {
			t.Errorf("expected ErrAuthConfigRequired, got %v", err)
		}
	})

	t.Run("authenticates with special characters in credentials", func(t *testing.T) {
		config := &BasicAuthConfig{
			Type:     authscheme.BasicAuthScheme,
			Username: new(goenvconf.NewEnvStringValue("user@example.com")),
			Password: new(goenvconf.NewEnvStringValue("p@ss:w0rd!")),
		}

		cred, err := NewBasicCredential(config, authscheme.NewHTTPClientAuthenticatorOptions())
		if err != nil {
			t.Fatalf("failed to create credential: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		err = cred.Authenticate(req)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		authHeader := req.Header.Get("Authorization")
		if authHeader == "" {
			t.Fatal("expected Authorization header to be set")
		}

		// Verify the header format with special characters
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user@example.com:p@ss:w0rd!"))
		if authHeader != expectedAuth {
			t.Errorf("expected Authorization header '%s', got '%s'", expectedAuth, authHeader)
		}
	})
}
