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
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/relychan/gohttpc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// recordingHistogram keeps the attribute sets of the recorded values.
type recordingHistogram struct {
	noop.Float64Histogram

	lock sync.Mutex
	sets []attribute.Set
}

func (h *recordingHistogram) Record(_ context.Context, _ float64, options ...metric.RecordOption) {
	h.lock.Lock()
	defer h.lock.Unlock()

	h.sets = append(h.sets, metric.NewRecordConfig(options).Attributes())
}

func (h *recordingHistogram) Sets() []attribute.Set {
	h.lock.Lock()
	defer h.lock.Unlock()

	return h.sets
}

// useRecordingMetrics replaces the global metrics with recording histograms for the test.
func useRecordingMetrics(t *testing.T) (requestDuration, dnsLookupDuration *recordingHistogram) {
	t.Helper()

	requestDuration = &recordingHistogram{}
	dnsLookupDuration = &recordingHistogram{}

	metrics := *gohttpc.GetHTTPClientMetrics()
	metrics.RequestDuration = requestDuration
	metrics.DNSLookupDuration = dnsLookupDuration

	gohttpc.SetHTTPClientMetrics(&metrics)
	t.Cleanup(func() { gohttpc.SetHTTPClientMetrics(nil) })

	return requestDuration, dnsLookupDuration
}

func TestExecute_RequestDurationAttributes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	expectedPort, err := strconv.Atoi(serverURL.Port())
	if err != nil {
		t.Fatal(err)
	}

	for _, clientTrace := range []bool{false, true} {
		t.Run("client trace "+strconv.FormatBool(clientTrace), func(t *testing.T) {
			requestDuration, _ := useRecordingMetrics(t)

			client := gohttpc.NewClient(gohttpc.EnableClientTrace(clientTrace))
			defer client.Close()

			resp, err := client.R(http.MethodGet, server.URL+"/test").Execute(t.Context())
			if err != nil {
				t.Fatalf("expected nil error, got: %v", err)
			}

			_ = resp.Body.Close()

			sets := requestDuration.Sets()
			if len(sets) != 1 {
				t.Fatalf("expected 1 request duration record, got %d", len(sets))
			}

			expected := map[attribute.Key]attribute.Value{
				"server.address":            attribute.StringValue(serverURL.Hostname()),
				"server.port":               attribute.IntValue(expectedPort),
				"url.scheme":                attribute.StringValue("http"),
				"http.request.method":       attribute.StringValue(http.MethodGet),
				"http.response.status_code": attribute.IntValue(http.StatusOK),
			}

			for key, value := range expected {
				got, ok := sets[0].Value(key)
				if !ok {
					t.Errorf("expected attribute %s, got: %v", key, sets[0].ToSlice())

					continue
				}

				if got != value {
					t.Errorf("expected %s=%s, got: %s", key, value.Emit(), got.Emit())
				}
			}
		})
	}
}

func TestExecute_DNSLookupDuration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}

	_, dnsLookupDuration := useRecordingMetrics(t)

	client := gohttpc.NewClient(gohttpc.EnableClientTrace(true))
	defer client.Close()

	// Use a host name so that the transport resolves it.
	resp, err := client.R(http.MethodGet, "http://localhost:"+port).Execute(t.Context())
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	_ = resp.Body.Close()

	sets := dnsLookupDuration.Sets()
	if len(sets) != 1 {
		t.Fatalf("expected 1 DNS lookup duration record, got %d", len(sets))
	}

	if got, _ := sets[0].Value("dns.question.name"); got.AsString() != "localhost" {
		t.Errorf("expected dns.question.name=localhost, got: %q", got.Emit())
	}
}

func TestExecute_ClientTraceConcurrent(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	useRecordingMetrics(t)

	httpClient := server.Client()

	client := gohttpc.NewClient(
		gohttpc.EnableClientTrace(true),
		gohttpc.WithHTTPClient(httpClient),
	)
	defer client.Close()

	var wg sync.WaitGroup

	for range 50 {
		wg.Go(func() {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			resp, err := client.R(http.MethodGet, server.URL).Execute(ctx)
			if err == nil {
				_ = resp.Body.Close()
			}
		})
	}

	wg.Wait()
}
