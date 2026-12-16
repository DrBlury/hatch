// Copy this file into a generated service's api folder. Add synthetic POST
// bodies under api/testdata/requests/accept and api/testdata/requests/reject.
// Run go test -count=1 -v ./api from the service root.
package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/drblury/apiweaver/responder"
	"github.com/drblury/apiweaver/router"
	"github.com/getkin/kin-openapi/openapi3"
)

// TestClientRequests checks the service's embedded OpenAPI document using
// APIWeaver in memory. The stub signals that validation reached the handler.
// No application handler, broker, token from disk or listening port is used.
func TestClientRequests(t *testing.T) {
	spec, err := Spec()
	if err != nil {
		t.Fatal(err)
	}
	var posts []string
	for route, item := range spec.Paths.Map() {
		op := item.Post
		if strings.ContainsAny(route, "{}") || op == nil || op.RequestBody == nil || op.RequestBody.Value == nil {
			continue
		}
		if op.RequestBody.Value.Content.Get("application/json") != nil {
			posts = append(posts, route)
		}
	}
	slices.Sort(posts)
	if len(posts) == 0 {
		t.Fatal("No fixed POST path with a JSON body. Check the service's OpenAPI document.")
	}

	checks := clientChecks{doc: spec, posts: posts, limit: clientRequestLimit(t)}
	root := filepath.Join("testdata", "requests")
	for _, dir := range []string{"testdata", root} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			t.Fatal("Start by saving a request your app accepts in api/testdata/requests/accept as a .json file.")
		}
	}
	// One set of cases needs no extra directory. Multiple endpoints can each
	// have a named folder with its own path.txt and request bodies.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var suites []string
	for _, entry := range entries {
		if _, group := clientRequestStatus(entry.Name()); group || entry.Name() == "path.txt" {
			checks.run(t, root)
			return
		}
		if entry.Name() == ".DS_Store" {
			continue
		}
		if !entry.IsDir() {
			t.Fatal("Put the .json files inside accept or reject under api/testdata/requests.")
		}
		suites = append(suites, entry.Name())
	}
	if len(suites) == 0 {
		t.Fatal("Save a .json body in api/testdata/requests/accept to start.")
	}
	for _, name := range suites {
		t.Run(name, func(t *testing.T) { checks.run(t, filepath.Join(root, name)) })
	}
}

type clientChecks struct {
	doc   *openapi3.T
	posts []string
	limit int64
}

func (c clientChecks) run(t *testing.T, dir string) {
	route := clientRequestPath(t, dir, c.posts)
	t.Logf("POST %s · %d bytes maximum", route, c.limit)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	hasControl := false
	for _, group := range entries {
		if group.Name() == "path.txt" || group.Name() == ".DS_Store" {
			continue
		}
		status, ok := clientRequestStatus(group.Name())
		if !ok || !group.IsDir() {
			t.Fatalf("Unexpected entry in %s. Use accept, reject or too-large folders and an optional path.txt.", dir)
		}
		folder := filepath.Join(dir, group.Name())
		files, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range files {
			if f.Name() == ".DS_Store" {
				continue
			}
			if !strings.EqualFold(filepath.Ext(f.Name()), ".json") || !f.Type().IsRegular() {
				t.Fatalf("Keep only regular .json files in %s.", folder)
			}
			found = true
			if status == http.StatusNoContent {
				hasControl = true
			}
			t.Run(group.Name()+"/"+f.Name(), func(t *testing.T) {
				c.body(t, route, filepath.Join(folder, f.Name()), status)
			})
		}
		if !found {
			t.Fatalf("Add a .json file to %s or remove the empty folder.", folder)
		}
	}
	if !hasControl {
		t.Fatal("Add a request your app accepts to the accept folder. A service that rejects everything must fail this test.")
	}
}

func clientRequestStatus(group string) (int, bool) {
	switch group {
	case "accept":
		return http.StatusNoContent, true
	case "reject":
		return http.StatusBadRequest, true
	case "too-large":
		return http.StatusRequestEntityTooLarge, true
	}
	return 0, false
}

