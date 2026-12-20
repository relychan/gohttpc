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
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/relychan/gohttpc/authc/authscheme"
)

// invalidatingAuthenticator counts the invalidated credentials.
type invalidatingAuthenticator struct {
	invalidations atomic.Int32
}

func (*invalidatingAuthenticator) Authenticate(req *http.Request, _ ...authscheme.AuthenticateOption) error {
	req.Header.Set("Authorization", "Bearer cached")

	return nil
}

func (*invalidatingAuthenticator) Close() error {
	return nil
}

func (a *invalidatingAuthenticator) InvalidateCredential(*http.Request) {
	a.invalidations.Add(1)
}

func TestHost_Do_InvalidatesRejectedCredential(t *testing.T) {
	testCases := []struct {
		name                  string
		status                int
		expectedInvalidations int32
	}{
		{name: "401 invalidates the credential", status: http.StatusUnauthorized, expectedInvalidations: 1},
		{name: "403 keeps the credential", status: http.StatusForbidden, expectedInvalidations: 0},
		{name: "200 keeps the credential", status: http.StatusOK, expectedInvalidations: 0},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			host, err := NewHost(server.Client(), server.URL)
			if err != nil {
				t.Fatal(err)
			}

			authenticator := &invalidatingAuthenticator{}
			host.SetAuthenticator(authenticator)

			req, err := host.NewRequest(t.Context(), http.MethodGet, "/", nil)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := host.Do(req)
			if err != nil {
				t.Fatal(err)
			}

			_ = resp.Body.Close()

			if got := authenticator.invalidations.Load(); got != tc.expectedInvalidations {
				t.Errorf("expected %d invalidations, got %d", tc.expectedInvalidations, got)
			}
		})
	}
}
