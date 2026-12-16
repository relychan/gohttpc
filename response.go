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
	"io"
	"mime"
	"strings"

	"github.com/hasura/gotel/otelutils"
)

// streamingContentTypes are the media types of response bodies that are read incrementally.
// Reading them whole for debug logs would block until the stream ends.
var streamingContentTypes = map[string]bool{
	"text/event-stream":         true,
	"application/x-ndjson":      true,
	"application/ndjson":        true,
	"application/jsonl":         true,
	"application/x-jsonlines":   true,
	"application/json-seq":      true,
	"application/stream+json":   true,
	"multipart/x-mixed-replace": true,
}

// isResponseBodyDebuggable reports whether a response body with the content type can be
// read whole and logged. Streaming types are excluded.
func isResponseBodyDebuggable(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(contentType))
	}

	if mediaType == "" || streamingContentTypes[mediaType] {
		return false
	}

	return otelutils.IsContentTypeDebuggable(mediaType)
}

// responseBodyWithCancel wraps the original body of the HTTP response with cancel if timeout is configured.
type responseBodyWithCancel struct {
	io.ReadCloser

	cancel func()
}

// Close closes the body reader and cancels the context.
func (rb *responseBodyWithCancel) Close() error {
	err := rb.ReadCloser.Close()

	rb.cancel()

	return err
}
