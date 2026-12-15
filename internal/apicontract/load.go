// Package apicontract assembles the OpenAPI definition from a project's
// local YAML resources. The same code runs at service startup and in Hatch.
package apicontract

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

// Load reads paths relative to api/. No reference is resolved over the
// network, from an absolute path or from outside the schema/resource trees.
func Load(ctx context.Context, read func(string) ([]byte, error)) (*openapi3.T, error) {
	var doc map[string]any
	if err := loadYAML(read, "api.yml", &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("api/api.yml must contain an OpenAPI document")
	}
	var paths map[string]map[string]string
	if err := loadYAML(read, "resources/_index.yml", &paths); err != nil {
		return nil, err
	}
	if paths == nil {
		return nil, errors.New("missing OpenAPI paths, run hatch api regenerate-indexes")
	}
	for path, entry := range paths {
		if entry["$ref"] == "" {
			return nil, fmt.Errorf("OpenAPI path %q has no local reference", path)
		}
		target := "resources/" + strings.TrimPrefix(entry["$ref"], "./")
		if !fs.ValidPath(target) {
			return nil, fmt.Errorf("invalid local reference for %q", path)
		}
		entry["$ref"] = target
	}
	doc["paths"] = paths
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	loader.Context = ctx
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = func(_ *openapi3.Loader, location *url.URL) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !local(location) {
			return nil, errors.New("OpenAPI references must be local files under api/resources or api/schemas")
		}
		return read(location.Path)
	}
	spec, err := loader.LoadFromDataWithPath(data, &url.URL{Path: "api.yml"})
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI: %w", err)
	}
	spec.InternalizeRefs(ctx, nil)
	if err = spec.Validate(ctx); err != nil {
		return nil, fmt.Errorf("validate OpenAPI: %w", err)
	}
	return spec, nil
}

func local(location *url.URL) bool {
	if location == nil || location.Scheme != "" || location.Host != "" || location.User != nil || location.RawQuery != "" || location.Opaque != "" {
		return false
	}
	name := location.Path
	if strings.ContainsAny(name, "\\:") || !fs.ValidPath(name) {
		return false
	}
	if name == "api.yml" {
		return true
	}
	return (strings.HasPrefix(name, "resources/") || strings.HasPrefix(name, "schemas/")) &&
		(strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".json"))
}

func loadYAML(read func(string) ([]byte, error), name string, dst any) error {
	data, err := read(name)
	if err != nil {
		return fmt.Errorf("read api/%s: %w", name, err)
	}
	if err = yaml.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode api/%s: %w", name, err)
	}
	return nil
}
