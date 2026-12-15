package apicontract

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"testing"
)

func TestLoadLocalOnly(t *testing.T) {
	const base = "openapi: '3.0.3'\ninfo: {title: Test, version: '1'}"
	const index = "/resource: {$ref: './test.yml'}"
	const operation = "get:\n  operationId: find\n  responses:\n    '200':\n      description: Value\n      content:\n        application/json:\n          schema: {$ref: '%s'}"
	for _, tc := range []struct {
		name, root, index, ref string
		valid                  bool
	}{
		{"nested local schema", base, index, "../schemas/object.json", true},
		{"invalid document", "[]", index, "", false},
		{"empty document", "null", index, "", false},
		{"empty paths", base, "", "", false},
		{"missing ref", base, "/resource: {}", "", false},
		{"outside resource tree", base, "/resource: {$ref: '../test.yml'}", "", false},
		{"absolute URL", base, index, "https://example.invalid/data.json", false},
		{"unrelated local path", base, index, "../private.yml", false},
		{"arbitrary extension", base, index, "../schemas/.env", false},
		{"missing schema", base, index, "../schemas/missing.json", false},
		{"malformed schema", base, index, "../schemas/malformed.json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"api.yml": tc.root, "resources/_index.yml": tc.index, "resources/test.yml": fmt.Sprintf(operation, tc.ref), "schemas/object.json": `{"type":"object"}`, "schemas/malformed.json": `{"type":"typo"}`}
			doc, err := Load(t.Context(), func(name string) ([]byte, error) {
				if name == "schemas/missing.json" {
					return nil, fs.ErrNotExist
				}
				s, ok := files[name]
				if !ok {
					t.Fatalf("out-of-scope read of %q", name)
				}
				return []byte(s), nil
			})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t got %v", tc.valid, err)
			}
			if tc.valid {
				data, err := doc.MarshalJSON()
				if err != nil || !strings.Contains(string(data), "find") || strings.Contains(string(data), "object.json#") || strings.Contains(string(data), "../schemas/") {
					t.Fatalf("not bundled: %s (%v)", data, err)
				}
			}
		})
	}
}

func TestLocalReferences(t *testing.T) {
	for _, s := range []string{"https://example.invalid/schemas/ok.json", "//host/resources/ok.yml", "../outside.yml", "/schemas/absolute.yml", "schemas/../ok.yml", "schemas/ok.yml?query=true", "file:schemas/object.json", `schemas/bad\name.json`, "schemas/escape%3A.json", "readme.md", "resources/config.txt"} {
		u, err := url.Parse(s)
		if err == nil && local(u) {
			t.Errorf("accepted %q", s)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Load(ctx, func(name string) ([]byte, error) {
		if name == "api.yml" {
			return []byte("openapi: '3.0.3'\ninfo: {title: Test, version: '1'}"), nil
		}
		if name == "resources/_index.yml" {
			return []byte("/test: {$ref: './test.yml'}"), nil
		}
		return nil, errors.New("read after cancellation")
	})
	if err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("got %v", err)
	}
}
