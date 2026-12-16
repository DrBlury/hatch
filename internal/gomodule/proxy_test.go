package gomodule

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// Exercise a real go mod tidy against a disposable proxy. Truncation mid-body
// produces a different error from failing to open the initial connection.
func TestTidyRecoversInterruptedArchive(t *testing.T) {
	const mod = "module example.test/widgets\n\ngo 1.26.0\n"
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for file, body := range map[string]string{"go.mod": mod, "widgets.go": "package widgets\n"} {
		entry, err := writer.Create("example.test/widgets@v1.2.3/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/example.test/widgets/@v/v1.2.3.info":
			_, _ = io.WriteString(w, `{"Version":"v1.2.3","Time":"2026-03-05T00:00:00Z"}`)
		case "/example.test/widgets/@v/v1.2.3.mod":
			_, _ = io.WriteString(w, mod)
		case "/example.test/widgets/@v/v1.2.3.zip":
			w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
			data := buf.Bytes()
			if requests.Add(1) == 1 {
				data = data[:len(data)/2]
			}
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	dir := t.TempDir()
	t.Setenv("GOPROXY", proxy.URL)
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GONOSUMDB", "example.test/widgets")
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "-modcacherw")
	for file, body := range map[string]string{
		"go.mod":    "module example.test/client\n\ngo 1.26.0\n\nrequire example.test/widgets v1.2.3\n",
		"client.go": "package client\nimport _ \"example.test/widgets\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Tidy(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(dir, "go.sum"))
	if err != nil || requests.Load() < 2 || !strings.Contains(string(sums), "example.test/widgets v1.2.3 h1:") {
		t.Fatalf("requests %d, missing archive sum: %v", requests.Load(), err)
	}
}
