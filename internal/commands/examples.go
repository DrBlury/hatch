package commands

import (
	"strings"

	"github.com/drblury/hatch/examples"
	"github.com/spf13/cobra"
)

func examplesCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{
		Use: "examples [name]", Short: "Browse built-in recipes or print one as YAML",
		Example: "  hatch examples\n  hatch examples parcel-scans > scans.yaml\n  hatch init --from example:parcel-scans",
		Args:    cobra.MaximumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
			var out []string
			if len(args) == 0 {
				for _, item := range examples.List() {
					if strings.HasPrefix(item.ID, prefix) {
						out = append(out, item.ID+"\t"+item.Title)
					}
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if machine {
					p, err := examples.Project(args[0])
					if err != nil {
						return err
					}
					return printJSON(cmd, p)
				}
				raw, err := examples.Read(args[0])
				if err != nil {
					return err
				}
				_, err = cmd.OutOrStdout().Write(raw)
				return err
			}
			entries := examples.List()
			if machine {
				return printJSON(cmd, entries)
			}
			cmd.Println("HATCH   /   BUILT-IN EXAMPLES")
			for _, r := range entries {
				cmd.Printf("  %-16s  %s  ·  %s\n", r.ID, r.Title, r.Stack)
			}
			cmd.Println("\n  hatch examples parcel-scans\n  hatch init --from example:parcel-scans")
			return nil
		},
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print the catalog or one resolved recipe as JSON")
	return cmd
}
