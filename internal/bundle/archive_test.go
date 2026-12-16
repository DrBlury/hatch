package bundle

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReadRecipeChecksOriginalLength(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bare.yaml")
	if _, err := ReadRecipe(dir); err == nil {
		t.Fatal("read a directory")
	}
	data := []byte("name: bare\ntemplate: minimal\n#")
	data = append(data, bytes.Repeat([]byte{'x'}, MaxRecipe-len(data))...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := ReadRecipe(path); err != nil || p.ProjectName != "bare" {
		t.Fatal("rejected the exact size limit", err)
	}
	// Comments disappear from the bundled recipe but still count on input.
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRecipe(path); err == nil {
		t.Fatal("accepted oversized YAML")
	}
}

func TestProjectZIPExplainsHowToOpenRecipe(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"private-team/go.mod", "private-team/hatch.yaml"} {
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := unpack(buf.Bytes())
	if err == nil || !strings.Contains(err.Error(), "hatch.yaml") || strings.Contains(err.Error(), "private-team") {
		t.Fatalf("want safe Starter guidance, got %v", err)
	}
}

func TestRejectUnexpectedZIPMembers(t *testing.T) {
	for _, tt := range []struct {
		name, path string
		method     uint16
		mode       fs.FileMode
	}{
		{"traversal", "../outside", zip.Store, 0600},
		{"absolute", "/outside", zip.Store, 0600},
		{"windows", `..\outside`, zip.Store, 0600},
		{"secret", ".env", zip.Store, 0600},
		{"duplicate", manifestName, zip.Store, 0600},
		{"symlink", recipeName, zip.Store, os.ModeSymlink | 0600},
		{"fifo", recipeName, zip.Store, os.ModeNamedPipe | 0600},
		{"compressed", recipeName, zip.Deflate, 0600},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := zip.NewWriter(&buf)
			for _, name := range []string{manifestName, eventsName, tt.path} {
				h := zip.FileHeader{Name: name, Method: tt.method}
				h.SetMode(tt.mode)
				part, err := w.CreateHeader(&h)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write([]byte("outside")); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := unpack(buf.Bytes()); err == nil {
				t.Fatal("accepted unsafe member")
			}
		})
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	p, api, events := documents(t, "orders")
	content, _, err := assemble(t.Context(), p, api, events)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "service.zip")
	reject := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(dst, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Verify(t.Context(), dst, ""); err == nil {
			t.Fatal("verified changed contents")
		}
	}
	for name, body := range content {
		// Repack with a valid ZIP checksum so verification must check
		// the named payload, normalized recipe and derived inventory.
		content[name] = append(bytes.Clone(body), ' ')
		raw, err := pack(content)
		if err != nil {
			t.Fatal(err)
		}
		reject(raw)
		content[name] = body
	}
	raw, err := pack(content)
	if err != nil {
		t.Fatal(err)
	}
	reject(append(raw, []byte("unrelated")...))
	i := bytes.Index(raw, content[eventsName])
	raw[i] ^= 1
	reject(raw)
	if err := os.Truncate(dst, MaxArchive+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(t.Context(), dst, ""); err == nil {
		t.Fatal("accepted oversized archive")
	}
}

func TestNoOverwriteOrLeftovers(t *testing.T) {
	p, api, events := documents(t, "worker")
	dir := t.TempDir()
	dst := filepath.Join(dir, "service.zip")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Write(ctx, dst, p, api, events); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled export: %v", err)
	}
	var wg sync.WaitGroup
	var successes atomic.Int32
	for range 8 {
		wg.Go(func() {
			if _, err := Write(t.Context(), dst, p, api, events); err == nil {
				successes.Add(1)
			} else if !errors.Is(err, fs.ErrExist) {
				t.Errorf("unexpected export error: %v", err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || successes.Load() != 1 {
		t.Fatalf("got %d successful exports, %v, %v", successes.Load(), entries, err)
	}
	if _, err := Verify(t.Context(), dst, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(t.Context(), filepath.Join(dir, ".env"), p, api, events); err == nil {
		t.Fatal("accepted non-ZIP output path")
	}
	link := filepath.Join(dir, "link.zip")
	if err := os.Symlink(dst, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Write(t.Context(), link, p, api, events); err == nil {
		t.Fatal("replaced a symlink")
	}
	if _, err := Verify(t.Context(), link, ""); err == nil {
		t.Fatal("followed a verification symlink")
	}
}