func clientRequestPath(t *testing.T, dir string, posts []string) string {
	t.Helper()
	name := filepath.Join(dir, "path.txt")
	info, err := os.Lstat(name)
	if os.IsNotExist(err) && len(posts) == 1 {
		return posts[0]
	}
	if err == nil && info.Mode().IsRegular() && info.Size() <= 4096 {
		body, err := os.ReadFile(name)
		if err == nil {
			route := strings.TrimSpace(string(body))
			if slices.Contains(posts, route) {
				return route
			}
		}
	}
	t.Fatalf("Set %s to the exact POST path your client uses. Available paths: %s", name, strings.Join(posts, ", "))
	return ""
}

// Read the shared limit committed with the project. Local overrides must not
// change what the team tests or require anyone to share a private .env.
func clientRequestLimit(t *testing.T) int64 {
	t.Helper()
	name := filepath.Join("..", ".env.example")
	if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() {
		t.Fatal("Expected a regular .env.example in the service root.")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var limit int64
	for line := range strings.SplitSeq(string(data), "\n") {
		if raw, ok := strings.CutPrefix(strings.TrimSpace(line), "APP_SERVER_BODY_LIMIT="); ok {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 1 || n > 64<<20 || limit != 0 {
				t.Fatal("Set APP_SERVER_BODY_LIMIT once in .env.example to a byte count from 1 to 67108864.")
			}
			limit = n
		}
	}
	if limit == 0 {
		t.Fatal("Missing APP_SERVER_BODY_LIMIT in .env.example. Check the limit in the project settings.")
	}
	return limit
}

func (c clientChecks) body(t *testing.T, route, name string, want int) {
	t.Helper()
	body, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	info, err := body.Stat()
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("Expected a regular .json file.")
	}
	// A responder belongs to one case. Extract only a documented field and
	// rule from the error, never its original message or JSON value.
	const token = "test-only"
	hint := ""
	quiet := slog.New(slog.DiscardHandler)
	report := func(_ context.Context, status int, err error) {
		if status == http.StatusBadRequest {
			shape := c.doc.Paths.Value(route).Post.RequestBody.Value.Content.Get("application/json").Schema
			hint = clientRequestHint(shape, err)
		}
	}
	res := responder.NewResponder(responder.WithLogger(quiet), responder.WithErrorReporter(report))
	h, err := router.TryNew(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), router.WithSwagger(c.doc), router.WithLogger(quiet), router.WithResponder(res),
		router.WithBearerToken(token), router.WithBodyLimit(c.limit))
	if err != nil {
		t.Fatal(err)
	}

	var in io.Reader = body
	if info.Size() == 0 {
		in = nil
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", in)
	r.URL.Path = route
	r.RequestURI = r.URL.RequestURI()
	r.ContentLength = info.Size()
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	if response.Code != want {
		switch response.Code {
		case http.StatusNoContent:
			hint = "Try the same body under Check a JSON body in Hatch. Choose My app rejects this to review the missing rule."
		case http.StatusRequestEntityTooLarge:
			hint = "This file has " + strconv.FormatInt(info.Size(), 10) + " bytes. Check APP_SERVER_BODY_LIMIT in .env.example."
		}
		t.Errorf("Expected %s. Got %s. %s", clientOutcome(want), clientOutcome(response.Code), hint)
	}
}

func clientOutcome(code int) string {
	switch code {
	case http.StatusNoContent:
		return "accepted by the contract"
	case http.StatusBadRequest:
		return "rejected by the contract (400)"
	case http.StatusRequestEntityTooLarge:
		return "over the body limit (413)"
	default:
		return "unexpected HTTP " + strconv.Itoa(code)
	}
}

func clientRequestHint(schema *openapi3.SchemaRef, err error) string {
	var field *openapi3.SchemaError
	if !errors.As(err, &field) {
		return "Check for missing data, duplicate keys or text after the JSON body."
	}
	// A JSON pointer can contain user input. Only follow keys defined by
	// this operation and write [] for list indices, as in Hatch's editor.
	path := ""
	for _, part := range field.JSONPointer() {
		if schema == nil || schema.Value == nil {
			break
		}
		if schema.Value.Items != nil {
			path += "[]"
			schema = schema.Value.Items
			continue
		}
		next := schema.Value.Properties[part]
		if next == nil {
			break
		}
		if path != "" {
			path += "."
		}
		path += part
		schema = next
	}
	if path == "" {
		path = "the JSON body"
	}
	if field.SchemaField == "properties" {
		return "Check for an extra field in " + path + "."
	}
	return "Check " + path + " in the request schema (" + field.SchemaField + ")."
}
