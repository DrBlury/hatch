package commands

import (
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

func scenariosCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{
		Use: "scenarios [name]", Short: "Explore runnable business workflows with durable command processing",
		Args: cobra.MaximumNArgs(1), ValidArgs: scaffold.ScenarioNames(),
		Example: "  hatch scenarios\n  hatch scenarios inventory\n  hatch init shop --scenario inventory --profile backend --up",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				if machine {
					return printJSON(cmd, scaffold.Scenarios)
				}
				cmd.Println("HATCH   /   BUSINESS SCENARIOS")
				for _, s := range scaffold.Scenarios {
					cmd.Printf("\n  %-18s  %s\n  %s\n", s.Name, s.Title, s.Description)
				}
				cmd.Println("\n  hatch scenarios inventory\n  hatch init warehouse --scenario inventory --profile backend --up")
				return nil
			}
			p, err := scaffold.ScenarioProject(args[0], "local")
			if err != nil {
				return err
			}
			s := p.ScenarioInfo()
			if machine {
				return printJSON(cmd, s)
			}
			cmd.Printf("%s   /   %s\n\n  %s\n\n", s.Name, s.Title, s.Description)
			cmd.Printf("  POST %[1]s/{scope}/commands/validate   Check input without writing\n  POST %[1]s/{scope}/commands            Queue on %[2]s\n  GET  /operations/{id}                    Read a receipt\n  GET  %[1]s/{scope}                     Read current state\n  GET  %[1]s/{scope}/history             See accepted commands in order\n\n", p.ScenarioPath(), p.ScenarioTopic())
			cmd.Println("  Native development with SQLite and an in-process channel")
			cmd.Printf("  hatch init demo --scenario %s --dev\n\n", s.Name)
			cmd.Println("  Or start a PostgreSQL and JetStream stack with Docker Compose")
			cmd.Printf("  hatch init demo --scenario %s --profile backend --up\n\n", s.Name)
			cmd.Println("  From a second terminal or after startup")
			cmd.Println("  cd demo")
			cmd.Println("  hatch contracts --live")
			cmd.Println("  hatch exercise")
			return nil
		},
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print the scenario catalog as JSON")
	return cmd
}
