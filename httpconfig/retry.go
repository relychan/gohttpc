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
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/failsafe-go/failsafe-go"
	"github.com/failsafe-go/failsafe-go/retrypolicy"
	"github.com/relychan/goutils"
)

var (
	errRetryPolicyTimesPositive     = errors.New("retry policy times must be positive")
	errRetryPolicyDelayPositive     = errors.New("retry delay must be larger than 0")
	errRetryPolicyInvalidHTTPStatus = errors.New("retry http status must be in between 400 and 599")
	errRetryPolicyInvalidMultiplier = errors.New("retry multiplier must be >= 1")
	errRetryPolicyMaxDelayNegative  = errors.New("retry max delay must not be negative")
	errRetryPolicyJitterNegative    = errors.New("retry jitter must not be negative")
	errRetryPolicyInvalidJitter     = errors.New("retry jitter factor must be in between 0 and 1")
	errRetryPolicyJitterConflict    = errors.New(
		"retry jitter and jitter factor cannot be both set",
	)
)

var stoppedAfterRedirects = regexp.MustCompile(`stopped after \d+ redirects\z`)

// defaultMaxRetryAfter is the maximum delay requested by a Retry-After header that is
// honored when maxDelay is not configured.
const defaultMaxRetryAfter = time.Minute

// HTTPRetryConfig represents retry policy settings.
type HTTPRetryConfig struct {
	// Maximum number of attempts, including the first request.
	// For example, 3 sends the request at most 3 times: the first request and 2 retries. 1 disables retries.
	MaxAttempts int `json:"maxAttempts,omitempty" jsonschema:"minimum=0" mapstructure:"maxAttempts" yaml:"maxAttempts"`
	// The initial wait time in milliseconds before a retry is attempted.
	// Must be >0. Defaults to 1 second.
	Delay *int64 `json:"delay,omitempty" jsonschema:"minimum=1,default=1" mapstructure:"delay" yaml:"delay,omitempty"`
	// The max delay in milliseconds of the exponentially backing off.
	// If the max delay is smaller or equal the base delay. The delay is constant.
	MaxDelay *int64 `json:"maxDelay,omitempty" jsonschema:"minimum=1" mapstructure:"maxDelay" yaml:"maxDelay,omitempty"`
	// HTTPStatus lists the HTTP status codes to retry. If set, it replaces the default list:
	// 429 Too Many Requests and 5xx statuses except 501 Not Implemented.
	HTTPStatus []int `json:"httpStatus,omitempty" mapstructure:"httpStatus" yaml:"httpStatus,omitempty"`
	// How much should the reconnection time grow on subsequent attempts.
	// Must be >=1; 1 = constant interval. Defaults to 1.5.
	Multiplier *float64 `json:"multiplier,omitempty" jsonschema:"minimum=1" mapstructure:"multiplier" yaml:"multiplier,omitempty"`
	// For each retry delay, a random portion of the jitter will be added or subtracted to the delay.
	// For example: a jitter of 100 milliseconds will randomly add between -100 and 100 milliseconds to each retry delay.
	// Must not be negative. Cannot be set together with jitterFactor.
	Jitter *int64 `json:"jitter,omitempty" jsonschema:"minimum=0" mapstructure:"jitter" yaml:"jitter,omitempty"`
	// For each retry delay, a random portion of the delay multiplied by the jitterFactor will be added or subtracted to the delay.
	// For example: a retry delay of 100 milliseconds and a jitterFactor of .25 will result in a random retry delay between 75 and 125 milliseconds.
	// Must be in between 0 and 1. Cannot be set together with jitter.
	JitterFactor *float64 `json:"jitterFactor,omitempty" jsonschema:"minimum=0,maximum=1" mapstructure:"jitterFactor" yaml:"jitterFactor,omitempty"`
	// Also retry requests with non-idempotent methods, such as POST and PATCH.
	// By default, only requests with idempotent methods (GET, HEAD, OPTIONS, TRACE, PUT and DELETE)
	// or with an Idempotency-Key header are retried, because the server may have processed a failed request.
	RetryNonIdempotent bool `json:"retryNonIdempotent,omitempty" mapstructure:"retryNonIdempotent" yaml:"retryNonIdempotent,omitempty"`
}

// IsZero if the current instance is empty.
func (rs HTTPRetryConfig) IsZero() bool {
	return rs.MaxAttempts <= 0 &&
		rs.Delay == nil &&
		rs.MaxDelay == nil &&
		len(rs.HTTPStatus) == 0 &&
		rs.Multiplier == nil &&
		rs.Jitter == nil &&
		rs.JitterFactor == nil &&
		!rs.RetryNonIdempotent
}

// Equal checks if this instance equals the target.
func (rs HTTPRetryConfig) Equal(target HTTPRetryConfig) bool {
	return goutils.EqualComparablePtr(rs.Delay, target.Delay) &&
		goutils.EqualComparablePtr(rs.MaxDelay, target.MaxDelay) &&
		goutils.EqualComparablePtr(rs.Multiplier, target.Multiplier) &&
		goutils.EqualComparablePtr(rs.Jitter, target.Jitter) &&
		goutils.EqualComparablePtr(rs.JitterFactor, target.JitterFactor) &&
		goutils.EqualSliceSorted(rs.HTTPStatus, target.HTTPStatus) &&
		rs.MaxAttempts == target.MaxAttempts &&
		rs.RetryNonIdempotent == target.RetryNonIdempotent
}

