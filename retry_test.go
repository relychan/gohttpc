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

package gohttpc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/failsafe-go/failsafe-go/retrypolicy"
	"github.com/relychan/gohttpc"
)

func newTestRetryPolicy(delay time.Duration) retrypolicy.RetryPolicy[*http.Response] {
	return retrypolicy.NewBuilder[*http.Response]().
		WithMaxAttempts(3).
		WithDelay(delay).
		HandleIf(func(resp *http.Response, err error) bool {
			return err != nil || (resp != nil && resp.StatusCode >= http.StatusInternalServerError)
		}).
		Build()
}

func TestExecute_RetryMethods(t *testing.T) {
	testCases := []struct {
		name             string
		method           string
		header           string
		options          []gohttpc.ClientOption
		expectedRequests int32
	}{
		{name: "GET is retried", method: http.MethodGet, expectedRequests: 3},
		{name: "PUT is retried", method: http.MethodPut, expectedRequests: 3},
		{name: "POST is not retried", method: http.MethodPost, expectedRequests: 1},
		{name: "PATCH is not retried", method: http.MethodPatch, expectedRequests: 1},
		{name: "POST with Idempotency-Key is retried", method: http.MethodPost, header: "Idempotency-Key", expectedRequests: 3},
		{
			name:             "POST is retried if non-idempotent retries are enabled",
			method:           http.MethodPost,
			options:          []gohttpc.ClientOption{gohttpc.WithRetryNonIdempotent(true)},
			expectedRequests: 3,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer server.Close()

			options := append([]gohttpc.ClientOption{
				gohttpc.WithRetry(newTestRetryPolicy(time.Millisecond)),
			}, tc.options...)

			req := gohttpc.NewClient(options...).R(tc.method, server.URL)
			req.SetBody(strings.NewReader(`{"amount":1}`))

			if tc.header != "" {
				req.Header().Set(tc.header, "key-1")
			}

			_, err := req.Execute(t.Context())
			if err == nil {
				t.Fatal("expected an error, got nil")
			}

			if got := requests.Load(); got != tc.expectedRequests {
				t.Errorf("expected %d requests, got %d", tc.expectedRequests, got)
			}
		})
	}
}

func TestExecute_RetryContextCanceled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := gohttpc.NewClient(gohttpc.WithRetry(newTestRetryPolicy(5 * time.Second)))

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	startTime := time.Now()

	_, err := client.R(http.MethodGet, server.URL).Execute(ctx)
	if err == nil {
		t.Fatal("expected an error, got nil")
	}

	if elapsed := time.Since(startTime); elapsed > 2*time.Second {
		t.Errorf("expected the retry delay to stop when the context is canceled, took %s", elapsed)
	}
}

func TestExecute_RetriesExceededReturnsLastResponse(t *testing.T) {
	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"title":"Service Unavailable","detail":"try later"}`))
	}))
	defer server.Close()

	client := gohttpc.NewClient(gohttpc.WithRetry(newTestRetryPolicy(time.Millisecond)))
	defer client.Close()

	resp, err := client.R(http.MethodGet, server.URL).Execute(t.Context())

	if requests.Load() != 3 {
		t.Fatalf("expected 3 requests, got %d", requests.Load())
	}

	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected the last response with status 503, got %v", resp)
	}

	if retrypolicy.IsExceededError(err) || strings.Contains(err.Error(), "retries exceeded") {
		t.Errorf("expected the error of the last attempt, got %v", err)
	}

	httpErr := assertHTTPError(t, err, http.StatusServiceUnavailable)
	if httpErr.Detail != "try later" {
		t.Errorf("expected detail 'try later', got %q", httpErr.Detail)
	}
}

func TestExecute_RetriesExceededReturnsLastError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	serverURL := server.URL
	server.Close()

	client := gohttpc.NewClient(gohttpc.WithRetry(newTestRetryPolicy(time.Millisecond)))
	defer client.Close()

	resp, err := client.R(http.MethodGet, serverURL).Execute(t.Context())
	if err == nil {
		t.Fatal("expected an error")
	}

	if resp != nil {
		t.Errorf("expected no response, got status %d", resp.StatusCode)
	}

	if retrypolicy.IsExceededError(err) {
		t.Errorf("expected the connection error of the last attempt, got %v", err)
	}
}
