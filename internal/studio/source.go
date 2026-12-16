package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/scaffold"
)

// SourceModule pairs a generated dependency block with its resolved form.
// The build tool supplies these separately from the editable Studio plan.
type SourceModule struct {
	Template     string
	Requirements string
	Sums         string
}

func lockSource(p scaffold.Project, files scaffold.Files, modules []SourceModule) error {
	prefix := "module " + p.Module + "\n"
	body, ok := strings.CutPrefix(string(files["go.mod"]), prefix)
	if ok {
		for _, mod := range modules {
			if body == mod.Template && mod.Sums != "" && mod.Requirements != "" {
				files["go.mod"] = []byte(prefix + mod.Requirements)
				files["go.sum"] = []byte(mod.Sums)
				return nil
			}
		}
	}
	return errors.New("this dependency set is unavailable in the browser. Open the full local Studio")
}

// sourceTime preserves reproducible downloads while distinguishing same-size
// edits for build context syncs that check path, size and mtime before reading
// the bytes. Stay within the two-second resolution of DOS ZIP timestamps.
// These historical dates are cache hints, never a proof of file integrity.
func sourceTime(data []byte) time.Time {
	sum := sha256.Sum256(data)
	slot := binary.BigEndian.Uint32(sum[:4]) % (24 * 365 * 24 * 60 * 30)
	return time.Date(1998, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(slot) * 2 * time.Second)
}

// Source runs Studio's checks on an in-memory plan without a workspace.
// It is used by the standalone page. Never read a project or save a secret
// here. As with the GitHub preview, export only the checked generated tree.
func Source(ctx context.Context, data []byte, modules []SourceModule) (string, []byte, error) {
	var d draft
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > 96<<10 || !jsonutil.ValidDocument(data) || dec.Decode(&d) != nil {
		return "", nil, errors.New("invalid or oversized service. Review the fields and topics")
	}
	d.Offline = true
	var out preview
	r, err := d.render(ctx, &out)
	if err != nil {
		out = preview{Issue: err.Error(), Invalid: out.Invalid}
		raw, e := json.Marshal(out)
		return string(raw), nil, e
	}
	files, err := r.project.SourceFiles(r.files)
	if err != nil {
		return "", nil, err
	}
	if modules != nil {
		if err = lockSource(r.project, files, modules); err != nil {
			return "", nil, err
		}
	}
	out.Files = files.Names()
	var bin bytes.Buffer
	writer := zip.NewWriter(&bin)
	for _, name := range out.Files {
		hdr := &zip.FileHeader{
			Name: r.project.ProjectName + "/" + name, Method: zip.Deflate,
			Modified: sourceTime(files[name]),
		}
		hdr.SetMode(0644)
		dst, err := writer.CreateHeader(hdr)
		if err != nil {
			return "", nil, err
		}
		if _, err = dst.Write(files[name]); err != nil {
			return "", nil, err
		}
	}
	if err = writer.Close(); err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", nil, err
	}
	return string(raw), bin.Bytes(), nil
}
