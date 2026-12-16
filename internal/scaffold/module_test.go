package scaffold

import (
	"strings"
	"testing"
)

func TestDefaultModule(t *testing.T) {
	for _, name := range []string{"log", "go", "crypto", "builtin", "toolchain", "vendor", "cmd", "time", "io", "net", "all", "std"} {
		if err := ValidateModule(name); err == nil {
			t.Errorf("%s would fail to build", name)
		}
		safe := DefaultModule(name)
		if safe != "example.com/"+name+"-service" || ValidateModule(safe) != nil {
			t.Errorf("module suggestion %s", safe)
		}
		p, err := DecodeProject([]byte("name: " + name + "\nversion: 1\ntemplate: minimal\n"))
		if err != nil || p.Module != safe {
			t.Fatalf("missing fallback for %s", name)
		}
	}
	for _, name := range []string{"inbox", "log-reader", "warehouse", "example.org/time", "example.org/team/log"} {
		if DefaultModule(name) != name || ValidateModule(name) != nil {
			t.Errorf("unexpected fallback for %s", name)
		}
	}
	if err := ValidateModule("example.org/vendor/component"); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatal("vendor path in a module")
	}
}
