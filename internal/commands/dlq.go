package commands

import (
	"context"
	"errors"
	"time"

	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func dlqCmd() *cobra.Command {
	var machine, interactive bool
	cmd := &cobra.Command{
		Use: "dlq", Short: "Inspect native dead-letter queues and review one delivery",
		Long: `Read the local Protoflow dashboard for a SQLite or PostgreSQL message
transport. List counts for the registered inputs. Use --interactive for
a terminal console or --json for tooling. Payloads and raw errors stay private.`,
		Example: `  hatch dlq
  hatch dlq --interactive
  hatch dlq list labels.print --correlation-id parcel-1001 --json
  hatch dlq replay labels.print 42`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if interactive && machine {
				return errors.New("choose --interactive or --json")
			}
			c, err := projectDashboard(cmd.Context(), "", "dlq")
			if err != nil {
				return err
			}
			if interactive {
				return ui.QueueConsole(cmd.Context(), c, terminalOptions(cmd, false).NoMotion)
			}
			result, err := c.Summary(cmd.Context())
			if err != nil {
				return err
			}
			if machine {
				return printJSON(cmd, result)
			}
			cmd.Println(ui.Heading("DEAD LETTERS"))
			cmd.Printf("  %d waiting   ·   %d input topics\n\n", result.Total, len(result.Items))
			for _, q := range result.Items {
				cmd.Printf("  %7d   %s\n", q.Count, q.Topic)
			}
			cmd.Println("\n  hatch dlq list <topic>   ·   hatch dlq -i")
			return nil
		},
	}
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Open the terminal queue console")
	cmd.PersistentFlags().BoolVar(&machine, "json", false, "Print metadata as JSON")
	cmd.AddCommand(dlqListCmd(&machine), dlqReplayCmd(&machine))
	return cmd
}

func dlqListCmd(machine *bool) *cobra.Command {
	var id, message, correlation string
	var limit, offset int
	cmd := &cobra.Command{
		Use: "list <topic>", Short: "Read the newest failed deliveries, optionally matching one identifier",
		Example: `  hatch dlq list labels.print --limit 20 --offset 0
  hatch dlq list labels.print --correlation-id parcel-1001
  hatch dlq list labels.print --id 42 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := queues.Query{Topic: args[0], Limit: limit, Offset: offset}
			switch {
			case cmd.Flags().Changed("id"):
				query.Key, query.Value = "id", id
			case cmd.Flags().Changed("message-id"):
				query.Key, query.Value = "message_id", message
			case cmd.Flags().Changed("correlation-id"):
				query.Key, query.Value = "correlation_id", correlation
			}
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
	f.StringVar(&id, "id", "", "Exact decimal queue row ID")
	f.StringVar(&message, "message-id", "", "Exact message ID")
	f.StringVar(&correlation, "correlation-id", "", "Exact request correlation ID")
	cmd.MarkFlagsMutuallyExclusive("id", "message-id", "correlation-id")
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
