package commands

import (
	"errors"
	"strings"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

func bundleCmd() *cobra.Command {
	var machine bool
	var expected, from string
	report := func(cmd *cobra.Command, action string, summary bundle.Summary) error {
		if machine {
			return printJSON(cmd, summary)
		}
		cmd.Printf("%s   /   %s\n", summary.Project, action)
		cmd.Printf("  %s   ·   %s   ·   %s   ·   %s\n", terminalField(summary.Path), contractCount(summary.Files, "file"), contractCount(summary.Routes, "route"), contractCount(summary.Topics, "topic"))
		cmd.Printf("  SHA-256   %s\n", summary.SHA256)
		return nil
	}
	cmd := &cobra.Command{
		Use: "bundle <path.zip>", Short: "Export checked contracts and client examples for a teammate or CI",
		Example: "  hatch bundle ../service.zip\n  hatch bundle ../service.zip --json\n  hatch bundle service.zip --from examples/fulfillment.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var dir string
			var p scaffold.Project
			var err error
			if cmd.Flags().Changed("from") {
				if from == "" {
					return errors.New("pass a YAML recipe path to --from")
				}
				if strings.HasPrefix(from, examplePrefix) {
					p, err = (planSource{path: from}).recipe()
				} else {
					p, err = bundle.ReadRecipe(from)
				}
			} else {
				dir, err = findProjectRoot()
				if err == nil {
					p, err = bundle.ReadProject(dir)
				}
			}
			if err != nil {
				return err
			}
			set, err := checkContracts(cmd.Context(), dir, p)
			if err != nil {
				return err
			}
			result, err := bundle.Write(cmd.Context(), args[0], p, set.openAPI, set.asyncAPI)
			if err != nil {
				return err
			}
			return report(cmd, "BUNDLE CREATED", result)
		},
	}
	verify := &cobra.Command{
		Use: "verify <path.zip>", Short: "Verify a bundle offline without a service checkout or extraction",
		Example: "  hatch bundle verify service.zip\n  hatch bundle verify service.zip --sha256 \"$EXPECTED_SHA256\" --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("sha256") && expected == "" {
				return errors.New("pass a SHA-256 digest or omit --sha256")
			}
			result, err := bundle.Verify(cmd.Context(), args[0], expected)
			if err != nil {
				return err
			}
			return report(cmd, "BUNDLE VERIFIED", result)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "Build from a YAML recipe or example:NAME without creating a checkout")
	cmd.PersistentFlags().BoolVar(&machine, "json", false, "Print the bundle summary or comparison as JSON")
	verify.Flags().StringVar(&expected, "sha256", "", "Check the complete ZIP against a trusted SHA-256 digest")
	cmd.AddCommand(verify, compareBundlesCmd(&machine))
	return cmd
}
