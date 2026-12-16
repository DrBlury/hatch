package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const tracePoll = 500 * time.Millisecond

var (
	traceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)
	errTraceEmpty  = errors.New("no matching events in recent history, check the submission ID. Older events may have expired or the service may have restarted")
	errTraceReset  = errors.New("the trace window expired or the service restarted, run hatch trace again for a fresh snapshot")
)

// Keep the same fields and order as a filtered Protoflow dashboard export.
type traceEvent struct {
	Instance      string    `json:"instance,omitempty"`
	ID            string    `json:"id"`
	At            time.Time `json:"at"`
	Kind          string    `json:"kind"`
	Handler       string    `json:"handler"`
	Topic         string    `json:"topic"`
	MessageID     string    `json:"message_id"`
	CorrelationID string    `json:"correlation_id"`
	DurationMS    float64   `json:"duration_ms"`
}

type traceSnapshot struct {
	CapturedAt time.Time    `json:"captured_at"`
	Items      []traceEvent `json:"items"`
}

func traceCmd() *cobra.Command {
	var follow, machine bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "trace <correlation-id>", Args: cobra.ExactArgs(1),
		Short:   "Follow a request through the local Protoflow dashboard",
		Long:    "Read a request's recent event history, oldest first. Use the original X-Request-ID or a replay's Hatch-Submission-ID. A match means that events were recorded. Check the receipt for the business outcome.",
		Example: "  hatch trace req-123\n  hatch trace order:1042 --follow --timeout 15s\n  hatch trace req-123 --json > trace.json",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 || timeout > 5*time.Minute {
				return errors.New("choose a positive --timeout of at most 5m")
			}
			if !traceIDPattern.MatchString(args[0]) {
				return errors.New("use a non-secret request ID of 1–256 letters, digits, dots, underscores, colons or hyphens, starting with a letter or digit")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			client, err := projectTrace(ctx, args[0])
			if err != nil {
				return err
			}
			snapshot, err := client.run(ctx, cmd.OutOrStdout(), follow, machine)
			if err != nil {
				return err
			}
			if machine {
				if err = printJSON(cmd, snapshot); err != nil {
					return err
				}
			}
			if len(snapshot.Items) == 0 {
				return errTraceEmpty
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Watch for new events until the timeout")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Second, "Maximum time to read or follow this trace (up to 5m)")
	cmd.Flags().BoolVar(&machine, "json", false, "Export one dashboard-compatible JSON snapshot after polling")
	return cmd
}

func (c *traceClient) run(ctx context.Context, out io.Writer, follow, machine bool) (traceSnapshot, error) {
	var snapshot traceSnapshot
	var previous traceEvent
	for {
		items, err := c.read(ctx)
		if err != nil {
			// A follow window can end during a poll. Export only the last
			// complete snapshot. A separate network timeout still fails.
			if follow && snapshot.Items != nil && errors.Is(err, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return snapshot, nil
			}
			return traceSnapshot{}, err
		}
		// Event IDs are local to a process or database. Require overlap with the last
		// observation before appending anything from a new window.
		first := 0
		if previous.ID != "" {
			first = slices.Index(items, previous) + 1
			if first == 0 {
				return traceSnapshot{}, errTraceReset
			}
		}
		if !machine {
			if snapshot.Items == nil {
				title := "UTC   ·   oldest first"
				if follow {
					title += "   ·   following"
				}
				if _, err := fmt.Fprintf(out, "TRACE   /   %s\n%s\n", c.id, title); err != nil {
					return traceSnapshot{}, err
				}
			}
			for _, event := range items[first:] {
				if err := event.write(out); err != nil {
					return traceSnapshot{}, err
				}
			}
		}
		snapshot = traceSnapshot{CapturedAt: time.Now().UTC(), Items: items}
		if !follow {
			return snapshot, nil
		}
		if len(items) != 0 {
			previous = items[len(items)-1]
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return snapshot, nil
			}
			return traceSnapshot{}, ctx.Err()
		case <-time.After(tracePoll):
		}
	}
}

func (e traceEvent) write(out io.Writer) error {
	topic := e.Topic
	if topic == "" {
		topic = "—"
	}
	if e.Handler != "" {
		topic += "   ·   " + e.Handler
	}
	if e.Instance != "" {
		topic += "   ·   " + e.Instance
	}
	message := ""
	if e.MessageID != "" {
		message = "   ·   message " + e.MessageID
	}
	_, err := fmt.Fprintf(out, "\n  %s   %-9s   %s\n                            #%s   ·   %.3f ms%s\n",
		e.At.Format("2006-01-02 15:04:05.000"), strings.ToUpper(e.Kind), topic, e.ID, e.DurationMS, message)
	return err
}
