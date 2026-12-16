package commands

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/spf13/cobra"
	"golang.org/x/mod/modfile"
)

type githubOptions struct {
	repo, visibility, resume string
}

func (g *githubOptions) visibilityFlag(cmd *cobra.Command, name string) {
	cmd.Flags().StringVar(&g.visibility, name, "private", "GitHub repository visibility (private or public)")
	complete(cmd, name, []string{"private", "public"})
}

var (
	githubOwner  = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$")
	githubName   = regexp.MustCompile("^[A-Za-z0-9_.][A-Za-z0-9_.-]{0,99}$")
	githubResume = regexp.MustCompile("^[a-f0-9]{32}$")
)

func (g githubOptions) validate() error {
	owner, name, _ := strings.Cut(g.repo, "/")
	if !githubOwner.MatchString(owner) || !githubName.MatchString(name) || name == "." || name == ".." ||
		strings.HasSuffix(strings.ToLower(name), ".git") {
		return errors.New("use a GitHub owner/repo name without a URL or .git suffix")
	}
	if g.visibility != "private" && g.visibility != "public" {
		return errors.New("choose private or public for GitHub visibility")
	}
	return nil
}

func githubCmd() *cobra.Command {
	var g githubOptions
	var publish bool
	cmd := &cobra.Command{
		Use: "github <owner/repo>", Args: cobra.ExactArgs(1),
		Short:   "Preview a new GitHub repository from this service's generated baseline",
		Long:    "Preview the files generated from hatch.yaml. Publishing requires --publish and an unchanged service. Handwritten edits and local credentials are never uploaded. The preview runs offline.",
		Example: "  hatch github acme/orders\n  hatch github acme/orders --publish\n  hatch github acme/orders --visibility public --publish",
		RunE: func(cmd *cobra.Command, args []string) error {
			g.repo = args[0]
			if err := g.validate(); err != nil {
				return err
			}
			if cmd.Flags().Changed("resume") && (!publish || !githubResume.MatchString(g.resume)) {
				return errors.New("use --publish --resume with the recovery code from a failed first push")
			}
			dir, err := findProjectRoot()
			if err != nil {
				return err
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				return err
			}
			defer func() { _ = root.Close() }()
			data, err := readDiffFile(root, scaffold.Manifest)
			if err != nil {
				return errors.New("hatch.yaml must be a readable regular file")
			}
			p, err := scaffold.DecodeProject(data)
			if err != nil {
				return errors.New("cannot decode hatch.yaml, check the recipe")
			}
			files, err := p.Render()
			if err != nil {
				return errors.New("cannot render hatch.yaml, check the recipe")
			}
			baseline, err := githubBaseline(p, files)
			if err != nil {
				return err
			}
			if err = checkGitHubSource(root, baseline); err != nil {
				return err
			}
			if !publish {
				g.preview(cmd, baseline)
				cmd.Printf("Preview only. To create and push, run %s\n", g.publishCommand())
				return nil
			}
			return g.publish(cmd, baseline, root)
		},
	}
	g.visibilityFlag(cmd, "visibility")
	cmd.Flags().BoolVar(&publish, "publish", false, "Create the repository and push its first commit")
	cmd.Flags().Bool("dry-run", false, "Preview only (default)")
	cmd.Flags().StringVar(&g.resume, "resume", "", "Recover a failed first push to the same empty repository")
	cmd.MarkFlagsMutuallyExclusive("publish", "dry-run")
	return cmd
}

func (g githubOptions) publishCommand() string {
	return "hatch github " + g.repo + " --visibility " + g.visibility + " --publish"
}

func (g githubOptions) preview(cmd *cobra.Command, baseline scaffold.Files) {
	cmd.Printf("\nGitHub   /   %s   ·   %s   ·   main\n", g.repo, g.visibility)
	cmd.Println("  Generated baseline from hatch.yaml only. Handwritten edits stay local.")
	cmd.Println("  Local .env files, credentials and databases excluded. .env.example is regenerated with blank secret fields.")
	cmd.Println("  A first push includes the generated CI workflow and can start GitHub Actions.")
	for _, name := range baseline.Names() {
		cmd.Println("  " + name)
	}
	cmd.Println("  go.sum (generated with go mod tidy)")
}

