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
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/failsafe-go/failsafe-go/retrypolicy"
	"github.com/hasura/goenvconf"
	"github.com/relychan/gocompress"
	"github.com/relychan/gohttpc/authc/authscheme"
	"go.opentelemetry.io/otel/attribute"
)

// RequestOptionsGetter abstracts an interface to get the [RequestOptions].
type RequestOptionsGetter interface {
	GetRequestOptions() *RequestOptions
}

// RequestOptions defines options for the request.
type RequestOptions struct {
	CustomAttributesFunc        CustomAttributesFunc
	Retry                       retrypolicy.RetryPolicy[*http.Response]
	Timeout                     time.Duration
	Authenticator               authscheme.HTTPClientAuthenticator
	UserAgent                   string
	AllowedTraceRequestHeaders  []string
	AllowedTraceResponseHeaders []string
	LogLevel                    slog.Level
	// Compressors compress request bodies and decompress response bodies according to
	// the Content-Encoding header. Create it with [gocompress.WithMaxDecompressedSize] to
	// protect the client from decompression bombs. If nil, [gocompress.Default] is used,
	// which has no size limit.
	Compressors *gocompress.Compressors
	// RetryNonIdempotent enables retries of requests with non-idempotent methods, such as POST and PATCH.
	// By default, only requests with idempotent methods (GET, HEAD, OPTIONS, TRACE, PUT and DELETE)
	// or with an Idempotency-Key or X-Idempotency-Key header are retried.
	RetryNonIdempotent        bool
	TraceHighCardinalityPath  bool
	MetricHighCardinalityPath bool
	ClientTraceEnabled        bool
}

var _ RequestOptionsGetter = (*RequestOptions)(nil)

// GetRequestOptions gets the inner [RequestOptions].
func (ro *RequestOptions) GetRequestOptions() *RequestOptions {
	return ro
}

// IsTraceRequestHeadersEnabled checks if the trace request headers are enabled.
func (ro *RequestOptions) IsTraceRequestHeadersEnabled() bool {
	return ro.AllowedTraceRequestHeaders == nil || len(ro.AllowedTraceRequestHeaders) > 0
}

// IsTraceResponseHeadersEnabled checks if the trace request headers are enabled.
func (ro *RequestOptions) IsTraceResponseHeadersEnabled() bool {
	return ro.AllowedTraceResponseHeaders == nil || len(ro.AllowedTraceResponseHeaders) > 0
}

// getCompressors returns the configured compressors or the default one.
func (ro *RequestOptions) getCompressors() *gocompress.Compressors {
	if ro.Compressors != nil {
		return ro.Compressors
	}

	return gocompress.Default
}

// ClientOptions defines options for the client.
type ClientOptions struct {
	RequestOptions
	authscheme.HTTPClientAuthenticatorOptions

	HTTPClient *http.Client
}

// NewClientOptions create a new [ClientOptions] instance.
func NewClientOptions(options ...ClientOption) *ClientOptions {
	opts := ClientOptions{
		UserAgent:                      "gohttpc/" + getBuildVersion(),
		ClientTraceEnabled:             os.Getenv("HTTP_CLIENT_TRACE_ENABLED") == "true",
		LogLevel:                       slog.LevelDebug,
		HTTPClientAuthenticatorOptions: *authscheme.NewHTTPClientAuthenticatorOptions(),
	}

	for _, opt := range options {
		opt(&opts)
	}

	return &opts
}

var _ RequestOptionsGetter = (*ClientOptions)(nil)

// GetRequestOptions gets the inner [RequestOptions].
func (co *ClientOptions) GetRequestOptions() *RequestOptions {
	return &co.RequestOptions
}

// Clone creates a new ClientOptions instance with copied values.
func (co *ClientOptions) Clone(options ...ClientOption) *ClientOptions {
	newOptions := *co

	for _, opt := range options {
		opt(&newOptions)
	}

	return &newOptions
}

