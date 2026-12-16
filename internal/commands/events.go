package commands

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

func eventsCmd() *cobra.Command {
	var from, example string
	var machine, check, write, dry bool
	cmd := &cobra.Command{
		Use: "events", Short: "Explore event topics and export or check AsyncAPI", Args: cobra.NoArgs,
		Example: "  hatch events\n  hatch events --example orders.created | hatch try orders.created\n  hatch events --from examples/fulfillment.yaml --json\n  hatch events --check\n  hatch events --write --dry-run",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("example") && example == "" {
				return errors.New("pass a topic to --example")
			}
			if dry && !write {
				return errors.New("use --dry-run with --write")
			}
			if write {
				return editProject(cmd, nil, dry, scaffold.WriteEvents)
			}
			var dir string
			if from == "" {
				var err error
				dir, err = findProjectRoot()
				if err != nil {
					return err
				}
				from = filepath.Join(dir, scaffold.Manifest)
			}
			p, err := scaffold.LoadProject(from)
			if err != nil {
				return err
			}
			plan, err := p.Render()
			if err != nil {
				return err
			}
			if check {
				if err := scaffold.CheckEvents(dir, plan); err != nil {
					return err
				}
				if !machine && example == "" {
					cmd.Println("✓ AsyncAPI, publishers and handler registrations")
					return nil
				}
			}
			raw := plan[scaffold.AsyncAPIFile]
			if machine {
				_, err = cmd.OutOrStdout().Write(raw)
				return err
			}
			var doc scaffold.EventReport
			if err := json.Unmarshal(raw, &doc); err != nil {
				return err
			}
			if example != "" {
				data, err := doc.Example(example)
				if err != nil {
					return err
				}
				return printJSON(cmd, data)
			}
			cmd.Printf("%s   /   EVENTS\n%s   ·   %d topics   ·   %d operations\n", p.ProjectName, p.Transport, len(doc.Channels), len(doc.Operations))
			if len(doc.Channels) == 0 {
				cmd.Println("\n  Add a handler with hatch add Worker --type json --consume jobs.in")
			}
			var sample string
			for _, name := range doc.Topics() {
				cmd.Println("\n  " + name)
				if op, ok := doc.Operations["send."+name]; ok {
					cmd.Printf("    send      %s\n", strings.Join(op.Sources, ", "))
					if inputs := doc.Upstream(name); len(inputs) > 0 {
						cmd.Printf("    from      %s\n", strings.Join(inputs, ", "))
					}
				}
				if op, ok := doc.Operations["receive."+name]; ok {
					cmd.Printf("    receive   handler %s (%s)\n", op.Handler, op.Kind)
					if outputs := doc.Destinations(name); len(outputs) > 0 {
						cmd.Printf("    forward   %s\n", strings.Join(outputs, ", "))
					}
					if sample == "" && dir != "" {
						if _, err := doc.TryInput(name); err == nil {
							sample = name
						}
					}
				}
			}
			if sample != "" {
				cmd.Printf("\n  hatch try %s --example\n", sample)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "Read a recipe without creating a service")
	cmd.Flags().StringVar(&example, "example", "", "Print a sample JSON payload for one topic")
	cmd.Flags().BoolVar(&machine, "json", false, "Print the complete AsyncAPI 3 document")
	cmd.Flags().BoolVar(&check, "check", false, "Fail if the embedded document, publishers or registrations have drifted")
	cmd.Flags().BoolVar(&write, "write", false, "Replace the generated AsyncAPI document from hatch.yaml")
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Preview the files --write would change")
	cmd.MarkFlagsMutuallyExclusive("from", "check", "write")
	cmd.MarkFlagsMutuallyExclusive("json", "write", "example")
	return cmd
}