// Build the allowlist from the in-memory render only. A working tree, .gitignore
// or a locally edited example environment must never be a source of upload bytes.
func githubBaseline(p scaffold.Project, generated scaffold.Files) (scaffold.Files, error) {
	sample, err := serviceconfig.ParseEnv(".env.example", bytes.NewReader(generated[".env.example"]))
	if id, ok := sample["COMPOSE_PROJECT_NAME"]; err != nil || !ok || id != "" {
		return nil, errors.New("cannot publish an invalid environment template")
	}
	for _, credential := range p.Secrets() {
		if v, ok := sample[credential.Key]; !ok || v != "" {
			return nil, errors.New("expected blank secret fields in the generated .env.example")
		}
	}
	plan := make(scaffold.Files, len(generated))
	for name, body := range generated {
		if name == ".env" {
			continue
		}
		if !allowedGitHubPath(name) {
			return nil, errors.New("unexpected file in the generated GitHub baseline")
		}
		plan[name] = body
	}
	return plan, nil
}

func allowedGitHubPath(name string) bool {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\n\r") || strings.Contains(name, "/.") {
		return false
	}
	switch name {
	case ".dockerignore", ".env.example", ".gitattributes", ".github/workflows/ci.yml",
		".gitignore", ".pre-commit-config.yaml", "CONTRIBUTING.md", "Dockerfile", "README.md",
		"CASE.md", "expected.json", "exercise.json", "docker-compose.yml", "go.mod", "main.go",
		"taskfile.yml", scaffold.Manifest, scaffold.AsyncAPIFile, scaffold.ParcelProtoFile, scaffold.ParcelGoFile,
		"ops/nats.conf", "ops/prometheus.yml", "ops/grafana/overview.json",
		"ops/grafana/provisioning/dashboards/hatch.yml", "ops/grafana/provisioning/datasources/prometheus.yml":
		return true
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

func sameSource(a, b []byte) bool {
	return bytes.Equal(a, b) || bytes.Equal(bytes.ReplaceAll(a, []byte("\r\n"), []byte("\n")), b)
}

var errGitHubDrift = errors.New("local sources differ from the generated baseline. Run hatch diff to review changes and use Git directly to publish handwritten work")

func checkGitHubSource(root *os.Root, baseline scaffold.Files) error {
	for name, body := range baseline {
		if name == ".env.example" {
			continue
		}
		actual, err := readDiffFile(root, name)
		if err != nil {
			return errGitHubDrift
		}
		if name == "go.mod" {
			// Tidy adds indirect dependencies. Compare the full module files in
			// the isolated build before any remote changes.
			local, err := modfile.Parse(name, actual, nil)
			if err != nil || local.Module == nil || len(local.Replace) != 0 ||
				modfile.ModulePath(body) != local.Module.Mod.Path {
				return errGitHubDrift
			}
			if pins, err := comparePins(actual, body); err != nil || len(pins) != 0 {
				return errGitHubDrift
			}
		} else if !sameSource(actual, body) {
			return errGitHubDrift
		}
	}
	// A render comparison alone would silently omit newly added source files.
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return errGitHubDrift
		}
		if entry.IsDir() {
			switch name {
			case ".git", ".idea", ".vscode", "bin":
				return fs.SkipDir
			}
			return nil
		}
		if _, generated := baseline[name]; generated || name == "go.sum" || strings.HasPrefix(path.Base(name), ".env") {
			return nil
		}
		switch strings.ToLower(path.Base(name)) {
		case "makefile", "dockerfile", "justfile":
			return errGitHubDrift
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".go", ".mod", ".sum", ".proto", ".sql", ".json", ".yml", ".yaml", ".html", ".js", ".md", ".sh",
			".ts", ".mjs", ".css", ".toml", ".rs", ".py", ".tf", ".graphql":
			return errGitHubDrift
		}
		return nil
	})
}
