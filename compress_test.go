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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/relychan/gocompress"
	"github.com/relychan/gohttpc"
)

func TestExecute_Compressors(t *testing.T) {
	const bodySize = 1 << 20

	var compressed bytes.Buffer

	_, err := gocompress.Default.CompressFormat(
		&compressed,
		bytes.NewReader(make([]byte, bodySize)),
		gocompress.EncodingZstd,
	)
	if err != nil {
		t.Fatalf("failed to compress the body: %s", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "zstd")
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(compressed.Bytes())
	}))
	defer server.Close()

	testCases := []struct {
		name        string
		options     []gohttpc.ClientOption
		expectedErr error
	}{
		{
			name:    "unset",
			options: nil,
		},
		{
			name: "custom limit",
			options: []gohttpc.ClientOption{
				gohttpc.WithCompressors(gocompress.NewCompressors(gocompress.WithMaxDecompressedSize(1024))),
			},
			expectedErr: gocompress.ErrDecompressedSizeExceeded,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := gohttpc.NewClient(tc.options...)

			resp, err := client.R(http.MethodGet, server.URL).Execute(t.Context())
			if err != nil {
				t.Fatalf("expected nil error, got: %s", err)
			}

			defer resp.Body.Close()

			body, err := io.ReadAll(resp.Body)

			if tc.expectedErr != nil {
				if !errors.Is(err, tc.expectedErr) {
					t.Fatalf("expected error %v, got: %v", tc.expectedErr, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("expected nil error, got: %s", err)
			}

			if len(body) != bodySize {
				t.Errorf("expected %d bytes, got %d", bodySize, len(body))
			}
		})
	}
}
