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
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hasura/goenvconf"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/goutils"
	"github.com/relychan/goutils/httpheader"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// tokenRequestTimeout limits the time to fetch a token. Requests wait for the fetch,
// so a token server that never answers must not block them forever.
const tokenRequestTimeout = 30 * time.Second

// OAuth2Credential represent the client of the OAuth2 client credentials.
type OAuth2Credential struct {
	oauth2Config *clientcredentials.Config
	location     *authscheme.TokenLocation
	tokenCache   *tokenCache
	// httpClient sends the token requests. If nil, http.DefaultClient is used.
	httpClient *http.Client
}

// tokenCache keeps the last token so that it is fetched again only when it expires.
type tokenCache struct {
	lock  sync.RWMutex
	token *oauth2.Token
	// fetching allows a single token request at a time. Unlike a mutex, waiting for it
	// stops when the context of the waiting request ends.
	fetching chan struct{}
}

func newTokenCache() *tokenCache {
	return &tokenCache{
		fetching: make(chan struct{}, 1),
	}
}

// get returns the cached token if it is still valid.
func (tc *tokenCache) get() *oauth2.Token {
	tc.lock.RLock()
	defer tc.lock.RUnlock()

	if tc.token.Valid() {
		return tc.token
	}

	return nil
}

func (tc *tokenCache) set(token *oauth2.Token) {
	tc.lock.Lock()
	defer tc.lock.Unlock()

	tc.token = token
}

// invalidate removes the cached token if it is the rejected one.
// A newer token, fetched after the rejected request was sent, is kept.
func (tc *tokenCache) invalidate(isRejected func(token *oauth2.Token) bool) {
	tc.lock.Lock()
	defer tc.lock.Unlock()

	if tc.token != nil && isRejected(tc.token) {
		tc.token = nil
	}
}

var (
	_ authscheme.HTTPClientAuthenticator = (*OAuth2Credential)(nil)
	_ authscheme.CredentialInvalidator   = (*OAuth2Credential)(nil)
)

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
		tokenCache:   newTokenCache(),
		httpClient:   options.HTTPClient,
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

// InvalidateCredential removes the cached token if the request was sent with it,
// so that the next request fetches a new token.
func (oc *OAuth2Credential) InvalidateCredential(req *http.Request) {
	if oc.tokenCache == nil || oc.location == nil || req == nil {
		return
	}

	value := oc.location.GetValue(req)
	if value == "" {
		return
	}

	oc.tokenCache.invalidate(func(token *oauth2.Token) bool {
		return token.AccessToken != "" &&
			(value == token.AccessToken || strings.HasSuffix(value, " "+token.AccessToken))
	})
}

// Close terminates internal processes before destroyed.
func (*OAuth2Credential) Close() error {
	return nil
}

// getToken returns the cached token, or fetches a new one from the token URL if it is expired.
// Concurrent requests wait for a single fetch instead of each requesting a new token.
func (oc *OAuth2Credential) getToken(req *http.Request) (*oauth2.Token, error) {
	ctx := req.Context()

	cache := oc.tokenCache
	if cache == nil {
		return oc.fetchToken(ctx)
	}

	token := cache.get()
	if token != nil {
		return token, nil
	}

	select {
	case cache.fetching <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("failed to wait for the OAuth2 token: %w", context.Cause(ctx))
	}

	defer func() {
		<-cache.fetching
	}()

	// Another request may have fetched the token while this one was waiting.
	token = cache.get()
	if token != nil {
		return token, nil
	}

	token, err := oc.fetchToken(ctx)
	if err != nil {
		return nil, err
	}

	cache.set(token)

	return token, nil
}

// fetchToken requests a new token from the token URL with the HTTP client of the authenticator.
func (oc *OAuth2Credential) fetchToken(ctx context.Context) (*oauth2.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenRequestTimeout)
	defer cancel()

	if oc.httpClient != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, oc.httpClient)
	}

	return oc.oauth2Config.Token(ctx)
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
