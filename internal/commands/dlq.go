package commands

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

type queueLookupFlags struct {
	id, message, correlation string
}

func (l *queueLookupFlags) bind(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&l.id, "id", "", "Exact decimal queue row ID")
	f.StringVar(&l.message, "message-id", "", "Exact message ID")
	f.StringVar(&l.correlation, "correlation-id", "", "Exact request correlation ID")
	cmd.MarkFlagsMutuallyExclusive("id", "message-id", "correlation-id")
}

func (l *queueLookupFlags) selection(cmd *cobra.Command) queues.Lookup {
	switch {
	case cmd.Flags().Changed("id"):
		return queues.Lookup{Key: "id", Value: l.id}
	case cmd.Flags().Changed("message-id"):
		return queues.Lookup{Key: "message_id", Value: l.message}
	case cmd.Flags().Changed("correlation-id"):
		return queues.Lookup{Key: "correlation_id", Value: l.correlation}
	default:
		return queues.Lookup{}
	}
}

func dlqCmd() *cobra.Command {
	var search queueLookupFlags
	var machine, interactive bool
	cmd := &cobra.Command{
		Use: "dlq", Short: "Inspect native dead-letter queues and review one delivery",
		Long: `Read the local Protoflow dashboard for a SQLite or PostgreSQL message
transport. Check all registered inputs with one exact ID. Use --interactive for
a terminal console or --json for tooling. Payloads and raw errors stay private.`,
		Example: `  hatch dlq
  hatch dlq --correlation-id parcel-1001
  hatch dlq --interactive
  hatch dlq list labels.print --correlation-id parcel-1001 --json
  hatch dlq replay labels.print 42`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			lookup := search.selection(cmd)
			if err := lookup.Validate(); err != nil {
				return err
			}
			if interactive && machine {
				return errors.New("choose --interactive or --json")
			}
			c, err := projectDashboard(cmd.Context(), "", "dlq")
			if err != nil {
				return err
			}
			if interactive {
				if lookup.Key != "" && !c.SafeLookup(lookup.Value) {
					return errors.New("use only non-secret identifiers to look up a delivery")
				}
				return ui.QueueConsole(cmd.Context(), c, terminalOptions(cmd, false).NoMotion, lookup)
			}
			result, err := c.Summary(cmd.Context(), lookup)
			if err != nil {
				return err
			}
			if machine {
				return printJSON(cmd, result)
			}
			cmd.Println(ui.Heading("DEAD LETTERS"))
			inputs := "input topics"
			if len(result.Items) == 1 {
				inputs = "input topic"
			}
			if lookup.Key != "" {
				noun := "matches"
				if result.Total == 1 {
					noun = "match"
				}
				cmd.Printf("  %d %s   ·   %d %s   ·   %s = %s\n\n", result.Total, noun, len(result.Items), inputs, lookup.Key, lookup.Value)
			} else {
				cmd.Printf("  %d waiting   ·   %d %s\n\n", result.Total, len(result.Items), inputs)
			}
			for _, q := range result.Items {
				cmd.Printf("  %7d   %s\n", q.Count, q.Topic)
			}
			if lookup.Key == "" {
				cmd.Println("\n  hatch dlq list <topic>   ·   hatch dlq -i")
			} else {
				cmd.Printf("\n  hatch dlq list <topic> --%s <value>   ·   hatch dlq -i\n", strings.ReplaceAll(lookup.Key, "_", "-"))
			}
			return nil
		},
	}
	search.bind(cmd)
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Open the terminal queue console")
	cmd.PersistentFlags().BoolVar(&machine, "json", false, "Print metadata as JSON")
	cmd.AddCommand(dlqListCmd(&machine), dlqReplayCmd(&machine))
	return cmd
}

