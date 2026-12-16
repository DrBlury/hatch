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
	Topics    []Topic              `json:"topics"`
}

type fileEntry struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Topic describes the publishers, consumer and outgoing links of one channel.
type Topic struct {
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
	return ReadRecipe(filepath.Join(dir, recipeName))
}

// ReadRecipe applies the same size and file checks in or outside a checkout.
func ReadRecipe(path string) (scaffold.Project, error) {
	data, err := readRegular(path, MaxRecipe)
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

// Encode builds a checked handoff in memory. The Studio download and the CLI
// use the same validation, inventory, Postman examples and archive layout.
func Encode(ctx context.Context, p scaffold.Project, api, events []byte) ([]byte, Summary, error) {
	content, m, err := assemble(ctx, p, api, events)
	if err != nil {
		return nil, Summary{}, err
	}
	raw, err := pack(content)
	if err != nil {
		return nil, Summary{}, err
	}
	if err = ctx.Err(); err != nil {
		return nil, Summary{}, err
	}
	return raw, m.summary("", raw), nil
}

// Write accepts only checked documents. It never walks the project directory.
func Write(ctx context.Context, path string, p scaffold.Project, api, events []byte) (Summary, error) {
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return Summary{}, errors.New("choose a new output file ending in .zip")
	}
	raw, summary, err := Encode(ctx, p, api, events)
	if err != nil {
		return Summary{}, err
	}
	if err = publish(path, raw); err != nil {
		return Summary{}, err
	}
	summary.Path = path
	return summary, nil
}

// Verify also works away from the original project.
func Verify(ctx context.Context, path, expected string) (Summary, error) {
	doc, err := Open(ctx, path, expected)
	return doc.Summary, err
}

// Document exposes the checked payloads from a single read. Callers must never
// reopen an archive after verification to get the recipe or a contract.
type Document struct {
	Summary  Summary
	Project  scaffold.Project
	OpenAPI  []byte
	AsyncAPI []byte
}

func Open(ctx context.Context, path, expected string) (Document, error) {
	raw, err := readRegular(path, MaxArchive)
	if err != nil {
		return Document{}, err
	}
	doc, err := Decode(ctx, raw, expected)
	if err != nil {
		return Document{}, err
	}
	doc.Summary.Path = path
	return doc, nil
}

var (
	ErrPin      = errors.New("expected a SHA-256 digest of 64 hexadecimal characters")
	ErrMismatch = errors.New("bundle SHA-256 does not match the supplied digest")
)

// Decode checks an optional digest from a trusted channel before parsing any
// member. A ZIP never supplies a local path, code or credentials for setup.
func Decode(ctx context.Context, raw []byte, expected string) (Document, error) {
	if len(raw) > MaxArchive {
		return Document{}, errors.New("bundle exceeds 16 MiB")
	}
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	if expected != "" {
		if len(expected) != 64 {
			return Document{}, ErrPin
		}
		if _, err := hex.DecodeString(expected); err != nil {
			return Document{}, ErrPin
		}
		if !strings.EqualFold(digest(raw), expected) {
			return Document{}, ErrMismatch
		}
	}
	content, err := unpack(raw)
	if err != nil {
		return Document{}, err
	}
	p, err := decodeProject(content[recipeName])
	if err != nil {
		return Document{}, errors.New("invalid bundled recipe")
	}
	want, m, err := assemble(ctx, p, content[httpName], content[eventsName])
	if err != nil {
		return Document{}, err
	}
	for name, data := range want {
		if !bytes.Equal(data, content[name]) {
			return Document{}, fmt.Errorf("%s does not match the bundled contracts, inventory or SHA-256 checksums", name)
		}
	}
	if len(content) != len(want) {
		return Document{}, errors.New("unexpected bundle contents")
	}
	return Document{Summary: m.summary("", raw), Project: p, OpenAPI: content[httpName], AsyncAPI: content[eventsName]}, nil
}

// API resolves only references inside the checked OpenAPI document.
func (d Document) API(ctx context.Context) (*openapi3.T, error) {
	if len(d.OpenAPI) == 0 {
		return nil, errors.New("this bundle has no HTTP API")
	}
	return loadAPI(ctx, d.OpenAPI)
}

// Differences compares the supplied contracts with a pristine replay, before
// applying any local overrides. A valid ZIP can include hand-edited API text.
func (d Document) Differences(api, events []byte) []string {
	var changes []string
	if !bytes.Equal(d.OpenAPI, api) {
		changes = append(changes, httpName)
	}
	if !bytes.Equal(d.AsyncAPI, events) {
		changes = append(changes, eventsName)
	}
	return changes
}

func assemble(ctx context.Context, p scaffold.Project, api, events []byte) (files, manifest, error) {
	m := manifest{Format: "hatch.bundle.v1", Project: p.ProjectName, Module: p.Module, Transport: p.Transport, Routes: []scaffold.HTTPRoute{}, Topics: []Topic{}}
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
	if p.ParcelContract() {
		content[scaffold.ParcelProtoFile], err = scaffold.ParcelSchema()
		if err != nil {
			return nil, m, err
		}
	}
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

// Topics returns the same event inventory as the archive manifest.
func Topics(p scaffold.Project, events []byte) ([]Topic, error) {
	m := manifest{Project: p.ProjectName, Transport: p.Transport, Topics: []Topic{}}
	if err := m.addTopics(events); err != nil {
		return nil, err
	}
	return m.Topics, nil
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
		m.Topics = append(m.Topics, Topic{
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