// CustomAttributesFunc abstracts a function to add custom attributes to spans and metrics.
type CustomAttributesFunc func(Requester) []attribute.KeyValue

// ClientOption abstracts a function to modify client options.
type ClientOption func(*ClientOptions)

// RequestOption abstracts a function to modify request options.
type RequestOption func(*RequestOptions)

// WithHTTPClient create an option to set the HTTP client.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(co *ClientOptions) {
		co.HTTPClient = httpClient
	}
}

// WithTraceHighCardinalityPath enables high cardinality path on traces.
func WithTraceHighCardinalityPath(enabled bool) ClientOption {
	return func(co *ClientOptions) {
		co.TraceHighCardinalityPath = enabled
	}
}

// WithMetricHighCardinalityPath enables high cardinality path on metrics.
func WithMetricHighCardinalityPath(enabled bool) ClientOption {
	return func(co *ClientOptions) {
		co.MetricHighCardinalityPath = enabled
	}
}

// WithCustomAttributesFunc sets the function to add custom attributes to spans and metrics.
func WithCustomAttributesFunc(fn CustomAttributesFunc) ClientOption {
	return func(co *ClientOptions) {
		co.CustomAttributesFunc = fn
	}
}

// WithRetry creates an option to set the default retry policy.
func WithRetry(retry retrypolicy.RetryPolicy[*http.Response]) ClientOption {
	return func(co *ClientOptions) {
		co.Retry = retry
	}
}

// WithRetryNonIdempotent creates an option to enable retries of requests with non-idempotent methods,
// such as POST and PATCH. Enable it only if the server handles repeated requests safely.
func WithRetryNonIdempotent(enabled bool) ClientOption {
	return func(co *ClientOptions) {
		co.RetryNonIdempotent = enabled
	}
}

// WithTimeout creates an option to set the default timeout.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(co *ClientOptions) {
		co.Timeout = timeout
	}
}

// WithCompressors creates an option to set the compressors for request and response bodies.
// For example, to limit the size of decompressed response bodies:
//
//	gohttpc.WithCompressors(gocompress.NewCompressors(gocompress.WithMaxDecompressedSize(100 << 20)))
func WithCompressors(compressors *gocompress.Compressors) ClientOption {
	return func(co *ClientOptions) {
		co.Compressors = compressors
	}
}

// WithLogLevel creates an option to set the level for printing logs.
func WithLogLevel(level slog.Level) ClientOption {
	return func(co *ClientOptions) {
		co.LogLevel = level
	}
}

// WithAuthenticator creates an option to set the default authenticator.
func WithAuthenticator(authenticator authscheme.HTTPClientAuthenticator) ClientOption {
	return func(co *ClientOptions) {
		co.Authenticator = authenticator
	}
}

// EnableClientTrace creates an option to enable the HTTP client trace.
func EnableClientTrace(enabled bool) ClientOption {
	return func(co *ClientOptions) {
		co.ClientTraceEnabled = enabled
	}
}

// AllowTraceRequestHeaders creates an option to set allowed headers for tracing.
func AllowTraceRequestHeaders(keys []string) ClientOption {
	return func(co *ClientOptions) {
		co.AllowedTraceRequestHeaders = keys
	}
}

// AllowTraceResponseHeaders creates an option to set allowed headers for tracing.
func AllowTraceResponseHeaders(keys []string) ClientOption {
	return func(co *ClientOptions) {
		co.AllowedTraceResponseHeaders = keys
	}
}

// WithUserAgent creates an option to set the user agent.
func WithUserAgent(userAgent string) ClientOption {
	return func(co *ClientOptions) {
		co.UserAgent = userAgent
	}
}

// WithGetEnvFunc returns a function to set the GetEnvFunc getter to [HTTPClientAuthenticatorOptions].
func WithGetEnvFunc(getter goenvconf.GetEnvFunc) ClientOption {
	return func(co *ClientOptions) {
		if getter == nil {
			return
		}

		co.GetEnv = getter
	}
}
