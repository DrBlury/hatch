//go:build !js || !wasm

package studio

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/drblury/hatch/internal/bundle"
)

// Read two bounded parts without ParseMultipartForm, which can create
// temporary files. File names never choose a path or enter the report.
func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "multipart/form-data" {
		reject(w, 415, "Choose a baseline and candidate ZIP.")
		return
	}
	pins := map[string]string{}
	for _, name := range []string{"baseline", "candidate"} {
		header := r.Header.Values("X-Hatch-" + name + "-SHA256")
		if len(header) > 1 || len(header) == 1 && header[0] == "" {
			reject(w, 400, "Send one digest per ZIP or leave the header out.")
			return
		}
		if len(header) == 1 {
			pins[name] = header[0]
		}
	}
	const total = 2*bundle.MaxArchive + (64 << 10)
	if r.ContentLength > total {
		reject(w, 413, "Use two ZIPs of at most 16 MiB each.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, total)
	parts, err := r.MultipartReader()
	if err != nil {
		reject(w, 400, "Could not read the selected files.")
		return
	}
	docs := map[string]bundle.Document{}
	for {
		part, err := parts.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			reject(w, 400, "Send two complete ZIP files.")
			return
		}
		name := part.FormName()
		if _, dup := docs[name]; dup || name != "baseline" && name != "candidate" {
			reject(w, 400, "Choose one baseline and one candidate.")
			return
		}
		data, err := io.ReadAll(io.LimitReader(part, bundle.MaxArchive+1))
		if err != nil || len(data) > bundle.MaxArchive {
			reject(w, 413, "Use ZIP files of at most 16 MiB each.")
			return
		}
		d, err := bundle.Decode(r.Context(), data, pins[name])
		if err != nil {
			if errors.Is(err, bundle.ErrMismatch) || errors.Is(err, bundle.ErrPin) {
				reject(w, 422, "Check the "+name+" SHA-256. Use the complete digest from the producer.")
			} else {
				reject(w, 422, "The "+name+" ZIP could not be verified. Select the original Hatch bundle.")
			}
			return
		}
		docs[name] = d
	}
	if len(docs) != 2 {
		reject(w, 400, "Both contract ZIPs are required.")
		return
	}
	report, err := bundle.Compare(r.Context(), docs["baseline"], docs["candidate"])
	if err != nil {
		reject(w, 422, "Could not compare these contracts.")
		return
	}
	page, err := report.HTML()
	if err != nil {
		reject(w, 500, "Could not render the comparison.")
		return
	}
	respond(w, 200, struct {
		Report bundle.Comparison `json:"report"`
		HTML   string            `json:"html"`
	}{report, page})
}
