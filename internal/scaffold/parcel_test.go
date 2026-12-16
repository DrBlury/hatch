package scaffold

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParcelContractMovesWithModule(t *testing.T) {
	p, err := LoadProject("../../examples/parcel-scans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p.Module = "example.com/dispatch/v2"
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ParcelProtoFile, ParcelGoFile, "handlers/sort.go", "handlers/track.go", "handlers/recordscan.go"} {
		if len(files[name]) == 0 {
			t.Fatal("missing", name)
		}
		if strings.HasPrefix(name, "handlers/") && !bytes.Contains(files[name], []byte(`pb "example.com/dispatch/v2/contracts/shipping/v1"`)) {
			t.Errorf("stale import in %s", name)
		}
	}
	var report EventReport
	if err := json.Unmarshal(files[AsyncAPIFile], &report); err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"scans.drop", "scans.pickup", "scans.tracking", "scans.audit"} {
		op := report.Operations["receive."+topic]
		if op.ProtoType != p.Module+"/"+parcelPackage+"."+ParcelType || op.Kind != "proto" {
			t.Errorf("wrong type for %s: %+v", topic, op)
		}
		example, err := report.TryInput(topic)
		if err != nil || !strings.Contains(example.Data, `"trackingId"`) {
			t.Fatalf("missing example for %s: %+v %v", topic, example, err)
		}
	}
	if !strings.Contains(string(files[readme]), ParcelProtoFile) || !bytes.Contains(files[Manifest], []byte("proto_type: ParcelScan")) {
		t.Fatal("missing portable contract")
	}
	if bytes.Contains(files[Manifest], []byte(p.Module+"/"+parcelPackage)) {
		t.Fatal("Go import leaked into portable recipe")
	}
}

func TestParcelSampleOnlyByExplicitChoice(t *testing.T) {
	p := project(t, "minimal")
	typ := "example.org/custom/contracts/shipping/v1.ParcelScan"
	p.Handlers = []Handler{{Name: "Route", Type: "proto", ProtoType: typ, Consume: "scan", Publish: "audited"}}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if files[ParcelProtoFile] != nil || files[ParcelGoFile] != nil || bytes.Contains(files[AsyncAPIFile], []byte("trackingId")) || bytes.Contains(files[AsyncAPIFile], []byte("shipping.v1.ParcelScan")) {
		t.Fatal("external Go import was treated as the built-in contract")
	}
	if err := (Handler{Name: "Route", Type: "json", ProtoType: ParcelType, Consume: "scan"}).Validate(); err == nil {
		t.Fatal("accepted ProtoJSON type on a JSON handler")
	}
}

func TestParcelIncrementalEdits(t *testing.T) {
	dir := t.TempDir()
	if err := render(t, "minimal").WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	add := func(name string, dry bool) error {
		h := Handler{Name: name, Type: "proto", ProtoType: ParcelType, Consume: strings.ToLower(name)}
		_, err := Edit(dir, h.EditSources(), dry, h.Add)
		return err
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if err := add("Counter", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ParcelProtoFile)); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a schema")
	}
	if err := add("Counter", false); err != nil {
		t.Fatal(err)
	}
	if err := add("Pickup", false); err != nil {
		t.Fatal(err)
	}
	before := read(Manifest)
	for _, name := range []string{ParcelProtoFile, ParcelGoFile, "go.mod"} {
		path := filepath.Join(dir, name)
		original := read(name)
		raw := append([]byte("// Team edits\n"), original...)
		if name == "go.mod" {
			raw = []byte("module other.test/dispatch\n")
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := add("ReturnScan", false); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("conflict %s ignored: %v", name, err)
		}
		if !bytes.Equal(raw, read(name)) || !bytes.Equal(before, read(Manifest)) {
			t.Fatal("edited after a conflict")
		}
		if _, err := os.Stat(filepath.Join(dir, "handlers/returnscan.go")); !os.IsNotExist(err) {
			t.Fatal("partial handler after conflict")
		}
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
