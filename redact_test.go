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

package gohttpc

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hasura/gotel/otelutils"
)

func TestRedactRawURL(t *testing.T) {
	testCases := []struct {
		name     string
		rawURL   string
		expected string
	}{
		{
			name:     "no sensitive data",
			rawURL:   "https://example.com/users?page=2",
			expected: "https://example.com/users?page=2",
		},
		{
			name:     "password in user info",
			rawURL:   "https://user:secret@example.com/users",
			expected: "https://user:xxxxx@example.com/users",
		},
		{
			name:     "sensitive query parameters",
			rawURL:   "https://example.com/users?api_key=secret&page=2&access_token=secret",
			expected: "https://example.com/users?api_key=[REDACTED]&page=2&access_token=[REDACTED]",
		},
		{
			name:     "invalid URL",
			rawURL:   "https://user:secret@example.com/%zz",
			expected: otelutils.MaskString,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactRawURL(tc.rawURL); got != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, got)
			}
		})
	}
}

func TestExecute_RedactURLInLogs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	var logs bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: LogLevelTrace}))
	ctx := context.WithValue(t.Context(), otelutils.LoggerContextKey, logger)

	requestURL := strings.Replace(server.URL, "http://", "http://user:secret-password@", 1) +
		"/users?api_key=secret-key&page=2"

	resp, err := NewClient().R(http.MethodGet, requestURL).Execute(ctx)
	if err != nil {
		t.Fatalf("expected nil error, got: %s", err)
	}

	_ = resp.Body.Close()

	output := logs.String()

	for _, secret := range []string{"secret-password", "secret-key"} {
		if strings.Contains(output, secret) {
			t.Errorf("expected logs not to contain %q, got: %s", secret, output)
		}
	}

	if !strings.Contains(output, "page=2") {
		t.Errorf("expected logs to keep non-sensitive query parameters, got: %s", output)
	}
}
