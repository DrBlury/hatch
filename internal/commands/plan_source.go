package commands

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

// planSource keeps --from and its optional integrity pin identical across the
// readers. A missing or empty CI variable must not disable verification.
type planSource struct {
	path, pin string
}

func (s *planSource) flags(cmd *cobra.Command, help string) {
	f := cmd.Flags()
	f.StringVar(&s.path, "from", "", help+" or use example:NAME from hatch examples")
	f.StringVar(&s.pin, "sha256", "", "Check the complete --from ZIP against a trusted SHA-256 digest")
	cmd.PreRunE = func(*cobra.Command, []string) error {
		switch {
		case f.Changed("from") && strings.TrimSpace(s.path) == "":
			return errors.New("pass a recipe or bundle path to --from")
		case f.Changed("sha256") && !s.archive():
			return errors.New("--sha256 requires --from with a Hatch .zip bundle")
		case f.Changed("sha256") && s.pin == "":
			return errors.New("pass a SHA-256 digest or omit --sha256")
		}
		return nil
	}
}

const examplePrefix = "example:"

func (s planSource) recipe() (scaffold.Project, error) {
	if id, ok := strings.CutPrefix(s.path, examplePrefix); ok {
		return examples.Project(id)
	}
	return scaffold.LoadProject(s.path)
}

func (s planSource) archive() bool {
	return !strings.HasPrefix(s.path, examplePrefix) && strings.EqualFold(filepath.Ext(s.path), ".zip")
}

func (s planSource) open(ctx context.Context) (bundle.Document, error) {
	return bundle.Open(ctx, s.path, s.pin)
}

func (s planSource) initProject(cmd *cobra.Command) (scaffold.Project, error) {
	if !s.archive() {
		return s.recipe()
	}
	d, err := s.open(cmd.Context())
	if err != nil {
		return scaffold.Project{}, err
	}
	set, err := checkContracts(cmd.Context(), "", d.Project)
	if err != nil {
		return scaffold.Project{}, fmt.Errorf("cannot regenerate the bundled recipe: %w", err)
	}
	cmd.Printf("  Verified bundle   ·   %s   ·   %s\n  SHA-256   %s\n", contractCount(d.Summary.Routes, "route"), contractCount(d.Summary.Topics, "topic"), d.Summary.SHA256)
	if changes := d.Differences(set.openAPI, set.asyncAPI); len(changes) != 0 {
		cmd.PrintErrf("Warning: %s differs from a fresh render. Only the recipe is regenerated. Keep the original checkout for manual edits.\n", strings.Join(changes, ", "))
	}
	return d.Project, nil
}

// An independent recipe check compares the unmodified render with every
// published contract. It requires no checkout and makes no live requests.
func (s planSource) contracts(ctx context.Context) (contractSet, error) {
	if !s.archive() {
		p, err := s.recipe()
		if err != nil {
			return contractSet{}, err
		}
		return checkContracts(ctx, "", p)
	}
	d, err := s.open(ctx)
	if err != nil {
		return contractSet{}, err
	}
	set, err := checkContracts(ctx, "", d.Project)
	if err != nil {
		return contractSet{}, err
	}
	if changes := d.Differences(set.openAPI, set.asyncAPI); len(changes) != 0 {
		return contractSet{}, fmt.Errorf("the bundle is valid but the recipe renders different bytes for %s. Check manual edits and Hatch versions", strings.Join(changes, ", "))
	}
	return set, nil
}
