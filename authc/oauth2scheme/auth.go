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

// Package oauth2scheme implements authentication interfaces for OAuth2 security scheme.
package oauth2scheme

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/goutils"
	"github.com/relychan/goutils/httpheader"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// OAuth2Credential represent the client of the OAuth2 client credentials.
type OAuth2Credential struct {
	oauth2Config *clientcredentials.Config
	location     *authscheme.TokenLocation
	tokenCache   *tokenCache
}

// tokenCache keeps the last token so that it is fetched again only when it expires.
type tokenCache struct {
	lock  sync.Mutex
	token *oauth2.Token
}

var _ authscheme.HTTPClientAuthenticator = (*OAuth2Credential)(nil)

// NewOAuth2Credential creates an OAuth2 client from the security scheme.
func NewOAuth2Credential(
	config *OAuth2Config,
	options *authscheme.HTTPClientAuthenticatorOptions,
) (*OAuth2Credential, error) {
	if config == nil {
		return nil, authscheme.ErrAuthConfigRequired
	}

	var location *authscheme.TokenLocation

	if config.TokenLocation == nil {
		location = &authscheme.TokenLocation{
			In:   authscheme.InHeader,
			Name: httpheader.Authorization,
		}
	} else {
		tokenLocation, err := authscheme.ValidateTokenLocation(*config.TokenLocation)
		if err != nil {
			return nil, err
		}

		location = &tokenLocation
	}

	if options == nil {
		options = authscheme.NewHTTPClientAuthenticatorOptions()
	}

	oauth2Config, err := newClientCredentialsConfig(config, options)
	if err != nil {
		return nil, err
	}

	client := &OAuth2Credential{
		location:     location,
		oauth2Config: oauth2Config,
		tokenCache:   &tokenCache{},
	}

	return client, nil
}

// Authenticate the credential into the incoming request.
func (oc *OAuth2Credential) Authenticate(
	req *http.Request,
	options ...authscheme.AuthenticateOption,
) error {
	oauth2Config := oc.oauth2Config
	if oauth2Config == nil {
		return authscheme.ErrAuthCredentialEmpty
	}

	token, err := oc.getToken(req)
	if err != nil {
		return err
	}

	// Copy the location so that concurrent requests do not modify the shared value.
	location := *oc.location

	// The token type is an Authorization scheme. It does not belong in query or cookie values.
	if location.Scheme == "" && location.In == authscheme.InHeader {
		location.Scheme = strings.ToLower(token.Type())
	}

	_, err = location.InjectRequest(req, token.AccessToken, false)

	return err
}

// Equal checks if the target value is equal.
func (oc OAuth2Credential) Equal(target OAuth2Credential) bool {
	return goutils.EqualPtr(oc.location, target.location) &&
		EqualClientCredentialsConfig(oc.oauth2Config, target.oauth2Config)
}

// Close terminates internal processes before destroyed.
func (*OAuth2Credential) Close() error {
	return nil
}

// getToken returns the cached token, or fetches a new one from the token URL if it is expired.
// Concurrent requests wait for a single fetch instead of each requesting a new token.
func (oc *OAuth2Credential) getToken(req *http.Request) (*oauth2.Token, error) {
	cache := oc.tokenCache
	if cache == nil {
		return oc.oauth2Config.Token(req.Context())
	}

	cache.lock.Lock()
	defer cache.lock.Unlock()

	if cache.token.Valid() {
		return cache.token, nil
	}

	token, err := oc.oauth2Config.Token(req.Context())
	if err != nil {
		return nil, err
	}

	cache.token = token

	return token, nil
}

// EqualClientCredentialsConfig checks if both client credentials configs are equal.
func EqualClientCredentialsConfig(a, b *clientcredentials.Config) bool {
	if a == nil && b == nil {
		return true
	}

	if a == nil || b == nil {
		return false
	}

	isEqual := a.AuthStyle == b.AuthStyle &&
		a.ClientID == b.ClientID &&
		a.ClientSecret == b.ClientSecret &&
		a.TokenURL == b.TokenURL &&
		len(a.EndpointParams) == len(b.EndpointParams) &&
		goutils.EqualSliceSorted(a.Scopes, b.Scopes)

	if !isEqual {
		return false
	}

	if len(a.EndpointParams) == 0 {
		return true
	}

	for key, values := range a.EndpointParams {
		targetValues := b.EndpointParams[key]
		if !goutils.EqualSliceSorted(values, targetValues) {
			return false
		}
	}

	return true
}

func newClientCredentialsConfig(
	config *OAuth2Config,
	options *authscheme.HTTPClientAuthenticatorOptions,
) (*clientcredentials.Config, error) {
	getter := options.GetEnvFunc()
	flow := config.Flows.ClientCredentials

	// Check the required fields first. They are pointers and must not be dereferenced if nil.
	err := flow.Validate()
	if err != nil {
		return nil, err
	}

	rawTokenURL, err := flow.TokenURL.GetCustom(getter)
	if err != nil {
		return nil, fmt.Errorf("tokenUrl: %w", err)
	}

	tokenURL, err := goutils.ParseAbsoluteURL(rawTokenURL)
	if err != nil {
		return nil, fmt.Errorf("tokenUrl: %w", err)
	}

	clientID, err := flow.ClientID.GetCustom(getter)
	if err != nil {
		return nil, fmt.Errorf("clientId: %w", err)
	}

	clientSecret, err := flow.ClientSecret.GetCustom(getter)
	if err != nil {
		return nil, fmt.Errorf("clientSecret: %w", err)
	}

	endpointParams := url.Values{}

	for key, envValue := range flow.EndpointParams {
		value, err := envValue.GetCustom(getter)
		if err != nil && !errors.Is(err, goenvconf.ErrEnvironmentVariableValueRequired) {
			return nil, fmt.Errorf("endpointParams[%s]: %w", key, err)
		}

		if value != "" {
			endpointParams.Set(key, value)
		}
	}

	return &clientcredentials.Config{
		ClientID:       clientID,
		ClientSecret:   clientSecret,
		Scopes:         flow.Scopes,
		TokenURL:       tokenURL.String(),
		EndpointParams: endpointParams,
	}, nil
}
