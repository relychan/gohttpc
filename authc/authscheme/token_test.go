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

package authscheme

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenLocation_InjectRequest_Header(t *testing.T) {
	t.Run("injects token into header", func(t *testing.T) {
		location := TokenLocation{
			In:   InHeader,
			Name: "Authorization",
		}

		if location.IsZero() {
			t.Errorf("expected non-zero, for zero")
		}

		if !location.Equal(location) {
			t.Errorf("expected equal, got not equal")
		}

		_, err := ValidateTokenLocation(location)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		injected, err := location.InjectRequest(req, "test-token", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		if req.Header.Get("Authorization") != "test-token" {
			t.Errorf("expected Authorization header to be 'test-token', got '%s'", req.Header.Get("Authorization"))
		}
	})

	t.Run("does not replace existing header when replace=false", func(t *testing.T) {
		location := TokenLocation{
			In:   InHeader,
			Name: "Authorization",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		req.Header.Set("Authorization", "existing-token")

		injected, err := location.InjectRequest(req, "new-token", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected injected to be true")
		}

		if req.Header.Get("Authorization") != "existing-token" {
			t.Errorf("expected Authorization header to remain 'existing-token', got '%s'", req.Header.Get("Authorization"))
		}
	})

	t.Run("replaces existing header when replace=true", func(t *testing.T) {
		location := TokenLocation{
			In:   InHeader,
			Name: "Authorization",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		req.Header.Set("Authorization", "existing-token")

		injected, err := location.InjectRequest(req, "new-token", true)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		if req.Header.Get("Authorization") != "new-token" {
			t.Errorf("expected Authorization header to be 'new-token', got '%s'", req.Header.Get("Authorization"))
		}
	})

	t.Run("returns false when value is empty", func(t *testing.T) {
		location := TokenLocation{
			In:   InHeader,
			Name: "Authorization",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		injected, err := location.InjectRequest(req, "", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if injected {
			t.Error("expected injected to be false for empty value")
		}

		if req.Header.Get("Authorization") != "" {
			t.Error("expected Authorization header to be empty")
		}
	})
}

func TestTokenLocation_InjectRequest_Query(t *testing.T) {
	t.Run("injects token into query parameter", func(t *testing.T) {
		location := TokenLocation{
			In:   InQuery,
			Name: "access_token",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com/api", nil)
		injected, err := location.InjectRequest(req, "test-token", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		if req.URL.Query().Get("access_token") != "test-token" {
			t.Errorf("expected access_token query param to be 'test-token', got '%s'", req.URL.Query().Get("access_token"))
		}
	})

	t.Run("returns false when value is empty", func(t *testing.T) {
		location := TokenLocation{
			In:   InQuery,
			Name: "access_token",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com/api", nil)
		injected, err := location.InjectRequest(req, "", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if injected {
			t.Error("expected injected to be false for empty value")
		}

		if req.URL.Query().Get("access_token") != "" {
			t.Error("expected access_token query param to be empty")
		}
	})

	t.Run("preserves existing query parameters", func(t *testing.T) {
		location := TokenLocation{
			In:   InQuery,
			Name: "access_token",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com/api?foo=bar", nil)
		injected, err := location.InjectRequest(req, "test-token", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		if req.URL.Query().Get("foo") != "bar" {
			t.Error("expected existing query parameter to be preserved")
		}

		if req.URL.Query().Get("access_token") != "test-token" {
			t.Error("expected access_token query param to be set")
		}
	})
}

func TestTokenLocation_InjectRequest_Cookie(t *testing.T) {
	t.Run("does not inject cookie when replace=false and cookie exists", func(t *testing.T) {
		location := TokenLocation{
			In:   InCookie,
			Name: "session",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: "existing-value"})

		injected, err := location.InjectRequest(req, "new-value", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected injected to be true when cookie exists")
		}
	})

	t.Run("injects cookie when cookie does not exist", func(t *testing.T) {
		location := TokenLocation{
			In:   InCookie,
			Name: "session",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		req.AddCookie(&http.Cookie{Name: "other", Value: "1"})

		injected, err := location.InjectRequest(req, "new-value", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		cookie, err := req.Cookie("session")
		if err != nil || cookie.Value != "new-value" {
			t.Errorf("expected session cookie to be 'new-value', got %v, %v", cookie, err)
		}

		if other, err := req.Cookie("other"); err != nil || other.Value != "1" {
			t.Errorf("expected other cookie to be preserved, got %v, %v", other, err)
		}
	})

	t.Run("replaces existing cookie when replace=true", func(t *testing.T) {
		location := TokenLocation{
			In:   InCookie,
			Name: "session",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: "existing-value"})
		req.AddCookie(&http.Cookie{Name: "other", Value: "1"})

		injected, err := location.InjectRequest(req, "new-value", true)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		var sessions []string

		for _, cookie := range req.Cookies() {
			if cookie.Name == "session" {
				sessions = append(sessions, cookie.Value)
			}
		}

		if len(sessions) != 1 || sessions[0] != "new-value" {
			t.Errorf("expected one session cookie 'new-value', got %v", sessions)
		}

		if other, err := req.Cookie("other"); err != nil || other.Value != "1" {
			t.Errorf("expected other cookie to be preserved, got %v, %v", other, err)
		}
	})
}

func TestTokenLocation_InjectRequest_NoDuplicateQuery(t *testing.T) {
	location := TokenLocation{
		In:   InQuery,
		Name: "access_token",
	}

	t.Run("keeps existing query value when replace=false", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "https://example.com/api?access_token=old", nil)

		injected, err := location.InjectRequest(req, "new", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected injected to be true when the query parameter exists")
		}

		if values := req.URL.Query()["access_token"]; len(values) != 1 || values[0] != "old" {
			t.Errorf("expected access_token to be [old], got %v", values)
		}
	})

	t.Run("replaces existing query value when replace=true", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "https://example.com/api?access_token=old", nil)

		_, err := location.InjectRequest(req, "new", true)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if values := req.URL.Query()["access_token"]; len(values) != 1 || values[0] != "new" {
			t.Errorf("expected access_token to be [new], got %v", values)
		}
	})
}

func TestTokenLocation_InjectRequest_EmptyValueWithScheme(t *testing.T) {
	location := TokenLocation{
		In:     InHeader,
		Name:   "Authorization",
		Scheme: "bearer",
	}

	req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)

	injected, err := location.InjectRequest(req, "", false)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if injected {
		t.Error("expected injected to be false for empty value")
	}

	if got := req.Header.Get("Authorization"); got != "" {
		t.Errorf("expected no Authorization header, got %q", got)
	}
}

func TestTokenLocation_addTokenSchemeToValue(t *testing.T) {
	t.Run("adds Bearer scheme", func(t *testing.T) {
		location := TokenLocation{
			Scheme: "bearer",
		}

		result := location.addTokenSchemeToValue("test-token")

		if result != "Bearer test-token" {
			t.Errorf("expected 'Bearer test-token', got '%s'", result)
		}
	})

	t.Run("returns value as-is when scheme is empty", func(t *testing.T) {
		location := TokenLocation{
			Scheme: "",
		}

		result := location.addTokenSchemeToValue("test-token")

		if result != "test-token" {
			t.Errorf("expected 'test-token', got '%s'", result)
		}
	})

	t.Run("adds custom scheme", func(t *testing.T) {
		location := TokenLocation{
			Scheme: "custom",
		}

		result := location.addTokenSchemeToValue("test-token")

		if result != "custom test-token" {
			t.Errorf("expected 'custom test-token', got '%s'", result)
		}
	})

	t.Run("injects bearer token with scheme into header", func(t *testing.T) {
		location := TokenLocation{
			In:     InHeader,
			Name:   "Authorization",
			Scheme: "bearer",
		}

		req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
		injected, err := location.InjectRequest(req, "test-token", false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		if !injected {
			t.Error("expected token to be injected")
		}

		if req.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("expected Authorization header to be 'Bearer test-token', got '%s'", req.Header.Get("Authorization"))
		}
	})
}
