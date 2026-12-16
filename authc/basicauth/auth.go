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

// Package basicauth implements authentication interfaces for the basic security scheme.
package basicauth

import (
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/relychan/gohttpc/authc/authscheme"
)

// BasicCredential represents the basic authentication credential.
type BasicCredential struct {
	header   string
	username string
	password string
}

var _ authscheme.HTTPClientAuthenticator = (*BasicCredential)(nil)

// NewBasicCredential creates a new BasicCredential instance.
func NewBasicCredential(
	config *BasicAuthConfig,
	options *authscheme.HTTPClientAuthenticatorOptions,
) (*BasicCredential, error) {
	if config == nil {
		return nil, authscheme.ErrAuthConfigRequired
	}

	if options == nil {
		options = authscheme.NewHTTPClientAuthenticatorOptions()
	}

	getEnv := options.GetEnvFunc()

	result := &BasicCredential{
		header: config.Header,
	}

	if config.Username != nil {
		user, err := config.Username.GetCustom(getEnv)
		if err != nil {
			return nil, fmt.Errorf("failed to load basic credential. Invalid username: %w", err)
		}

		result.username = user
	}

	if config.Password != nil {
		password, err := config.Password.GetCustom(getEnv)
		if err != nil {
			return nil, fmt.Errorf("failed to load basic credential. Invalid password: %w", err)
		}

		result.password = password
	}

	if result.username == "" && result.password == "" {
		return nil, authscheme.ErrAuthCredentialEmpty
	}

	return result, nil
}

// Authenticate the credential into the incoming request.
func (bc *BasicCredential) Authenticate(
	req *http.Request,
	options ...authscheme.AuthenticateOption,
) error {
	return bc.inject(req, bc.username, bc.password)
}

// Equal checks if the target value is equal.
func (bc BasicCredential) Equal(target BasicCredential) bool {
	return bc.header == target.header &&
		bc.username == target.username &&
		bc.password == target.password
}

// Close terminates internal processes before destroyed.
func (*BasicCredential) Close() error {
	return nil
}

func (bc *BasicCredential) inject(req *http.Request, user, password string) error {
	if bc.header != "" {
		// Encode the same way as [http.Request.SetBasicAuth] (RFC 7617), without URL escaping.
		b64Value := base64.StdEncoding.EncodeToString([]byte(user + ":" + password))
		req.Header.Set(bc.header, "Basic "+b64Value)
	} else {
		req.SetBasicAuth(user, password)
	}

	return nil
}
