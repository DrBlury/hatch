package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/bundle"
)

type comparePart struct {
	name string
	data []byte
}

func compareCall(t *testing.T, s *Server, parts []comparePart, patch ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	for _, p := range parts {
		file, err := writer.CreateFormFile(p.name, "unpublished-name.zip")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = file.Write(p.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return invoke(s, "/api/compare", b.String(), func(r *http.Request) {
		r.Header.Set("Content-Type", writer.FormDataContentType())
		for _, fn := range patch {
			fn(r)
		}
	})
}

func TestStudioBundleComparison(t *testing.T) {
	s, calls := studio(t)
	raw, err := examples.Read("parcel-scans")
	if err != nil {
		t.Fatal(err)
	}
	makePart := func(name string, recipe []byte) comparePart {
		d := importedPlan(t, s, "yaml", recipe)
		in := request{Create: &d.Draft}
		in.Review = parsed(t, invoke(s, "/api/preview", in), 200).Review
		out := invoke(s, "/api/bundle", in)
		if out.Code != 200 {
			t.Fatal("failed to export", name)
		}
		return comparePart{name, out.Body.Bytes()}
	}
	a := makePart("baseline", raw)
	b := makePart("candidate", bytes.Replace(raw, []byte("labels:array:max=8"), []byte("labels:array:max=2"), 1))
	first, err := bundle.Decode(t.Context(), a.data, "")
	if err != nil {
		t.Fatal(err)
	}
	next, err := bundle.Decode(t.Context(), b.data, "")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := bundle.Compare(t.Context(), first, next)
	if err != nil {
		t.Fatal(err)
	}
	if expected.Counts.Risk != 3 {
		t.Fatal(expected.Counts)
	}
	pair := []comparePart{b, a}
	w := compareCall(t, s, pair, func(r *http.Request) {
		r.Header.Set("X-Hatch-Baseline-SHA256", fmt.Sprintf("%x", sha256.Sum256(a.data)))
		r.Header.Set("X-Hatch-Candidate-SHA256", next.Summary.SHA256)
	})
	page, err := expected.HTML()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Report bundle.Comparison
		HTML   string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got.Report, expected) || got.HTML != page {
		t.Fatalf("expected CLI result, received %d: %.200s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "unpublished-name") || strings.Contains(w.Body.String(), s.key) {
		t.Fatal("exposed local state")
	}
	for _, test := range []struct {
		name   string
		fields []comparePart
		status int
		edit   func(*http.Request)
	}{
		{"no session", pair, 403, func(r *http.Request) { r.Header.Del("X-Hatch-Session") }},
		{"origin", pair, 403, func(r *http.Request) { r.Header.Set("Origin", "https://example.test") }},
		{"non-file content", pair, 415, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }},
		{"missing boundary", pair, 400, func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data") }},
		{"large body", pair, 413, func(r *http.Request) { r.ContentLength = 33 << 20 }},
		{"incorrect digest", pair, 422, func(r *http.Request) { r.Header.Set("X-Hatch-Baseline-SHA256", next.Summary.SHA256) }},
		{"invalid digest", pair, 422, func(r *http.Request) { r.Header.Set("X-Hatch-Candidate-SHA256", "unpublished-name") }},
		{"empty digest", pair, 400, func(r *http.Request) { r.Header.Set("X-Hatch-Candidate-SHA256", "") }},
		{"two hashes", pair, 400, func(r *http.Request) {
			r.Header.Add("X-Hatch-Candidate-SHA256", next.Summary.SHA256)
			r.Header.Add("X-Hatch-Candidate-SHA256", next.Summary.SHA256)
		}},
		{"extra field", []comparePart{a, b, {"other", b.data}}, 400, nil},
		{"duplicate", []comparePart{a, a}, 400, nil},
		{"only baseline", []comparePart{a}, 400, nil},
		{"wrong archive", []comparePart{a, {"candidate", []byte("unpublished-name")}}, 422, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := compareCall(t, s, test.fields, func(r *http.Request) {
				if test.edit != nil {
					test.edit(r)
				}
			})
			if w.Code != test.status || strings.Contains(w.Body.String(), "unpublished-name") || strings.Contains(w.Body.String(), s.key) {
				t.Fatalf("unexpected %d", w.Code)
			}
		})
	}
	if files, err := os.ReadDir(s.space.Root); err != nil || len(files) != 0 || calls.Load() != 0 {
		t.Fatal("comparison changed the project")
	}
}
