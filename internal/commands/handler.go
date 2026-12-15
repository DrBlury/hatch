package commands

import (
	"errors"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewHandlerCmd() *cobra.Command {
	var h scaffold.Handler
	var dry, interactive bool
	cmd := &cobra.Command{
		Use: "add [handler-name]", Short: "Create and register an event handler", Args: cobra.MaximumNArgs(1),
		Example: "  hatch add\n  hatch add Relay --type json --consume events.new --publish events.received\n  hatch add Receipt --consume orders.paid --proto-type example.com/shop/pb.Receipt",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				h.Name = args[0]
			}
			if interactive || (!cmd.Flags().Changed("interactive") && (h.Name == "" || h.Consume == "") && ui.Interactive()) {
				if !ui.Interactive() {
					return errors.New("interactive setup needs a terminal, or provide a handler name and --consume")
				}
				var err error
				h, err = ui.Add(h, terminalOptions(cmd, dry))
				if err != nil {
					return err
				}
			}
			if err := h.Validate(); err != nil {
				return err
			}
			return editProject(cmd, []string{"handlers"}, dry, h.Add)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&h.Type, "type", "t", "proto", "Handler type ("+strings.Join(scaffold.HandlerKinds, ", ")+")")
	f.StringVarP(&h.Consume, "consume", "c", "", "Incoming topic or CloudEvents type")
	f.StringVarP(&h.Publish, "publish", "p", "", "Forward successful events to this topic")
	f.StringVar(&h.ProtoType, "proto-type", "", "Qualified Go message type (defaults to structpb.Struct)")
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the handler wizard")
	f.BoolVar(&dry, "dry-run", false, "Preview changes without writing")
	complete(cmd, "type", scaffold.HandlerKinds)
	return cmd
}
