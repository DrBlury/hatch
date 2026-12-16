package studio

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestSourceTimestampsDistinguishSameSizeEdits(t *testing.T) {
	archive := func(module string) map[string]*zip.File {
		t.Helper()
		d := newPlan().Create
		d.Module = module
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		_, data, err := Source(t.Context(), raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		files := make(map[string]*zip.File)
		for _, f := range z.File {
			files[strings.TrimPrefix(f.Name, d.Name+"/")] = f
		}
		return files
	}
	first, next := archive("example.org/team/alpha"), archive("example.org/team/bravo")
	a, b := first["go.mod"], next["go.mod"]
	if a == nil || b == nil || a.UncompressedSize64 != b.UncompressedSize64 || a.CRC32 == b.CRC32 {
		t.Fatal("expected a same-size go.mod edit")
	}
	if a.Modified.Equal(b.Modified) || (a.ModifiedDate == b.ModifiedDate && a.ModifiedTime == b.ModifiedTime) {
		t.Fatal("same-size module edit kept the same archive timestamp")
	}
	a, b = first[".gitignore"], next[".gitignore"]
	if a == nil || b == nil || a.CRC32 != b.CRC32 || !a.Modified.Equal(b.Modified) {
		t.Fatal("an unrelated file changed")
	}
}

func TestSourceIsTheReviewedTreeWithoutCredentials(t *testing.T) {
	d := newPlan().Create
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	plan, data, err := Source(t.Context(), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result preview
	if err = json.Unmarshal([]byte(plan), &result); err != nil || result.Issue != "" || result.Recipe == "" || len(result.Files) == 0 {
		t.Fatalf("preview %v %s", err, result.Issue)
	}
	if _, invalid, e := Source(t.Context(), raw, []SourceModule{{Template: "different dependencies"}}); e == nil || invalid != nil {
		t.Fatal("did not reject missing module checksums")
	}
	second, again, err := Source(t.Context(), raw, nil)
	if err != nil || !bytes.Equal(again, data) || second != plan {
		t.Fatal("unstable browser archive")
	}
	p, err := scaffold.DecodeProject([]byte(result.Recipe))
	if err != nil {
		t.Fatal(err)
	}
	generated, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != len(generated)-1 || len(result.Files) != len(z.File) {
		t.Errorf("unexpected file count %d", len(z.File))
	}
	for i, f := range z.File {
		name := result.Files[i]
		if name == ".env" || name == "go.sum" || f.Name != p.ProjectName+"/"+name || !fs.ValidPath(f.Name) || f.Mode() != 0644 {
			t.Fatalf("unexpected entry %s", f.Name)
		}
		got, e := fs.ReadFile(z, f.Name)
		if e != nil || !bytes.Equal(got, generated[name]) {
			t.Fatalf("mismatch for %s", name)
		}
		delete(generated, name)
	}
	if len(generated) != 1 || generated[".env"] == nil {
		t.Fatal("only .env should be left out")
	}
	for _, bad := range []string{`{"name":"test","name":"another"}`, `{"unexpected":true}`, strings.Repeat(" ", 96<<10) + "{}"} {
		if _, data, e := Source(t.Context(), []byte(bad), nil); e == nil || data != nil {
			t.Fatal("accepted invalid request")
		}
	}
	d.Name = "../escape"
	raw, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	msg, data, err := Source(t.Context(), raw, nil)
	if err != nil || data != nil || !strings.Contains(msg, `"invalid":"name"`) {
		t.Fatalf("invalid path %s %v", msg, err)
	}
}
