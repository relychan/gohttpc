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

package loadbalancer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/failsafe-go/failsafe-go/circuitbreaker"
)

const testOpenDelay = 100 * time.Millisecond

// newFlakyHost creates a host that responds 503 while down is true, and 200 otherwise.
// Its circuit opens after one failure and stays open for about [testOpenDelay].
func newFlakyHost(t *testing.T) (*Host, *atomic.Bool, *atomic.Int32) {
	t.Helper()

	down := &atomic.Bool{}
	down.Store(true)

	requests := &atomic.Int32{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)

		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	host, err := NewHost(
		server.Client(),
		server.URL,
		WithHTTPHealthCheckPolicyBuilder(
			NewHTTPHealthCheckPolicyBuilder().
				WithFailureThreshold(1).
				WithInterval(testOpenDelay),
		),
	)
	if err != nil {
		t.Fatalf("failed to create host: %v", err)
	}

	t.Cleanup(host.Close)

	// Trip the circuit with a 503 response.
	req, err := host.NewRequest(t.Context(), http.MethodGet, "/", nil)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}

	resp, err := host.Do(req)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	_ = resp.Body.Close()

	if host.State() != circuitbreaker.OpenState {
		t.Fatalf("expected open state, got: %s", host.State())
	}

	return host, down, requests
}

func TestHost_SingleHostRecovery(t *testing.T) {
	host, down, _ := newFlakyHost(t)

	// While the circuit is open, requests to a host in outage fail fast.
	_, err := host.NewRequest(t.Context(), http.MethodGet, "/", nil)
	if err == nil {
		t.Fatal("expected an error while the circuit is open")
	}

	down.Store(false)
	time.Sleep(testOpenDelay + 20*time.Millisecond)

	// After the open delay, a request is let through to test if the host has recovered.
	req, err := host.NewRequest(t.Context(), http.MethodGet, "/", nil)
	if err != nil {
		t.Fatalf("expected the request to be let through after the open delay, got: %v", err)
	}

	resp, err := host.Do(req)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	_ = resp.Body.Close()

	if host.State() != circuitbreaker.ClosedState {
		t.Errorf("expected closed state after a successful request, got: %s", host.State())
	}

	if status, _ := host.GetLastHTTPErrorStatus(); status != 0 {
		t.Errorf("expected the last error status to be cleared, got: %d", status)
	}
}

func TestHost_CheckHealthRecovery(t *testing.T) {
	host, down, requests := newFlakyHost(t)

	down.Store(false)
	requests.Store(0)

	// The open delay has not passed yet, so the probe is skipped.
	host.CheckHealth(t.Context())

	if got := requests.Load(); got != 0 {
		t.Errorf("expected no probe before the open delay has passed, got %d requests", got)
	}

	if host.State() != circuitbreaker.OpenState {
		t.Errorf("expected open state, got: %s", host.State())
	}

	time.Sleep(testOpenDelay + 20*time.Millisecond)

	// A successful probe closes the circuit.
	host.CheckHealth(t.Context())

	if got := requests.Load(); got != 1 {
		t.Errorf("expected 1 probe request, got %d", got)
	}

	if host.State() != circuitbreaker.ClosedState {
		t.Errorf("expected closed state after a successful probe, got: %s", host.State())
	}

	if status, _ := host.GetLastHTTPErrorStatus(); status != 0 {
		t.Errorf("expected the last error status to be cleared, got: %d", status)
	}

	// A failed probe opens the circuit again.
	down.Store(true)
	host.CheckHealth(context.Background())

	if host.State() != circuitbreaker.OpenState {
		t.Errorf("expected open state after a failed probe, got: %s", host.State())
	}
}
