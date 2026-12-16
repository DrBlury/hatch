package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/drblury/hatch/internal/scaffold"
)

const (
	MaxArchive = 16 << 20
	maxFile    = 4 << 20
	MaxRecipe  = 256 << 10
)

type files map[string][]byte

func limit(name string) int {
	switch name {
	case recipeName:
		return MaxRecipe
	case scaffold.ParcelProtoFile:
		return 4096
	case manifestName, httpName, eventsName, collectionName:
		return maxFile
	default:
		return 0
	}
}

// Use fixed metadata and no compression. Two runs against identical inputs
// produce the same bytes across time zones and compression library versions.
func pack(content files) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(content)) {
		data := content[name]
		if len(data) == 0 || len(data) > limit(name) {
			return nil, fmt.Errorf("%s must contain 1–%d bytes", name, limit(name))
		}
		if buf.Len()+len(data) > MaxArchive {
			return nil, errors.New("bundle exceeds 16 MiB")
		}
		// The v1 format uses only the DOS date 1980-01-01. Setting Modified
		// writes an extra timestamp field and breaks existing archive hashes.
		h := zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: 33} //nolint:staticcheck // Keep the published v1 layout.
		h.SetMode(0600)
		dst, err := w.CreateHeader(&h)
		if err != nil {
			return nil, err
		}
		if _, err = dst.Write(data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxArchive {
		return nil, errors.New("bundle exceeds 16 MiB")
	}
	return buf.Bytes(), nil
}

// Never extract an archive, follow a member path or inflate member data.
func unpack(data []byte) (files, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(r.File) < 3 || len(r.File) > 6 {
		return nil, errors.New("expected a contract ZIP from hatch bundle or Studio. For a Starter download, open the extracted hatch.yaml in Studio")
	}
	content := files{}
	for _, entry := range r.File {
		n := limit(entry.Name)
		if n == 0 || content[entry.Name] != nil || entry.Method != zip.Store || entry.Flags&1 != 0 ||
			!entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(n) || entry.CompressedSize64 != entry.UncompressedSize64 {
			return nil, errors.New("unexpected, repeated or unsafe bundle entry")
		}
		src, err := entry.Open()
		if err != nil {
			return nil, errors.New("could not open bundle entry")
		}
		body, err := io.ReadAll(io.LimitReader(src, int64(n)+1))
		closeErr := src.Close()
		if err != nil || closeErr != nil || len(body) == 0 || uint64(len(body)) != entry.UncompressedSize64 {
			return nil, fmt.Errorf("invalid size or checksum for %s", entry.Name)
		}
		content[entry.Name] = body
	}
	// Reject hidden or trailing data, divergent local headers, alternate
	// encodings and metadata such as archive comments.
	canonical, err := pack(content)
	if err != nil || !bytes.Equal(data, canonical) {
		return nil, errors.New("unexpected ZIP layout, use the original Hatch bundle")
	}
	return content, nil
}

func readRegular(path string, n int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > int64(n) {
		return nil, fmt.Errorf("expected a regular file of 1–%d bytes", n)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, errors.New("input file changed while opening it")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(n)+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("could not read complete input file")
	}
	return data, nil
}

// Publish a closed file with a no-replace link in the chosen directory.
// Rename would silently overwrite an existing destination on Unix.
func publish(path string, data []byte) error {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	name := ".hatch-bundle-" + rand.Text()
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Remove(name) }()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if err = dir.Link(name, filepath.Base(path)); err != nil {
		return fmt.Errorf("cannot publish bundle, choose a new file on a filesystem with hard links: %w", err)
	}
	return nil
}
