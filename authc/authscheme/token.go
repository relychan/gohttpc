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

package authscheme

import (
	"net/http"
	"strings"
)

// TokenLocation contains the configuration for the location of the access token.
type TokenLocation struct {
	// Location where the api key is in.
	In AuthLocation `json:"in" jsonschema:"type=string,enum=header,enum=query,enum=cookie,default=header" yaml:"in"`
	// Name of the field to validate, for example, Authorization header.
	Name string `json:"name" yaml:"name" jsonschema:"default=Authorization"`
	// The name of the HTTP Authentication scheme to be used in the Authorization header as defined in RFC7235.
	// The values used SHOULD be registered in the IANA Authentication Scheme registry. https://www.iana.org/assignments/http-authschemes/http-authschemes.xhtml
	// The value is case-insensitive, as defined in RFC7235.
	Scheme string `json:"scheme,omitempty" yaml:"scheme,omitempty"`
}

// IsZero if the current instance is empty.
func (tl TokenLocation) IsZero() bool {
	return tl.In == 0 && tl.Name == "" && tl.Scheme == ""
}

// Equal checks if the target value is equal.
func (tl TokenLocation) Equal(target TokenLocation) bool {
	return tl.In == target.In &&
		tl.Name == target.Name &&
		tl.Scheme == target.Scheme
}

// Validate if the current instance is valid.
func (tl TokenLocation) Validate() error {
	if !tl.In.IsValid() {
		return ErrInvalidAuthLocation
	}

	name := strings.TrimSpace(tl.Name)
	if name == "" {
		return ErrLocationNameRequired
	}

	return nil
}

// ValidateTokenLocation validates the token location.
func ValidateTokenLocation(tokenLocation TokenLocation) (TokenLocation, error) {
	err := tokenLocation.Validate()
	if err != nil {
		return tokenLocation, err
	}

	return TokenLocation{
		In:     tokenLocation.In,
		Name:   strings.TrimSpace(tokenLocation.Name),
		Scheme: strings.TrimSpace(tokenLocation.Scheme),
	}, nil
}

// InjectRequest injects the authentication token value into the request.
// If replace is false and the request already has a value at the location, the existing value is kept.
// Returns true if the request has the credential at the location after the call.
func (tl TokenLocation) InjectRequest(
	req *http.Request,
	value string,
	replace bool,
) (bool, error) {
	if !tl.In.IsValid() {
		return false, nil
	}

	if !replace && tl.GetValue(req) != "" {
		return true, nil
	}

	if value == "" {
		return false, nil
	}

	value = tl.addTokenSchemeToValue(value)

	switch tl.In {
	case InHeader:
		req.Header.Set(tl.Name, value)
	case InQuery:
		q := req.URL.Query()
		q.Set(tl.Name, value)

		req.URL.RawQuery = q.Encode()
	case InCookie:
		if replace {
			removeCookie(req, tl.Name)
		}

		// Cookie attributes only apply to Set-Cookie responses. A request sends only the name and value.
		req.AddCookie(&http.Cookie{Name: tl.Name, Value: value}) //nolint:gosec
	}

	return true, nil
}

// GetValue returns the value of the request at the location, including the scheme if any.
// Returns an empty string if the request has no value there.
func (tl TokenLocation) GetValue(req *http.Request) string {
	switch tl.In {
	case InHeader:
		return req.Header.Get(tl.Name)
	case InQuery:
		return req.URL.Query().Get(tl.Name)
	case InCookie:
		cookie, err := req.Cookie(tl.Name)
		if err != nil {
			return ""
		}

		return cookie.Value
	default:
		return ""
	}
}

func (tl TokenLocation) addTokenSchemeToValue(value string) string {
	switch tl.Scheme {
	case "bearer":
		return "Bearer " + value
	case "basic":
		return "Basic " + value
	case "":
		return value
	default:
		return tl.Scheme + " " + value
	}
}

// removeCookie removes all cookies with the given name from the request.
func removeCookie(req *http.Request, name string) {
	cookies := req.Cookies()

	req.Header.Del("Cookie")

	for _, cookie := range cookies {
		if cookie.Name != name {
			req.AddCookie(cookie)
		}
	}
}
