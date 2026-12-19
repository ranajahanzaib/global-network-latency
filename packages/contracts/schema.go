// Package contracts validates JSON against the shared contract definitions.
package contracts

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema.json
var schemaBytes []byte

//go:embed endpoints.json
var endpointBytes []byte

var endpoints = func() map[string]string {
	var result map[string]string
	if err := json.Unmarshal(endpointBytes, &result); err != nil {
		panic(err)
	}
	return result
}()

// ResponseContract returns the shared response definition for an API route.
func ResponseContract(path string, status int) string {
	if status >= 400 {
		return "ApiError"
	}
	if path == "/health" {
		return "ApiHealth"
	}
	if !strings.HasPrefix(path, "/api/v1/") {
		return ""
	}
	route := strings.TrimPrefix(path, "/api/v1/")
	if name := endpoints[route]; name != "" {
		return name
	}
	parts := strings.Split(route, "/")
	for pattern, name := range endpoints {
		template := strings.Split(pattern, "/")
		if len(template) != len(parts) {
			continue
		}
		matches := true
		for i, segment := range template {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				if parts[i] == "" || len(parts[i]) > 512 {
					matches = false
					break
				}
			} else if segment != parts[i] {
				matches = false
				break
			}
		}
		if matches {
			return name
		}
	}
	return ""
}

var (
	mu       sync.Mutex
	compiler *jsonschema.Compiler
	compiled = make(map[string]*jsonschema.Schema)
)

// Validate checks a serialized payload against a named definition.
func Validate(name string, payload []byte) error {
	mu.Lock()
	if compiler == nil {
		resource, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaBytes))
		if err != nil {
			mu.Unlock()
			return err
		}
		c := jsonschema.NewCompiler()
		c.AssertFormat()
		if err := c.AddResource("urn:observatory:contracts:v1", resource); err != nil {
			mu.Unlock()
			return err
		}
		compiler = c
	}
	schema, ok := compiled[name]
	if !ok {
		var err error
		schema, err = compiler.Compile("urn:observatory:contracts:v1#/definitions/" + name)
		if err != nil {
			mu.Unlock()
			return fmt.Errorf("unknown or invalid contract %q: %w", name, err)
		}
		compiled[name] = schema
	}
	mu.Unlock()
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(payload))
	if err != nil {
		return err
	}
	return schema.Validate(value)
}
