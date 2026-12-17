package scaffold

import (
	"bytes"
	"errors"
	"io/fs"
	"path"
	"strings"

	"github.com/drblury/hatch/internal/serviceconfig"
)

// SourceFiles builds the allowlist from the in-memory render only. A working tree, .gitignore
// or a locally edited example environment must never be a source of upload bytes.
func (p Project) SourceFiles(generated Files) (Files, error) {
	sample, err := serviceconfig.ParseEnv(".env.example", bytes.NewReader(generated[".env.example"]))
	if id, ok := sample["COMPOSE_PROJECT_NAME"]; err != nil || !ok || id != "" {
		return nil, errors.New("cannot publish an invalid environment template")
	}
	for _, credential := range p.Secrets() {
		if v, ok := sample[credential.Key]; !ok || v != "" {
			return nil, errors.New("expected blank secret fields in the generated .env.example")
		}
	}
	plan := make(Files, len(generated))
	for name, body := range generated {
		if name == ".env" {
			continue
		}
		if !SourcePath(name) {
			return nil, errors.New("unexpected file in the generated source")
		}
		plan[name] = body
	}
	return plan, nil
}

// SourcePath reports whether a rendered file may enter a source export.
func SourcePath(name string) bool {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\n\r") || strings.Contains(name, "/.") {
		return false
	}
	switch name {
	case ".dockerignore", ".env.example", ".gitattributes", ".github/workflows/ci.yml",
		".gitignore", ".pre-commit-config.yaml", "CONTRIBUTING.md", "Dockerfile", "README.md",
		"CASE.md", "expected.json", "exercise.json", "docker-compose.yml", "go.mod", "main.go",
		"taskfile.yml", Manifest, AsyncAPIFile, ParcelProtoFile, ParcelGoFile,
		"internal/delivery/web/index.html", "internal/delivery/web/app.js",
		"internal/delivery/web/app.css", "internal/delivery/web/hatch.svg",
		"ops/nats.conf", "ops/prometheus.yml", "ops/grafana/overview.json",
		"ops/queue-alerts.yml", "ops/queue-alerts.test.yml",
		"ops/grafana/provisioning/dashboards/hatch.yml", "ops/grafana/provisioning/datasources/prometheus.yml":
		return true
	}
	if name == "deploy/README.md" {
		return true
	}
	if strings.HasPrefix(name, "deploy/helm/") {
		info, err := fs.Stat(templates, "templates/helm/"+strings.TrimPrefix(name, "deploy/helm/"))
		return err == nil && info.Mode().IsRegular()
	}
	dir, _, _ := strings.Cut(name, "/")
	switch dir {
	case "api":
		return path.Ext(name) == ".yml" || path.Ext(name) == ".go"
	case "cmd", "handlers", "internal", "pkg":
		return path.Ext(name) == ".go"
	}
	return false
}
