package commands

import (
	"errors"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewHandlerCmd() *cobra.Command {
	var h scaffold.Handler
	var inputs, outputs []string
	var dry, interactive bool
	cmd := &cobra.Command{
		Use: "add [handler-name]", Short: "Create and register an event handler", Args: cobra.MaximumNArgs(1),
		Long:    "Run the handler independently for each input event. Separate topics with commas or repeat a flag. Each successful result goes to every output in order. Shared and Kubernetes targets commit all outputs together. Other transports may repeat earlier publications.",
		Example: "  hatch add\n  hatch add Relay --type json --consume orders.web,orders.shop --publish stock.reserve,audit.orders\n  hatch add Audit --type json --consume orders.paid --subscription audit\n  hatch add Notify --consume shipping.notify --deliver-http\n  hatch add Charge --consume orders.charge --recipient billing --delivery-action charge-v1 --delivery-fields id=order_id,amount=price.cents --delivery-policy idempotent\n  hatch add Receipt --consume orders.paid --proto-type example.com/shop/pb.Receipt",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("recipient") && h.Recipient == "" {
				return errors.New("supply a recipient name, for example --recipient billing")
			}
			if cmd.Flags().Changed("delivery-fields") && h.DeliveryFields == "" {
				return errors.New("supply output=input.path pairs or omit --delivery-fields to send the full object")
			}
			if cmd.Flags().Changed("delivery-attempts") && h.DeliveryAttempts == 0 {
				return errors.New("choose 1–16 attempts")
			}
			if h.Recipient != "" && cmd.Flags().Changed("deliver-http") && !h.DeliverHTTP {
				return errors.New("remove --recipient to disable HTTPS delivery")
			}
			h.DeliverHTTP = h.SendsHTTP()
			if h.DeliverHTTP && !cmd.Flags().Changed("type") {
				h.Type = "json"
			}
			if cmd.Flags().Changed("subscription") && h.Subscription == "" {
				return errors.New("choose a subscription name such as audit, or omit --subscription to share one queue")
			}
			h.Consume, h.Publish = strings.Join(inputs, ","), strings.Join(outputs, ",")
			if len(args) > 0 {
				h.Name = args[0]
			}
			if interactive || (!cmd.Flags().Changed("interactive") && (h.Name == "" || h.Consume == "") && ui.Interactive()) {
				if !ui.Interactive() {
					return errors.New("interactive setup needs a terminal, or provide a handler name and --consume")
				}
				var err error
				opts := terminalOptions(cmd, dry)
				if _, p, e := currentProject(); e == nil {
					opts.Current = &p
				}
				h, err = ui.Add(h, opts)
				if err != nil {
					return err
				}
			}
			if err := h.Validate(); err != nil {
				return err
			}
			if err := editProject(cmd, h.EditSources(), dry, h.Add); err != nil {
				return err
			}
			if h.Subscription != "" && !dry {
				cmd.Printf("Publish to %s. Inspect and recover %s independently. Declare all subscriptions before traffic.\n", h.Consume, strings.Join(h.DeliveryInputs(), ", "))
			}
			if h.Recipient != "" && !dry {
				r, _ := h.DeliverySettings()
				cmd.Printf("HTTPS delivery to %s   ·   %s   ·   up to %d send(s) before review\n", r.Recipient, r.Policy, r.Attempts)
				if r.Fields == "" {
					cmd.Println("Review the full JSON object before enabling this route. Use --delivery-fields to restrict outgoing data.")
				}
				if r.Policy == "review" {
					cmd.Println("A missing reply requires review before another POST. Inspect the ledger with hatch deliveries list " + h.DeliveryInputs()[0] + ".")
				} else {
					cmd.Println("Confirm the recipient stores Idempotency-Key atomically with its effect.")
				}
				if _, p, err := currentProject(); err == nil && p.Operations() != "replay" {
					cmd.Println(reviewAccessNote)
				}
				prefix := serviceconfig.RecipientPrefix(h.Recipient)
				cmd.Printf("Set %s_URL and %s_TOKEN for the worker. Kubernetes users can run hatch cluster --recipient %s.\n", prefix, prefix, h.Recipient)
			} else if h.DeliverHTTP && !dry {
				cmd.Println("HTTPS delivery requires a recipient that deduplicates Idempotency-Key. Review the payload before enabling it.")
				cmd.Println("Set HATCH_DELIVERY_URL and HATCH_DELIVERY_TOKEN for the worker. Kubernetes reads the hatch-recipient Secret. See README.md.")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&h.Type, "type", "t", "proto", "Handler type ("+strings.Join(scaffold.HandlerKinds, ", ")+")")
	f.StringArrayVarP(&inputs, "consume", "c", nil, "Incoming topics or CloudEvents types, separated by commas")
	f.StringVar(&h.Subscription, "subscription", "", "Receive an independent copy per input, shared by replicas of this name (shared or Kubernetes)")
	f.StringArrayVarP(&outputs, "publish", "p", nil, "Output topics in publication order, separated by commas")
	f.StringVar(&h.ProtoType, "proto-type", "", "ParcelScan for the bundled contract or a qualified Go message type (defaults to structpb.Struct)")
	f.BoolVar(&h.DeliverHTTP, "deliver-http", false, "Deliver a JSON input over HTTPS with a stable key. Requires a recipient that deduplicates Idempotency-Key")
	f.StringVar(&h.Recipient, "recipient", "", "Send JSON to a named HTTPS recipient using a separate worker credential")
	f.StringVar(&h.DeliveryAction, "delivery-action", "", "Stable recipient action used in the delivery key (default post)")
	f.StringVar(&h.DeliveryFields, "delivery-fields", "", "Only send these output=input.path pairs, separated by commas (default full object)")
	f.StringVar(&h.DeliveryPolicy, "delivery-policy", "", "review (default) or idempotent if the recipient deduplicates retries")
	f.IntVar(&h.DeliveryAttempts, "delivery-attempts", 0, "Maximum POST attempts before review (1–16, also subject to queue limits)")
	f.StringVar(&h.DeliveryTimeout, "delivery-timeout", "", "Per-request timeout between 100ms and 5s (default 5s)")
	f.BoolVar(&h.DeliveryLookup, "delivery-lookup", false, "Check acceptance by key with a GET before any resend to a compatible recipient")
	complete(cmd, "delivery-policy", []string{"review", "idempotent"})
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the handler wizard")
	f.BoolVar(&dry, "dry-run", false, "Preview changes without writing")
	complete(cmd, "type", scaffold.HandlerKinds)
	complete(cmd, "proto-type", []string{scaffold.ParcelType})
	return cmd
}
