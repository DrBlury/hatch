// Package bundle creates reproducible, offline client handoffs from a
// service whose local wiring and API contracts have passed Hatch's checks.
package bundle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/getkin/kin-openapi/openapi3"
)

const (
	manifestName   = "manifest.json"
	recipeName     = scaffold.Manifest
	httpName       = "openapi.json"
	eventsName     = "asyncapi.json"
	collectionName = "hatch.postman_collection.json"
)

type Summary struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Files   int    `json:"files"`
	Routes  int    `json:"routes"`
	Topics  int    `json:"topics"`
}

type manifest struct {
	Format    string               `json:"format"`
	Project   string               `json:"project"`
	Module    string               `json:"module"`
	Transport string               `json:"transport"`
	Files     []fileEntry          `json:"files"`
	Routes    []scaffold.HTTPRoute `json:"routes"`
	Topics    []topic              `json:"topics"`
}

type fileEntry struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type topic struct {
	Name     string   `json:"name"`
	Messages []string `json:"messages"`
	Sources  []string `json:"sources,omitempty"`
	Handler  string   `json:"handler,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Upstream []string `json:"upstream,omitempty"`
	Forwards []string `json:"forwards,omitempty"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (m manifest) summary(path string, data []byte) Summary {
	return Summary{Project: m.Project, Path: path, SHA256: digest(data), Files: len(m.Files) + 1, Routes: len(m.Routes), Topics: len(m.Topics)}
}

func ReadProject(dir string) (scaffold.Project, error) {
	data, err := readRegular(filepath.Join(dir, recipeName), maxRecipe)
	if err != nil {
		return scaffold.Project{}, fmt.Errorf("read %s: %w", recipeName, err)
	}
	return decodeProject(data)
}

func decodeProject(data []byte) (scaffold.Project, error) {
	p, err := scaffold.DecodeProject(data)
	if err != nil {
		return p, err
	}
	return p, p.Validate()
}

// Write accepts only checked documents. It never walks the project directory.
func Write(ctx context.Context, path string, p scaffold.Project, api, events []byte) (Summary, error) {
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return Summary{}, errors.New("choose a new output file ending in .zip")
	}
	content, m, err := assemble(ctx, p, api, events)
	if err != nil {
		return Summary{}, err
	}
	raw, err := pack(content)
	if err != nil {
		return Summary{}, err
	}
	if err = ctx.Err(); err != nil {
		return Summary{}, err
	}
	if err = publish(path, raw); err != nil {
		return Summary{}, err
	}
	return m.summary(path, raw), nil
}

// Verify also works away from the original project. An optional digest from a
// trusted channel covers the ZIP and its manifest before any member is parsed.
func Verify(ctx context.Context, path, expected string) (Summary, error) {
	if expected != "" {
		if _, err := hex.DecodeString(expected); err != nil || len(expected) != 64 {
			return Summary{}, errors.New("expected a SHA-256 digest of 64 hexadecimal characters")
		}
	}
	raw, err := readRegular(path, maxArchive)
	if err != nil {
		return Summary{}, err
	}
	if expected != "" && !strings.EqualFold(digest(raw), expected) {
		return Summary{}, errors.New("bundle SHA-256 does not match the supplied digest")
	}
	content, err := unpack(raw)
	if err != nil {
		return Summary{}, err
	}
	p, err := decodeProject(content[recipeName])
	if err != nil {
		return Summary{}, errors.New("invalid bundled recipe")
	}
	want, m, err := assemble(ctx, p, content[httpName], content[eventsName])
	if err != nil {
		return Summary{}, err
	}
	for name, data := range want {
		if !bytes.Equal(data, content[name]) {
			return Summary{}, fmt.Errorf("%s does not match the bundled contracts, inventory or SHA-256 checksums", name)
		}
	}
	if len(content) != len(want) {
		return Summary{}, errors.New("unexpected bundle contents")
	}
	return m.summary(path, raw), nil
}

func assemble(ctx context.Context, p scaffold.Project, api, events []byte) (files, manifest, error) {
	m := manifest{Format: "hatch.bundle.v1", Project: p.ProjectName, Module: p.Module, Transport: p.Transport, Routes: []scaffold.HTTPRoute{}, Topics: []topic{}}
	if err := ctx.Err(); err != nil {
		return nil, m, err
	}
	if len(events) > maxFile || len(api) > maxFile || p.WithAPIWeaver != (len(api) != 0) {
		return nil, m, errors.New("missing or unexpected contracts, or contract over 4 MiB")
	}
	recipe, err := p.Encode()
	if err != nil {
		return nil, m, err
	}
	content := files{recipeName: recipe, eventsName: events}
	if err = m.addTopics(events); err != nil {
		return nil, m, err
	}
	if p.WithAPIWeaver {
		spec, err := loadAPI(ctx, api)
		if err != nil {
			return nil, m, err
		}
		m.Routes = scaffold.HTTPRoutes(spec)
		if len(m.Routes) > 1024 || scaffold.CheckLinks(m.Routes, events) != nil {
			return nil, m, errors.New("invalid HTTP event links or more than 1024 routes")
		}
		content[httpName] = api
		content[collectionName], err = collection(p, spec, m.Routes)
		if err != nil {
			return nil, m, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(content)) {
		data := content[name]
		m.Files = append(m.Files, fileEntry{Path: name, Bytes: len(data), SHA256: digest(data)})
	}
	content[manifestName], err = json.MarshalIndent(m, "", "  ")
	return content, m, err
}

func (m *manifest) addTopics(events []byte) error {
	var doc struct {
		scaffold.EventReport
		AsyncAPI  string `json:"asyncapi"`
		Transport string `json:"x-hatch-transport"`
		Info      struct{ Title string }
	}
	if !jsonutil.ValidDocument(events) || json.Unmarshal(events, &doc) != nil ||
		doc.AsyncAPI != "3.0.0" || doc.Transport != m.Transport || doc.Info.Title != m.Project+" events" ||
		doc.Channels == nil || doc.Operations == nil || len(doc.Channels) > 2048 {
		return errors.New("invalid or mismatched AsyncAPI document, or more than 2048 topics")
	}
	for _, name := range doc.Topics() {
		receiver := doc.Operations["receive."+name]
		m.Topics = append(m.Topics, topic{
			Name: name, Messages: slices.Sorted(maps.Keys(doc.Channels[name].Messages)),
			Sources: doc.Operations["send."+name].Sources,
			Handler: receiver.Handler, Kind: receiver.Kind,
			Upstream: doc.Upstream(name), Forwards: doc.Destinations(name),
		})
	}
	return nil
}

func loadAPI(ctx context.Context, data []byte) (*openapi3.T, error) {
	if !jsonutil.ValidDocument(data) {
		return nil, errors.New("invalid OpenAPI JSON")
	}
	loader := openapi3.NewLoader()
	loader.Context = ctx
	loader.ReadFromURIFunc = func(*openapi3.Loader, *url.URL) ([]byte, error) {
		return nil, errors.New("external references are disabled")
	}
	spec, err := loader.LoadFromData(data)
	if err != nil || spec == nil || spec.Paths == nil || spec.Validate(ctx) != nil {
		return nil, errors.New("expected a valid, self-contained OpenAPI document")
	}
	return spec, nil
}
