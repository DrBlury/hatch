//go:build !js || !wasm

package studio

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
)

const maxPlan = 96 << 10

// Import reads only the selected bytes. It never uses an uploaded filename,
// loads .env, creates a directory, resolves a Go module or grants a review.
type imported struct {
	Draft   draft                `json:"draft"`
	Source  *bundle.Summary      `json:"source,omitempty"`
	Pinned  bool                 `json:"pinned,omitempty"`
	Changes []string             `json:"changes,omitempty"`
	Routes  []scaffold.HTTPRoute `json:"routes"`
	Topics  []bundle.Topic       `json:"topics"`
}

func (s *Server) importPlan(w http.ResponseWriter, r *http.Request) {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (typ != "application/yaml" && typ != "application/zip") {
		reject(w, 415, "Choose a hatch.yaml recipe or the original Hatch ZIP.")
		return
	}
	pin := r.Header.Values("X-Hatch-SHA256")
	if len(pin) > 1 || len(pin) == 1 && (pin[0] == "" || typ != "application/zip") {
		reject(w, 400, "Send one SHA-256 digest with a ZIP or leave the header out.")
		return
	}
	limit := int64(bundle.MaxRecipe)
	if typ == "application/zip" {
		limit = bundle.MaxArchive
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		reject(w, 413, "Use a recipe up to 256 KiB or a Hatch ZIP up to 16 MiB.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	var result imported
	var p scaffold.Project
	var doc bundle.Document
	if typ == "application/zip" {
		doc, err = bundle.Decode(r.Context(), data, r.Header.Get("X-Hatch-SHA256"))
		if err != nil {
			switch {
			case errors.Is(err, bundle.ErrMismatch), errors.Is(err, bundle.ErrPin):
				reject(w, 422, err.Error())
			default:
				reject(w, 422, "This ZIP did not pass verification. Use an original contract ZIP from hatch bundle or Studio. For a Starter download, open hatch.yaml from the extracted project.")
			}
			return
		}
		p = doc.Project
		result.Source = &doc.Summary
		result.Pinned = len(pin) == 1
	} else {
		p, err = scaffold.DecodeProject(data)
		if !utf8.Valid(data) || err != nil || p.Validate() != nil {
			// A mistaken paste may contain private values. Do not echo it in an error.
			reject(w, 422, "Use one valid Hatch recipe with a service name and template. Check it with hatch init --from hatch.yaml --dry-run.")
			return
		}
	}
	d, err := importDraft(p)
	if err != nil {
		reject(w, 422, err.Error())
		return
	}
	out := new(preview)
	plan, err := d.render(r.Context(), out)
	if err != nil {
		reject(w, 422, "Studio could not render these handlers and routes. Run hatch contracts --from with the file in a terminal to see details.")
		return
	}
	// Check equivalence after going through Studio's fields. Never silently lose
	// data, even if a future version of the recipe introduces another option.
	recipe, err := p.Encode()
	if err != nil || string(recipe) != out.Recipe {
		reject(w, 422, "This recipe uses settings Studio cannot preserve. Use hatch init --from in a terminal.")
		return
	}
	if result.Source != nil {
		result.Changes = doc.Differences(plan.api, plan.files[scaffold.AsyncAPIFile])
	}
	result.Draft, result.Routes, result.Topics = d, out.Routes, out.Topics
	respond(w, 200, result)
}

func importDraft(p scaffold.Project) (draft, error) {
	id := p.Template
	if p.Scenario != "" {
		id = p.Scenario
	}
	d := draft{Target: p.Target, Scaling: p.Scaling, Name: p.ProjectName, Module: p.Module, Starter: id, Transport: p.Transport,
		Database: p.Database, KV: p.KV, Tools: p.Tools, Features: p.Features, Runtime: p.Runtime,
		Routes: p.Handlers, Resources: p.Resources,
		Schemas: p.Schemas, Endpoints: p.Endpoints}
	if p.Module == scaffold.DefaultModule(p.ProjectName) {
		d.Module = ""
	}
	if d.Database == "" && p.WithDatabase {
		d.Database = "optional"
	}
	// Unpack only exact pairs made by the simple POST editor, in their original
	// order. Shared schemas and hand-written endpoint metadata stay independent.
	for len(d.Endpoints) > 0 && len(d.Schemas) > 0 {
		i, j := len(d.Endpoints)-1, len(d.Schemas)-1
		e, s := d.Endpoints[i], d.Schemas[j]
		v := input{Name: e.Name, Path: e.Path, Publish: e.Publish, Properties: s.Properties, Fields: s.Fields}
		schema, endpoint := v.definitions()
		if e != endpoint || !reflect.DeepEqual(s, schema) || e.Publish == "" || e.Path == "" || (s.Properties == "" && len(s.Fields) == 0) {
			break
		}
		d.Inputs = append(d.Inputs, v)
		d.Endpoints, d.Schemas = d.Endpoints[:i], d.Schemas[:j]
	}
	slices.Reverse(d.Inputs)
	data, err := json.Marshal(request{Create: &d})
	if err != nil || len(data) > maxPlan-1024 {
		return draft{}, errors.New("this plan exceeds the Studio editing limit, use hatch init --from in the terminal")
	}
	if _, err := d.project(); err != nil {
		return draft{}, err
	}
	return d, nil
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, in request) {
	if in.Create == nil {
		reject(w, 400, "Only a new service plan can be downloaded.")
		return
	}
	token := in.Review
	in.Review = ""
	if !hmac.Equal([]byte(token), []byte(s.stamp(in))) {
		reject(w, 409, "Your plan changed. Review it again before downloading.")
		return
	}
	plan, err := in.Create.render(r.Context(), new(preview))
	if err != nil {
		reject(w, 422, "This service could not be rendered. Review the project before downloading.")
		return
	}
	data, summary, err := bundle.Encode(r.Context(), plan.project, plan.api, plan.files[scaffold.AsyncAPIFile])
	if err != nil {
		reject(w, 422, "Could not build this bundle. Check its contracts and size with hatch bundle.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, plan.project.ProjectName))
	h.Set("X-Hatch-SHA256", summary.SHA256)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
