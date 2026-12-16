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
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hasura/gotel/otelutils"
	"github.com/relychan/gohttpc"
	"github.com/relychan/goutils"
)

func TestExecute_DebugKeepsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"title":"Bad Request","detail":"invalid input"}`))
	}))
	defer server.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx := otelutils.NewContextWithLogger(t.Context(), logger)

	client := gohttpc.NewClient()
	defer client.Close()

	req := client.R(http.MethodPost, server.URL)
	req.Header().Set("Content-Type", "application/json")
	req.SetBody(strings.NewReader(`{"input":1}`))

	_, err := req.Execute(ctx)

	httpErr := assertHTTPError(t, err, http.StatusBadRequest)
	if httpErr.Detail != "invalid input" {
		t.Errorf("expected detail 'invalid input', got %q", httpErr.Detail)
	}
}

func TestExecute_CancelsContextOnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("failed"))
	}))
	defer server.Close()

	client := gohttpc.NewClient(gohttpc.WithTimeout(time.Minute))
	defer client.Close()

	resp, err := client.R(http.MethodGet, server.URL).Execute(t.Context())
	if err == nil {
		t.Fatal("expected an error")
	}

	if resp == nil || resp.Request == nil {
		t.Fatal("expected the response to be returned with the error")
	}

	// The body was already read into the error, so the timeout context must not wait for Close.
	if resp.Request.Context().Err() == nil {
		t.Error("expected the request context to be canceled when an error is returned")
	}
}

func TestExecute_TwiceWithBody(t *testing.T) {
	var (
		lock   sync.Mutex
		bodies []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		lock.Lock()
		bodies = append(bodies, string(body))
		lock.Unlock()

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := gohttpc.NewClient()
	defer client.Close()

	req := client.R(http.MethodPost, server.URL)
	req.SetBody(strings.NewReader("hello"))

	resp, err := req.Execute(t.Context())
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	goutils.CloseResponse(resp)

	// The body was consumed, so executing again must fail instead of sending an empty body.
	_, err = req.Execute(t.Context())
	if !errors.Is(err, gohttpc.ErrRequestAlreadyExecuted) {
		t.Errorf("expected ErrRequestAlreadyExecuted, got: %v", err)
	}

	// Setting a new body makes the request executable again.
	req.SetBody(strings.NewReader("world"))

	resp, err = req.Execute(t.Context())
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	goutils.CloseResponse(resp)

	lock.Lock()
	defer lock.Unlock()

	if len(bodies) != 2 || bodies[0] != "hello" || bodies[1] != "world" {
		t.Errorf("expected the server to receive [hello world], got %q", bodies)
	}
}

func TestExecute_TwiceWithoutBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := gohttpc.NewClient()
	defer client.Close()

	req := client.R(http.MethodGet, server.URL)

	for range 2 {
		resp, err := req.Execute(t.Context())
		if err != nil {
			t.Fatalf("expected a request without body to be executable again, got: %v", err)
		}

		goutils.CloseResponse(resp)
	}
}

func TestExecute_DecompressedResponseHeaders(t *testing.T) {
	const content = "hello world"

	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	_, _ = writer.Write([]byte(content))
	_ = writer.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(compressed.Bytes())
	}))
	defer server.Close()

	client := gohttpc.NewClient()
	defer client.Close()

	req := client.R(http.MethodGet, server.URL)
	// Ask for gzip explicitly, so that the transport leaves the decompression to the client.
	req.Header().Set("Accept-Encoding", "gzip")

	resp, err := req.Execute(t.Context())
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	defer goutils.CloseResponse(resp)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if string(body) != content {
		t.Errorf("expected body %q, got %q", content, body)
	}

	// Same as the transport does when it decompresses the body itself.
	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Errorf("expected no Content-Encoding header after decompression, got %q", got)
	}

	if got := resp.Header.Get("Content-Length"); got != "" {
		t.Errorf("expected no Content-Length header after decompression, got %q", got)
	}

	if resp.ContentLength != -1 {
		t.Errorf("expected ContentLength -1 after decompression, got %d", resp.ContentLength)
	}

	if !resp.Uncompressed {
		t.Error("expected Uncompressed to be true")
	}
}

func TestRequest_CloneHeader(t *testing.T) {
	original := gohttpc.NewRequest(http.MethodGet, "http://localhost", nil)
	original.Header().Set("X-Test", "original")

	clone := original.Clone()
	clone.Header()["X-Test"][0] = "changed"

	if got := original.Header().Get("X-Test"); got != "original" {
		t.Errorf("expected the original header to be unchanged, got %q", got)
	}
}

// syncBuffer is a log sink that is safe for concurrent use.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func TestExecute_DebugLogsResponseBodyByResponseType(t *testing.T) {
	testCases := []struct {
		name        string
		contentType string
		logged      bool
	}{
		{name: "json", contentType: "application/json; charset=utf-8", logged: true},
		{name: "text upper case", contentType: "Text/Plain", logged: true},
		{name: "binary", contentType: "application/octet-stream", logged: false},
		{name: "ndjson", contentType: "application/x-ndjson", logged: false},
		{name: "no content type", contentType: "", logged: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.contentType == "" {
					w.Header()["Content-Type"] = nil
				} else {
					w.Header().Set("Content-Type", tc.contentType)
				}

				_, _ = w.Write([]byte("response-marker"))
			}))
			defer server.Close()

			logs := &syncBuffer{}
			logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			ctx := otelutils.NewContextWithLogger(t.Context(), logger)

			client := gohttpc.NewClient()
			defer client.Close()

			// A GET without a request Content-Type: only the response type decides.
			resp, err := client.R(http.MethodGet, server.URL).Execute(ctx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			defer goutils.CatchWarnErrorFunc(resp.Body.Close)

			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("failed to read body: %v", err)
			}

			if string(body) != "response-marker" {
				t.Errorf("expected the caller to still read the body, got %q", body)
			}

			if logged := strings.Contains(logs.String(), "response-marker"); logged != tc.logged {
				t.Errorf("expected body logged = %v, got %v; logs: %s", tc.logged, logged, logs.String())
			}
		})
	}
}

func TestExecute_DebugDoesNotBufferEventStream(t *testing.T) {
	release := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: first\n\n"))
		w.(http.Flusher).Flush()

		// The stream stays open until the client has read the first event.
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}

		_, _ = w.Write([]byte("data: last\n\n"))
	}))
	defer server.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx := otelutils.NewContextWithLogger(t.Context(), logger)

	client := gohttpc.NewClient()
	defer client.Close()

	start := time.Now()

	resp, err := client.R(http.MethodGet, server.URL).Execute(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer goutils.CatchWarnErrorFunc(resp.Body.Close)

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Execute waited %s for the stream to end", elapsed)
	}

	buf := make([]byte, len("data: first\n\n"))
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatalf("failed to read the first event: %v", err)
	}

	if string(buf) != "data: first\n\n" {
		t.Errorf("unexpected first event %q", buf)
	}

	close(release)
}
