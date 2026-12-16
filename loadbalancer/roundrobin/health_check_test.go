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

package roundrobin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relychan/gohttpc/loadbalancer"
)

func TestWeightedRoundRobin_StartHealthCheckStops(t *testing.T) {
	probes := &atomic.Int32{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		probes.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	host, err := loadbalancer.NewHost(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}

	wrr, err := NewWeightedRoundRobin(
		[]*loadbalancer.Host{host},
		WithHealthCheckInterval(10*time.Millisecond),
	)
	if err != nil {
		t.Fatal(err)
	}

	startLoop := func() <-chan struct{} {
		done := make(chan struct{})

		go func() {
			defer close(done)
			// The context is never canceled, so only a restart or Close can stop the loop.
			wrr.StartHealthCheck(context.Background())
		}()

		return done
	}

	waitForProbes := func(minimum int32) {
		t.Helper()

		deadline := time.Now().Add(2 * time.Second)

		for probes.Load() < minimum {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %d health check probes, got %d", minimum, probes.Load())
			}

			time.Sleep(5 * time.Millisecond)
		}
	}

	waitForDone := func(done <-chan struct{}, msg string) {
		t.Helper()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal(msg)
		}
	}

	first := startLoop()

	waitForProbes(1)

	second := startLoop()

	waitForDone(first, "expected the first health check loop to stop when the health check is started again")
	waitForProbes(probes.Load() + 1)

	err = wrr.Close()
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	waitForDone(second, "expected the health check loop to stop on Close")

	// No probes after Close.
	count := probes.Load()

	time.Sleep(50 * time.Millisecond)

	if got := probes.Load(); got != count {
		t.Errorf("expected no health check probes after Close, got %d more", got-count)
	}
}
