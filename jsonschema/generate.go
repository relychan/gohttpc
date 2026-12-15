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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/invopop/jsonschema"
	"github.com/relychan/gohttpc/authc/authscheme"
	"github.com/relychan/gohttpc/authc/basicauth"
	"github.com/relychan/gohttpc/authc/httpauth"
	"github.com/relychan/gohttpc/authc/oauth2scheme"
	"github.com/relychan/gohttpc/httpconfig"
	"github.com/relychan/gohttpc/loadbalancer"
)

func main() {
	err := jsonSchemaConfiguration()
	if err != nil {
		panic(fmt.Errorf("failed to write jsonschema for HTTPClientConfig: %w", err))
	}
}

func jsonSchemaConfiguration() error { //nolint:funlen
	r := new(jsonschema.Reflector)

	err := r.AddGoComments(
		"github.com/relychan/gohttpc/httpconfig",
		"httpconfig",
		jsonschema.WithFullComment(),
	)
	if err != nil {
		return err
	}

	err = r.AddGoComments("github.com/relychan/gohttpc", "../", jsonschema.WithFullComment())
	if err != nil {
		return err
	}

	reflectSchema := r.Reflect(httpconfig.HTTPClientConfig{})

	for _, externalType := range []any{
		basicauth.BasicAuthConfig{},
		httpauth.HTTPAuthConfig{},
		authscheme.TokenLocation{},
		oauth2scheme.OAuth2Config{},
		loadbalancer.HTTPHealthCheckConfig{},
	} {
		externalSchema := r.Reflect(externalType)

		for key, def := range externalSchema.Definitions {
			if _, ok := reflectSchema.Definitions[key]; !ok {
				reflectSchema.Definitions[key] = def
			}
		}
	}

	// goenvconf types have no jsonschema struct tags since v0.8.0.
	// Their definitions are published in a separate schema file, which replaces the reflected ones.
	envSchema, err := fetchGoEnvConfSchema()
	if err != nil {
		return err
	}

	maps.Copy(reflectSchema.Definitions, envSchema.Definitions)

	// custom schema types
	reflectSchema.Definitions["Duration"] = &jsonschema.Schema{
		Type:        "string",
		Description: "Duration string",
		Pattern:     "^((([0-9]+h)?([0-9]+m)?([0-9]+s))|(([0-9]+h)?([0-9]+m))|([0-9]+h))$",
	}
	reflectSchema.Definitions["HTTPClientAuthConfig"] = &jsonschema.Schema{
		Description: "Define authentication configurations",
		OneOf: []*jsonschema.Schema{
			{
				Description: "Configuration for the basic authentication",
				Ref:         "#/$defs/BasicAuthConfig",
			},
			{
				Description: "Configuration for the http and API Key authentication",
				Ref:         "#/$defs/HTTPAuthConfig",
			},
			{
				Description: "Configuration for the OAuth2 authentication",
				Ref:         "#/$defs/OAuth2Config",
			},
		},
	}

	schemaBytes, err := json.MarshalIndent(reflectSchema, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile( //nolint:gosec
		filepath.Join("jsonschema", "gohttpc.schema.json"),
		schemaBytes,
		0o644,
	)
}

var (
	errDownloadGoEnvConfSchema   = errors.New("failed to download goenvconf schema")
	errEmptyGoEnvConfDefinitions = errors.New("goenvconf schema has no definitions")
)

const goEnvConfSchemaURL = "https://raw.githubusercontent.com/hasura/goenvconf/refs/heads/main/jsonschema/goenvconf.schema.json"

// fetchGoEnvConfSchema downloads the JSON schema of goenvconf types.
func fetchGoEnvConfSchema() (*jsonschema.Schema, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, goEnvConfSchemaURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDownloadGoEnvConfSchema, err)
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", errDownloadGoEnvConfSchema, resp.Status)
	}

	var result jsonschema.Schema

	err = json.NewDecoder(resp.Body).Decode(&result)
	if err != nil {
		return nil, fmt.Errorf("failed to decode goenvconf schema: %w", err)
	}

	if len(result.Definitions) == 0 {
		return nil, fmt.Errorf("%w: %s", errEmptyGoEnvConfDefinitions, goEnvConfSchemaURL)
	}

	return &result, nil
}
