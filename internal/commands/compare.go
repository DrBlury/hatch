package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/spf13/cobra"
)

func compareBundlesCmd(machine *bool) *cobra.Command {
	var basePin, nextPin string
	var check, html bool
	cmd := &cobra.Command{
		Use:   "compare <baseline.zip> <candidate.zip>",
		Short: "Review HTTP, schema and event changes between two verified bundles",
		Long: `Read two local Hatch ZIPs without a checkout, extraction or network access.
Use --check in CI to fail on risks or changes requiring review. Additions and
informational changes alone pass. A clean report does not prove compatibility.
Run client and behavior tests before release.`,
		Example: `  hatch bundle compare released.zip proposed.zip
  hatch bundle compare released.zip proposed.zip --json --check
  hatch bundle compare released.zip proposed.zip --html > review.html
  hatch bundle compare a.zip b.zip --base-sha256 "$OLD" --candidate-sha256 "$NEW"`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("base-sha256") && basePin == "" || cmd.Flags().Changed("candidate-sha256") && nextPin == "" {
				return errors.New("pass a SHA-256 digest for each supplied pin or omit the flag")
			}
			if html && *machine {
				return errors.New("choose only one output format, --json or --html")
			}
			ctx := cmd.Context()
			base, err := bundle.Open(ctx, args[0], basePin)
			if err != nil {
				return fmt.Errorf("baseline: %w", err)
			}
			next, err := bundle.Open(ctx, args[1], nextPin)
			if err != nil {
				return fmt.Errorf("candidate: %w", err)
			}
			report, err := bundle.Compare(ctx, base, next)
			if err != nil {
				return err
			}
			switch {
			case html:
				page, err := report.HTML()
				if err != nil {
					return err
				}
				if _, err = fmt.Fprint(cmd.OutOrStdout(), page); err != nil {
					return err
				}
			case *machine:
				if err := printJSON(cmd, report); err != nil {
					return err
				}
			default:
				showComparison(cmd, report)
			}
			if check && report.NeedsReview {
				return errors.New("contract comparison needs review")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&html, "html", false, "Write a printable offline HTML report to standard output")
	cmd.Flags().BoolVar(&check, "check", false, "Exit nonzero on risks or changes requiring review, after writing the report")
	cmd.Flags().StringVar(&basePin, "base-sha256", "", "Pin the complete baseline ZIP to a trusted SHA-256")
	cmd.Flags().StringVar(&nextPin, "candidate-sha256", "", "Pin the complete candidate ZIP to a trusted SHA-256")
	return cmd
}

func showComparison(cmd *cobra.Command, r bundle.Comparison) {
	cmd.Printf("CONTRACT REVIEW   /   %s → %s\n", terminalField(r.Baseline.Project), terminalField(r.Candidate.Project))
	cmd.Printf("  Baseline    %s\n  Candidate   %s\n", r.Baseline.SHA256, r.Candidate.SHA256)
	if r.Identical {
		cmd.Println("\nThe verified ZIPs are byte-for-byte identical.")
		return
	}
	n := r.Counts
	cmd.Printf("\n  %d at risk   ·   %d to review   ·   %d added   ·   %d informational\n", n.Risk, n.Review, n.Added, n.Info)
	last := ""
	for _, v := range r.Changes {
		if last != v.Level {
			last = v.Level
			cmd.Printf("\n%s\n", strings.ToUpper(last))
		}
		cmd.Printf("  %s   ·   %s\n    %s\n", terminalField(v.Target), v.Code, terminalField(v.Detail))
	}
	if r.Omitted > 0 {
		cmd.Printf("\n%d more changes counted. Review the original contracts for the full diff.\n", r.Omitted)
	}
	cmd.Println("\nCheck the original contracts and run your client tests. Handler behavior is outside this review.")
}