// ToRetryPolicy validates and create the retry policy.
func (rs HTTPRetryConfig) ToRetryPolicy() ( //nolint:funlen
	retrypolicy.RetryPolicy[*http.Response], error,
) {
	var (
		errs       []error
		delay      int64 = 1000
		maxDelay   int64
		multiplier = 1.5
	)

	if rs.MaxAttempts == 0 {
		return nil, nil //nolint:nilnil
	}

	if rs.MaxAttempts < 0 {
		errs = append(errs, errRetryPolicyTimesPositive)
	}

	if rs.Delay != nil {
		if *rs.Delay <= 0 {
			errs = append(errs, errRetryPolicyDelayPositive)
		} else {
			delay = *rs.Delay
		}
	}

	if rs.MaxDelay != nil {
		if *rs.MaxDelay < 0 {
			errs = append(errs, errRetryPolicyMaxDelayNegative)
		} else {
			maxDelay = *rs.MaxDelay
		}
	}

	errs = append(errs, rs.validateJitter()...)

	if rs.Multiplier != nil {
		if *rs.Multiplier < 1 {
			errs = append(errs, errRetryPolicyInvalidMultiplier)
		} else {
			multiplier = *rs.Multiplier
		}
	}

	for _, status := range rs.HTTPStatus {
		if status < 400 || status >= 600 {
			errs = append(errs, errRetryPolicyInvalidHTTPStatus)

			break
		}
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	builder := retrypolicy.NewBuilder[*http.Response]().
		WithMaxAttempts(rs.MaxAttempts)

	if rs.Jitter != nil && *rs.Jitter != 0 {
		builder = builder.WithJitter(time.Duration(*rs.Jitter) * time.Millisecond)
	}

	if rs.JitterFactor != nil {
		builder = builder.WithJitterFactor(*rs.JitterFactor)
	}

	if maxDelay <= delay {
		builder = builder.WithDelay(time.Duration(delay) * time.Millisecond)
	} else {
		builder = builder.WithBackoffFactor(
			time.Duration(delay)*time.Millisecond,
			time.Duration(maxDelay)*time.Millisecond,
			multiplier,
		)
	}

	maxRetryAfter := defaultMaxRetryAfter
	if maxDelay > 0 {
		maxRetryAfter = time.Duration(maxDelay) * time.Millisecond
	}

	builder = builder.
		HandleIf(retryHandleFunc(rs.HTTPStatus)).
		AbortOnErrors(context.Canceled, context.DeadlineExceeded).
		// Stop retrying if the server asks to wait longer than the maximum delay,
		// instead of sending a request that the server will likely reject again.
		AbortIf(func(resp *http.Response, _ error) bool {
			delay, ok := getRetryAfter(resp)

			return ok && delay > maxRetryAfter
		}).
		WithDelayFunc(retryAfterDelayFunc)

	return builder.Build(), nil
}

// validateJitter checks the jitter settings. A delay that is jittered by more than itself
// becomes negative, and the retry is sent immediately.
func (rs HTTPRetryConfig) validateJitter() []error {
	var errs []error

	if rs.Jitter != nil && *rs.Jitter < 0 {
		errs = append(errs, errRetryPolicyJitterNegative)
	}

	if rs.JitterFactor != nil && (*rs.JitterFactor < 0 || *rs.JitterFactor > 1) {
		errs = append(errs, errRetryPolicyInvalidJitter)
	}

	// The jitter always wins over the jitter factor, so setting both is a mistake.
	if rs.Jitter != nil && *rs.Jitter != 0 && rs.JitterFactor != nil && *rs.JitterFactor != 0 {
		errs = append(errs, errRetryPolicyJitterConflict)
	}

	return errs
}

func retryHandleFunc(httpStatus []int) func(resp *http.Response, err error) bool {
	return func(resp *http.Response, err error) bool {
		// Handle errors
		if err != nil {
			errorMsg := err.Error()
			// Do not retry unsupported protocol scheme error
			// This will be a url.Error when using an http.Client, and an errorString when using a RoundTripper
			if strings.Contains(errorMsg, "unsupported protocol scheme") ||
				strings.Contains(errorMsg, "certificate is not trusted") ||
				stoppedAfterRedirects.MatchString(errorMsg) {
				return false
			}

			// Do not retry if the server certificate cannot be verified.
			if isCertificateVerificationError(err) {
				return false
			}
			// Retry on all other url errors
			return true
		}

		// Handle response
		if resp != nil {
			// The configured statuses replace the default ones.
			if len(httpStatus) > 0 {
				return slices.Contains(httpStatus, resp.StatusCode)
			}

			// Retry on 429
			if resp.StatusCode == http.StatusTooManyRequests {
				return true
			}
			// Retry on most 5xx responses
			if resp.StatusCode >= 500 && resp.StatusCode != http.StatusNotImplemented {
				return true
			}
		}

		return false
	}
}

// isCertificateVerificationError checks if the error occurs because the server certificate cannot be verified,
// such as an unknown authority, an expired certificate or a host name mismatch. Retrying does not fix these errors.
func isCertificateVerificationError(err error) bool {
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}

	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return true
	}

	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return true
	}

	_, ok := errors.AsType[x509.CertificateInvalidError](err)

	return ok
}

// retryAfterDelayFunc delays the next attempt according to the Retry-After header of the last response.
// It returns -1 to use the delay of the retry policy if the header is absent.
func retryAfterDelayFunc(exec failsafe.ExecutionAttempt[*http.Response]) time.Duration {
	delay, ok := getRetryAfter(exec.LastResult())
	if !ok {
		return -1
	}

	return delay
}

// getRetryAfter returns the delay in seconds of the Retry-After header from
// a 429 Too Many Requests or 503 Service Unavailable response.
func getRetryAfter(resp *http.Response) (time.Duration, bool) {
	if resp == nil ||
		(resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable) {
		return 0, false
	}

	header := resp.Header.Get("Retry-After")
	if header == "" {
		return 0, false
	}

	seconds, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil || seconds < 0 {
		return 0, false
	}

	return time.Duration(seconds) * time.Second, true
}
