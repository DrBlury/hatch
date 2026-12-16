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
	var inputs, outputs []string
	var dry, interactive bool
	cmd := &cobra.Command{
		Use: "add [handler-name]", Short: "Create and register an event handler", Args: cobra.MaximumNArgs(1),
		Long:    "Run the handler independently for each input event. Separate topics with commas or repeat a flag. Each successful result goes to every output in order. A retry can repeat an earlier publication.",
		Example: "  hatch add\n  hatch add Relay --type json --consume orders.web,orders.shop --publish stock.reserve,audit.orders\n  hatch add Receipt --consume orders.paid --proto-type example.com/shop/pb.Receipt",
		RunE: func(cmd *cobra.Command, args []string) error {
			h.Consume, h.Publish = strings.Join(inputs, ","), strings.Join(outputs, ",")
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
			return editProject(cmd, h.EditSources(), dry, h.Add)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&h.Type, "type", "t", "proto", "Handler type ("+strings.Join(scaffold.HandlerKinds, ", ")+")")
	f.StringArrayVarP(&inputs, "consume", "c", nil, "Incoming topics or CloudEvents types, separated by commas")
	f.StringArrayVarP(&outputs, "publish", "p", nil, "Output topics in publication order, separated by commas")
	f.StringVar(&h.ProtoType, "proto-type", "", "ParcelScan for the bundled contract or a qualified Go message type (defaults to structpb.Struct)")
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the handler wizard")
	f.BoolVar(&dry, "dry-run", false, "Preview changes without writing")
	complete(cmd, "type", scaffold.HandlerKinds)
	complete(cmd, "proto-type", []string{scaffold.ParcelType})
	return cmd
}
