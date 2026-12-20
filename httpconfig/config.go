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

package httpconfig

import (
	"net/http"
	"time"

	"github.com/relychan/gocompress"
	"github.com/relychan/gohttpc"
	"github.com/relychan/gohttpc/authc"
	"github.com/relychan/goutils"
)

// HTTPClientConfig contains configurations to create client.
type HTTPClientConfig struct {
	// Default maximum timeout in seconds that is applied for all requests.
	Timeout int `json:"timeout,omitempty" jsonschema:"minimum=0" yaml:"timeout"`
	// Maximum size in bytes of a response body after it is decompressed from the Content-Encoding header.
	// It protects the client from decompression bombs. Zero, negative or unset means no limit.
	MaxDecompressedSize int64 `json:"maxDecompressedSize,omitempty" yaml:"maxDecompressedSize,omitempty"`
	// Transport stores the http.Transport configuration for the http client.
	Transport *gohttpc.HTTPTransportConfig `json:"transport,omitempty" yaml:"transport,omitempty"`
	// The transport layer security (LTS) configuration for the mutualTLS authentication.
	TLS *TLSConfig `json:"tls,omitempty" yaml:"tls,omitempty"`
	// Retry policy of client requests.
	Retry *HTTPRetryConfig `json:"retry,omitempty" yaml:"retry,omitempty"`
	// Authentication configuration.
	Authentication *authc.HTTPClientAuthConfig `json:"authentication,omitempty" yaml:"authentication,omitempty"`
}

// IsZero if the current instance is empty.
func (c *HTTPClientConfig) IsZero() bool {
	return c.Timeout <= 0 &&
		c.MaxDecompressedSize == 0 &&
		goutils.IsZeroPtr(c.Transport) &&
		goutils.IsZeroPtr(c.TLS) &&
		goutils.IsZeroPtr(c.Retry) &&
		c.Authentication == nil
}

// Equal checks if the target value is equal.
func (j HTTPClientConfig) Equal(target HTTPClientConfig) bool {
	return j.Timeout == target.Timeout &&
		j.MaxDecompressedSize == target.MaxDecompressedSize &&
		goutils.EqualPtr(j.Transport, target.Transport) &&
		goutils.EqualPtr(j.TLS, target.TLS) &&
		goutils.EqualPtr(j.Retry, target.Retry) &&
		goutils.EqualPtr(j.Authentication, target.Authentication)
}

// NewClientFromConfig creates a HTTP client wrapper with configuration.
func NewClientFromConfig(
	config *HTTPClientConfig,
	options ...gohttpc.ClientOption,
) (*gohttpc.Client, error) {
	opts, err := NewClientOptionsFromConfig(config, options...)
	if err != nil {
		return nil, err
	}

	return gohttpc.NewClientWithOptions(opts), nil
}

// NewClientOptionsFromConfig creates a client options from configuration.
func NewClientOptionsFromConfig(
	config *HTTPClientConfig,
	options ...gohttpc.ClientOption,
) (*gohttpc.ClientOptions, error) {
	opts := gohttpc.NewClientOptions(options...)

	if config == nil {
		return opts, nil
	}

	if config.Timeout > 0 {
		opts.Timeout = time.Duration(config.Timeout) * time.Second
	}

	if config.MaxDecompressedSize > 0 {
		opts.Compressors = gocompress.NewCompressors(
			gocompress.WithMaxDecompressedSize(config.MaxDecompressedSize),
		)
	}

	if config.Retry != nil {
		retry, err := config.Retry.ToRetryPolicy() //nolint:bodyclose
		if err != nil {
			return nil, err
		}

		opts.Retry = retry

		if config.Retry.RetryNonIdempotent {
			opts.RetryNonIdempotent = true
		}
	}

	httpClient, err := NewHTTPClientFromConfig(config, opts)
	if err != nil {
		return nil, err
	}

	opts.HTTPClient = httpClient

	if config.Authentication != nil {
		// Token requests use the HTTP client of the API, so that its TLS and transport settings apply.
		authOptions := opts.HTTPClientAuthenticatorOptions
		if authOptions.HTTPClient == nil {
			authOptions.HTTPClient = httpClient
		}

		authenticator, err := authc.NewAuthenticatorFromConfig(
			config.Authentication,
			&authOptions,
		)
		if err != nil {
			return nil, err
		}

		opts.Authenticator = authenticator
	}

	return opts, nil
}

// NewHTTPClientFromConfig creates a HTTP client with configuration.
func NewHTTPClientFromConfig(
	config *HTTPClientConfig,
	options *gohttpc.ClientOptions,
) (*http.Client, error) {
	if config.Transport == nil && config.TLS == nil && options.HTTPClient != nil {
		return options.HTTPClient, nil
	}

	newTransport := gohttpc.TransportFromConfig(config.Transport, options)

	if config.TLS != nil {
		tlsConfig, err := loadTLSConfig(config.TLS)
		if err != nil {
			return nil, err
		}

		newTransport.TLSClientConfig = tlsConfig
	}

	httpClient := &http.Client{
		Transport: newTransport,
	}

	if options.HTTPClient != nil {
		httpClient.CheckRedirect = options.HTTPClient.CheckRedirect
		httpClient.Jar = options.HTTPClient.Jar
	}

	return httpClient, nil
}
