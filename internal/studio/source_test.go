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
