package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestExistingModuleIsOnlyAHint(t *testing.T) {
	s, _ := studio(t)
	if s.catalog()["existing_module"] != nil {
		t.Fatal("unexpected project")
	}
	file := filepath.Join(s.space.Root, "go.mod")
	if err := os.WriteFile(file, []byte("module example.org/unlisted-module"), 0600); err != nil {
		t.Fatal(err)
	}
	result := invoke(s, "/api/catalog", nil)
	if result.Code != 200 || !strings.Contains(result.Body.String(), `"existing_module":true`) || strings.Contains(result.Body.String(), "unlisted-module") {
		t.Fatal("expected only a module marker")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if s.catalog()["existing_module"] != nil {
		t.Fatal("non-regular file treated as a module")
	}
}

func TestServiceLinksUseInstalledPorts(t *testing.T) {
	s, called := studio(t)
	in := newPlan()
	s.space.Local = func(dir string, p scaffold.Project) (scaffold.Project, bool, error) {
		if called.Load() != 1 || dir != filepath.Join(s.space.Root, "warehouse") {
			t.Fatal("ports read before save or outside the project")
		}
		p.Runtime.Ports = map[string]int{"api": 9526, "dashboard": 9527}
		p.Runtime.Settings = map[string]string{"bind": "::"}
		return p, false, nil
	}
	plan := parsed(t, invoke(s, "/api/preview", in), 200)
	if plan.Links != nil {
		t.Fatal("local link during preview")
	}
	in.Review = plan.Review
	saved := parsed(t, invoke(s, "/api/apply", in), 200)
	if saved.Links == nil || *saved.Links != (localLinks{
		Explorer:  "http://[::1]:9526/info/openapi.html",
		Dashboard: "http://[::1]:9527/#stream",
		Events:    "http://[::1]:9526/info/asyncapi.html",
	}) {
		t.Fatal("expected only the selected loopback ports")
	}
	p, err := in.Create.project()
	if err != nil {
		t.Fatal(err)
	}
	if serviceLinks(p, true) != nil {
		t.Fatal("cannot predict fresh checkout ports")
	}
	p.WithInfraEndpoints = false
	p.Runtime.Operations = "off"
	links := serviceLinks(p, false)
	if links == nil || links.Explorer != "" || links.Events != "" || links.Dashboard != "http://127.0.0.1:8081/" {
		t.Fatal("wrong dashboard link")
	}
}
