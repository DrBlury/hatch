package commands

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
	"golang.org/x/mod/modfile"
)

type diffReport struct {
	Changed      []string         `json:"changed"`
	Missing      []string         `json:"missing"`
	Skipped      []string         `json:"skipped"`
	Dependencies []dependencyDiff `json:"dependencies"`
}

type dependencyDiff struct {
	Module    string `json:"module"`
	Current   string `json:"current"`
	Generated string `json:"generated"`
	Replaced  bool   `json:"replaced,omitempty"`
}

func diffCmd() *cobra.Command {
	var file string
	var machine bool
	cmd := &cobra.Command{
		Use: "diff", Short: "Compare this service with a fresh render of hatch.yaml", Args: cobra.NoArgs,
		Long: `Review changes before upgrading. Local edits and missing files are expected.
Hatch reads only generated paths and hatch.yaml, ignoring .env, go.sum and CRLF
differences. For go.mod only APIWeaver and Protoflow pins are compared.
Hatch skips links, special files, files over 16 MiB, unreadable files and an
invalid go.mod. The recipe must be a readable regular file up to 16 MiB.
No files are written. Use --file to print one fresh file for a manual merge.`,
		Example: "  hatch diff\n  hatch diff --json\n  hatch diff --file api/api.yml",
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := diffRoot()
			if err != nil {
				return err
			}
			defer func() { _ = root.Close() }()
			data, err := readDiffFile(root, scaffold.Manifest)
			if err != nil {
				return errors.New("hatch.yaml must be a readable regular file up to 16 MiB")
			}
			p, err := scaffold.DecodeProject(data)
			if err != nil {
				return errors.New("cannot decode hatch.yaml, check the recipe")
			}
			plan, err := p.Render()
			if err != nil {
				return errors.New("cannot render hatch.yaml, check the recipe")
			}
			delete(plan, scaffold.Manifest)
			delete(plan, ".env")
			delete(plan, "go.sum")
			if cmd.Flags().Changed("file") {
				fresh, ok := plan[filepath.ToSlash(file)]
				if !ok {
					return errors.New("pass a generated project-relative path to --file")
				}
				_, err := cmd.OutOrStdout().Write(fresh)
				return err
			}
			report := compareRender(root, plan)
			if machine {
				return printJSON(cmd, report)
			}
			report.print(cmd)
			return nil
		},
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print the comparison as JSON")
	cmd.Flags().StringVar(&file, "file", "", "Print only the freshly generated file at this project-relative path")
	cmd.MarkFlagsMutuallyExclusive("json", "file")
	return cmd
}

// Unlike findProjectRoot, this also works when go.mod or the registry is missing.
func diffRoot() (*os.Root, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, scaffold.Manifest)); err == nil {
			return os.OpenRoot(dir)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("cannot inspect hatch.yaml")
		}
		if _, err := os.Lstat(filepath.Join(dir, "go.mod")); !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return nil, errors.New("run hatch diff inside a service containing hatch.yaml")
		}
		dir = filepath.Dir(dir)
	}
}

// Root confines reads to the project. Reject links inside the root too, even
// if they point at another local file (e.g. .env).
func readDiffFile(root *os.Root, name string) ([]byte, error) {
	const limit = 16 << 20
	unsafeFile := errors.New("cannot safely compare file")
	// Render always returns slash-separated, project-relative paths.
	for i, ch := range name {
		if ch != '/' {
			continue
		}
		info, err := root.Lstat(name[:i])
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, unsafeFile
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, unsafeFile
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, unsafeFile
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, unsafeFile
	}
	return data, err
}

func compareRender(root *os.Root, plan scaffold.Files) diffReport {
	report := diffReport{Changed: []string{}, Missing: []string{}, Skipped: []string{}, Dependencies: []dependencyDiff{}}
	normalize := func(data []byte) []byte {
		return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	for _, name := range plan.Names() {
		current, err := readDiffFile(root, name)
		missing := errors.Is(err, os.ErrNotExist)
		if err != nil && !missing {
			report.Skipped = append(report.Skipped, name)
			continue
		}
		if !missing && bytes.Equal(current, plan[name]) {
			continue
		}
		if name == "go.mod" {
			pins, err := comparePins(current, plan[name])
			if err != nil {
				report.Skipped = append(report.Skipped, name)
				continue
			}
			report.Dependencies = pins
			if !missing && len(pins) == 0 {
				continue
			}
		} else if !missing && bytes.Equal(normalize(current), normalize(plan[name])) {
			continue
		}
		if missing {
			report.Missing = append(report.Missing, name)
		} else {
			report.Changed = append(report.Changed, name)
		}
	}
	return report
}

// go mod tidy can change most of go.mod. Compare only the generated libraries
// and never copy local replacement targets into the report.
func comparePins(current, generated []byte) ([]dependencyDiff, error) {
	local, err := modfile.Parse("go.mod", current, nil)
	if err != nil {
		return nil, err
	}
	fresh, err := modfile.Parse("go.mod", generated, nil)
	if err != nil {
		return nil, err
	}
	version := func(f *modfile.File, path string) string {
		for _, dep := range f.Require {
			if dep.Mod.Path == path {
				return dep.Mod.Version
			}
		}
		return ""
	}
	changes := []dependencyDiff{}
	for _, path := range []string{"github.com/drblury/apiweaver", "github.com/drblury/protoflow"} {
		pin := dependencyDiff{Module: path, Current: version(local, path), Generated: version(fresh, path)}
		if pin.Generated == "" {
			continue
		}
		for _, r := range local.Replace {
			if r.Old.Path == path && (r.Old.Version == "" || r.Old.Version == pin.Current) {
				pin.Replaced = true
			}
		}
		if pin.Replaced || pin.Current != pin.Generated {
			changes = append(changes, pin)
		}
	}
	return changes, nil
}

func (r diffReport) print(cmd *cobra.Command) {
	if len(r.Changed)+len(r.Missing)+len(r.Skipped) == 0 {
		cmd.Println("Generated files match this Hatch version.")
		return
	}
	cmd.Printf("%d changed   ·   %d missing   ·   %d skipped\n", len(r.Changed), len(r.Missing), len(r.Skipped))
	for _, name := range r.Changed {
		cmd.Println("  changed   " + name)
	}
	for _, name := range r.Missing {
		cmd.Println("  missing   " + name)
	}
	for _, name := range r.Skipped {
		cmd.Println("  skipped   " + name)
	}
	for _, pin := range r.Dependencies {
		note := ""
		if pin.Replaced {
			note = " (replacement active)"
			if pin.Current == pin.Generated {
				cmd.Printf("  %s   %s%s\n", pin.Module, pin.Generated, note)
				continue
			}
		}
		cmd.Printf("  %s   %s → %s%s\n", pin.Module, cmp.Or(pin.Current, "missing"), pin.Generated, note)
	}
	cmd.Println("\nPreview a fresh file with hatch diff --file <path>")
}
