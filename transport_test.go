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
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/relychan/gohttpc"
	"github.com/relychan/goutils"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

func TestTransportFromConfig_Defaults(t *testing.T) {
	maxIdleConnsPerHost := runtime.GOMAXPROCS(0) + 1

	testCases := []struct {
		name                          string
		config                        *gohttpc.HTTPTransportConfig
		options                       *gohttpc.ClientOptions
		expectedMaxIdleConnsPerHost   int
		expectedResponseHeaderTimeout time.Duration
	}{
		{
			name:                          "no config",
			options:                       gohttpc.NewClientOptions(),
			expectedMaxIdleConnsPerHost:   maxIdleConnsPerHost,
			expectedResponseHeaderTimeout: time.Minute,
		},
		{
			name:                          "empty config",
			config:                        &gohttpc.HTTPTransportConfig{},
			options:                       gohttpc.NewClientOptions(),
			expectedMaxIdleConnsPerHost:   maxIdleConnsPerHost,
			expectedResponseHeaderTimeout: time.Minute,
		},
		{
			name:                          "nil options",
			expectedMaxIdleConnsPerHost:   maxIdleConnsPerHost,
			expectedResponseHeaderTimeout: time.Minute,
		},
		{
			name:                          "client timeout covers the response headers",
			options:                       gohttpc.NewClientOptions(gohttpc.WithTimeout(5 * time.Minute)),
			expectedMaxIdleConnsPerHost:   maxIdleConnsPerHost,
			expectedResponseHeaderTimeout: 0,
		},
		{
			name: "configured values win",
			config: &gohttpc.HTTPTransportConfig{
				MaxIdleConnsPerHost:   new(50),
				ResponseHeaderTimeout: new(goutils.Duration(30 * time.Second)),
			},
			options:                       gohttpc.NewClientOptions(gohttpc.WithTimeout(5 * time.Minute)),
			expectedMaxIdleConnsPerHost:   50,
			expectedResponseHeaderTimeout: 30 * time.Second,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			transport := gohttpc.TransportFromConfig(tc.config, tc.options)

			if transport.MaxIdleConnsPerHost != tc.expectedMaxIdleConnsPerHost {
				t.Errorf("expected MaxIdleConnsPerHost %d, got %d", tc.expectedMaxIdleConnsPerHost, transport.MaxIdleConnsPerHost)
			}

			if transport.ResponseHeaderTimeout != tc.expectedResponseHeaderTimeout {
				t.Errorf("expected ResponseHeaderTimeout %s, got %s", tc.expectedResponseHeaderTimeout, transport.ResponseHeaderTimeout)
			}

			if transport.ExpectContinueTimeout != time.Second {
				t.Errorf("expected ExpectContinueTimeout 1s, got %s", transport.ExpectContinueTimeout)
			}

			if !transport.DisableCompression {
				t.Error("expected the transport not to decompress responses")
			}
		})
	}
}

// recordingUpDownCounter keeps the sum and the attribute sets of the added values.
type recordingUpDownCounter struct {
	noop.Int64UpDownCounter

	lock sync.Mutex
	sum  int64
	sets []attribute.Set
}

func (c *recordingUpDownCounter) Add(_ context.Context, incr int64, options ...metric.AddOption) {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.sum += incr
	c.sets = append(c.sets, metric.NewAddConfig(options).Attributes())
}

func (c *recordingUpDownCounter) Result() (int64, []attribute.Set) {
	c.lock.Lock()
	defer c.lock.Unlock()

	return c.sum, c.sets
}

func TestTransportDial_ConnectionMetrics(t *testing.T) {
	openConnections := &recordingUpDownCounter{}

	metrics := *gohttpc.GetHTTPClientMetrics()
	metrics.OpenConnections = openConnections

	gohttpc.SetHTTPClientMetrics(&metrics)
	t.Cleanup(func() { gohttpc.SetHTTPClientMetrics(nil) })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	port, err := strconv.Atoi(serverURL.Port())
	if err != nil {
		t.Fatal(err)
	}

	transport := gohttpc.TransportFromConfig(nil, gohttpc.NewClientOptions())

	conn, err := transport.DialContext(t.Context(), "tcp", serverURL.Host)
	if err != nil {
		t.Fatalf("failed to dial: %v", err)
	}

	_ = conn.Close()
	_ = conn.Close()

	sum, sets := openConnections.Result()
	if sum != 0 {
		t.Errorf("expected the open connections to go back to 0 after closing twice, got %d", sum)
	}

	if len(sets) == 0 {
		t.Fatal("expected the open connections to be recorded")
	}

	expected := map[attribute.Key]attribute.Value{
		"server.address":       attribute.StringValue(serverURL.Hostname()),
		"server.port":          attribute.IntValue(port),
		"network.peer.address": attribute.StringValue(serverURL.Hostname()),
		"network.peer.port":    attribute.IntValue(port),
	}

	for key, value := range expected {
		got, ok := sets[0].Value(key)
		if !ok || got != value {
			t.Errorf("expected %s = %s, got %s", key, value.Emit(), got.Emit())
		}
	}

	if got, _ := sets[0].Value("server.address"); strings.Contains(got.AsString(), ":") {
		t.Errorf("expected server.address without the port, got %s", got.AsString())
	}
}