func dlqListCmd(machine *bool) *cobra.Command {
	var search queueLookupFlags
	var limit, offset int
	cmd := &cobra.Command{
		Use: "list <topic>", Short: "Read the newest failed deliveries, optionally matching one identifier",
		Example: `  hatch dlq list labels.print --limit 20 --offset 0
  hatch dlq list labels.print --correlation-id parcel-1001
  hatch dlq list labels.print --id 42 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lookup := search.selection(cmd)
			query := queues.Query{Topic: args[0], Limit: limit, Offset: offset, Key: lookup.Key, Value: lookup.Value}
			if err := query.Validate(); err != nil {
				return err
			}
			c, err := projectDashboard(cmd.Context(), "", "dlq")
			if err != nil {
				return err
			}
			page, err := c.List(cmd.Context(), query)
			if err != nil {
				return err
			}
			if *machine {
				return printJSON(cmd, page)
			}
			cmd.Println(ui.Heading("DEAD LETTERS   /   " + page.Topic))
			cmd.Printf("  %d shown   ·   %d matching   ·   offset %d\n", len(page.Items), page.Total, page.Offset)
			for _, entry := range page.Items {
				showDelivery(cmd, entry)
			}
			if len(page.Items) > 0 {
				cmd.Printf("\n  Review one   hatch dlq replay -- %s %s\n", page.Topic, page.Items[0].ID)
			}
			if next := offset + len(page.Items); next <= 1_000_000 && int64(next) < page.Total {
				cmd.Printf("  Next page    --offset %d\n", next)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.IntVar(&limit, "limit", 20, "Entries per page (1–100)")
	f.IntVar(&offset, "offset", 0, "Matching entries to skip (0–1000000)")
	search.bind(cmd)
	return cmd
}

func showDelivery(cmd *cobra.Command, e queues.Entry) {
	cmd.Printf("\n  #%s   ·   %s   ·   retries %d\n", e.ID, e.FailedAt.UTC().Format(time.RFC3339Nano), e.RetryCount)
	for _, field := range []struct{ name, value string }{{"Message", e.MessageID}, {"Correlation", e.CorrelationID}} {
		value := field.value
		if value == "" {
			value = "unavailable"
		}
		cmd.Printf("    %-12s  %s\n", field.name, value)
	}
}

func readDelivery(ctx context.Context, c queues.Service, q queues.Query) (queues.Entry, error) {
	page, err := c.List(ctx, q)
	if err != nil {
		return queues.Entry{}, err
	}
	if len(page.Items) != 1 {
		return queues.Entry{}, queues.ErrMissing
	}
	if !page.Items[0].Reviewed(q.Topic) {
		return queues.Entry{}, queues.ErrUnreviewable
	}
	return page.Items[0], nil
}

func dlqReplayCmd(machine *bool) *cobra.Command {
	var confirm string
	cmd := &cobra.Command{
		Use: "replay <topic> <queue-id>", Short: "Preview one delivery, or replay it with an explicit reviewed revision",
		Long: `Read the selected row without moving it. To request a single replay, provide
the reviewed 64-character revision using --confirm. A successful move does
not prove processing. Inspect the trace and check business effects separately.`,
		Example: `  hatch dlq replay labels.print 42
  hatch dlq replay labels.print 42 --confirm "$REVIEWED_REVISION"`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := queues.Query{Topic: args[0], Key: "id", Value: args[1], Limit: 1}
			if err := q.Validate(); err != nil {
				return err
			}
			apply := cmd.Flags().Changed("confirm")
			if apply && !queues.ValidRevision(confirm) {
				return errors.New("use the complete revision from a reviewed queue entry")
			}
			c, err := projectDashboard(cmd.Context(), "", "dlq")
			if err != nil {
				return err
			}
			if apply && !c.CanReplay() {
				return queues.ErrReadOnly
			}
			e, err := readDelivery(cmd.Context(), c, q)
			if err != nil {
				return err
			}
			state := "preview"
			if apply {
				if e.Revision != confirm {
					return queues.ErrChanged
				}
				if err := c.Replay(cmd.Context(), q.Topic, e); err != nil {
					return err
				}
				state = "replayed"
			}
			if *machine {
				return printJSON(cmd, struct {
					State string       `json:"state"`
					Topic string       `json:"topic"`
					Entry queues.Entry `json:"entry"`
				}{state, q.Topic, e})
			}
			showReplay(cmd, state, q.Topic, e, c.CanReplay())
			return nil
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "Submit one replay only if this exact reviewed revision still matches")
	return cmd
}

func showReplay(cmd *cobra.Command, state, topic string, e queues.Entry, canReplay bool) {
	if state == "replayed" {
		cmd.Println(ui.Heading("RETURNED TO QUEUE   /   " + topic))
		showDelivery(cmd, e)
		cmd.Println("\n  Confirm the business outcome separately.")
		if traceIDPattern.MatchString(e.CorrelationID) {
			cmd.Println("  hatch trace " + e.CorrelationID + " --follow")
		}
		return
	}
	cmd.Println(ui.Heading("PREVIEW   /   " + topic))
	showDelivery(cmd, e)
	cmd.Printf("    Revision      %s\n\n", e.Revision)
	cmd.Println("  No message moved. Fix the cause and check for repeated effects.")
	if canReplay {
		cmd.Printf("  After review, replay once with\n  hatch dlq replay --confirm %s -- %s %s\n", e.Revision, topic, e.ID)
	} else {
		cmd.Println("  Read only. Share the review with an authorized operator.")
	}
}
