package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/ui"
	"github.com/drblury/protoflow/transport/postgres"
	"github.com/spf13/cobra"
)

var interruptionReasons = []string{"investigation", "fault-fixed", "dependency-restored", "duplicate-checked", "unsafe-delivery", "release-approved"}

func interruptionsCmd() *cobra.Command {
	var machine bool
	var limit, offset int
	root := &cobra.Command{
		Use: "interruptions [topic]", Short: "Review lost leases and held PostgreSQL deliveries", Args: cobra.MaximumNArgs(1),
		Long:    "Read protected metadata from the local service. A lost lease can mean a crashed worker, a stalled node or a connection failure. Hold or release one reviewed revision. For individual sign-in use the web console.",
		Example: "  hatch interruptions\n  hatch interruptions orders.paid.pfsub.billing --json\n  hatch interruptions hold orders.paid.pfsub.billing 42 --confirm <revision> --reason investigation",
		RunE: func(cmd *cobra.Command, args []string) error {
			topic := ""
			if len(args) != 0 {
				topic = args[0]
				if !queues.Topic(topic) {
					return errors.New("use the exact input from hatch events")
				}
			}
			if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
				return errors.New("use --limit 1–100 and --offset 0–1000000")
			}
			c, err := projectDashboard(cmd.Context(), "", "interruptions")
			if err != nil {
				return err
			}
			p, err := c.interruptions(cmd.Context(), topic, limit, offset)
			if err != nil {
				return err
			}
			if machine {
				return printJSON(cmd, p)
			}
			cmd.Println(ui.Heading("INTERRUPTED DELIVERIES"))
			cmd.Printf("  %d unsettled   ·   %d held\n", p.Total, p.Held)
			if p.Total == 0 {
				cmd.Println("  No interrupted work on the selected inputs.")
			}
			for _, d := range p.Items {
				cmd.Printf("\n  %s  #%d   ·   %s   ·   %d lost leases, %d consecutive\n", d.Topic, d.ID, d.State, d.Interruptions, d.Consecutive)
				age := max(time.Since(d.CreatedAt), 0).Truncate(time.Second)
				cmd.Printf("  Created %s   ·   age %s   ·   %d reported failures\n", d.CreatedAt.UTC().Format(time.RFC3339), age, d.RetryCount)
				for i, lost := range d.RecentInterruptions {
					label := "          "
					if i == 0 {
						label = "Last loss "
					}
					cmd.Printf("  %s%s\n", label, lost.UTC().Format(time.RFC3339Nano))
				}
				if d.MessageID != "" {
					cmd.Printf("  Message %s\n", terminalField(d.MessageID))
				}
				if d.CorrelationID != "" {
					cmd.Printf("  Correlation %s\n", terminalField(d.CorrelationID))
				}
				if c.CanReplay() {
					action := "hold"
					reason := "investigation"
					if d.State == "held" || d.State == "hold_requested" {
						action, reason = "release", "fault-fixed"
					}
					cmd.Printf("  After review   hatch interruptions %s --confirm %s --reason %s -- %s %d\n", action, d.Revision, reason, d.Topic, d.ID)
				}
			}
			if !c.CanReplay() && p.Total > 0 {
				cmd.Println("\n  Read only. Ask a replay operator to review the affected delivery.")
			}
			if int64(offset+len(p.Items)) < p.Total && offset+limit <= 1000000 {
				cmd.Printf("\n  Next page    --offset %d\n", offset+limit)
			}
			return nil
		},
	}
	root.PersistentFlags().BoolVar(&machine, "json", false, "Print only reviewed metadata as JSON")
	root.Flags().IntVar(&limit, "limit", 25, "Rows per page (1–100)")
	root.Flags().IntVar(&offset, "offset", 0, "Skip this many matching rows")
	for _, action := range []string{"hold", "release"} {
		var confirm, reason string
		sub := &cobra.Command{
			Use: action + " <topic> <queue-id>", Args: cobra.ExactArgs(2), Short: map[string]string{
				"hold":    "Pause future attempts without interrupting an active transaction",
				"release": "Allow the reviewed message to run again after resolving the cause",
			}[action],
			RunE: func(cmd *cobra.Command, args []string) error {
				if !queues.Topic(args[0]) || !queues.RowID(args[1]) || !queues.ValidRevision(confirm) || !slices.Contains(interruptionReasons, reason) {
					return errors.New("inspect hatch interruptions first, then supply the exact topic, queue ID, --confirm revision and --reason")
				}
				c, err := projectDashboard(cmd.Context(), "", "interruptions")
				if err != nil {
					return err
				}
				state, err := c.reviewInterruption(cmd.Context(), args[0], args[1], action, confirm, reason)
				if err != nil {
					return err
				}
				if machine {
					return printJSON(cmd, map[string]string{"topic": args[0], "id": args[1], "state": state})
				}
				cmd.Printf("✓ %s #%s   ·   %s\n", args[0], args[1], state)
				if state == "hold_requested" {
					cmd.Println("  A live worker can finish. Refresh the queue before taking another action.")
				}
				if state == "released" {
					cmd.Println("  Eligible to resume. Check the original request for completion.")
				}
				return nil
			},
		}
		sub.Flags().StringVar(&confirm, "confirm", "", "Exact revision from hatch interruptions")
		sub.Flags().StringVar(&reason, "reason", "", "Audit reason (investigation, fault-fixed, dependency-restored, duplicate-checked, unsafe-delivery, release-approved)")
		complete(sub, "reason", interruptionReasons)
		root.AddCommand(sub)
	}
	return root
}

func (c *traceClient) interruptions(ctx context.Context, topic string, limit, offset int) (postgres.InterruptionPage, error) {
	var p postgres.InterruptionPage
	q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if topic != "" {
		if !queues.Topic(topic) || c.sensitive(topic) {
			return p, errQueueResponse
		}
		q.Set("topic", topic)
	}
	if err := c.getQueue(ctx, "/api/interruptions?"+q.Encode(), &p); err != nil {
		return postgres.InterruptionPage{}, err
	}
	if p.Items == nil || len(p.Items) > limit || p.Total < int64(len(p.Items)) || p.Held < 0 || p.Held > p.Total {
		return postgres.InterruptionPage{}, errQueueResponse
	}
	seen := map[int64]bool{}
	for _, d := range p.Items {
		if seen[d.ID] || !c.validInterruption(d, topic) {
			return postgres.InterruptionPage{}, errQueueResponse
		}
		seen[d.ID] = true
	}
	return p, nil
}

func (c *traceClient) validInterruption(d postgres.Interruption, topic string) bool {
	if d.ID < 1 || !queues.Topic(d.Topic) || topic != "" && topic != d.Topic || !queues.ValidRevision(d.Revision) {
		return false
	}
	if !slices.Contains([]string{"available", "leased", "held", "hold_requested"}, d.State) || d.CreatedAt.IsZero() || d.LastInterruptedAt.IsZero() {
		return false
	}
	if d.Interruptions < 1 || d.Consecutive < 0 || d.Consecutive > d.Interruptions || d.RetryCount < 0 || int64(len(d.RecentInterruptions)) != min(d.Interruptions, 8) || !d.LastInterruptedAt.Equal(d.RecentInterruptions[0]) {
		return false
	}
	for _, when := range d.RecentInterruptions {
		if when.IsZero() {
			return false
		}
	}
	for _, v := range []string{d.Topic, d.MessageID, d.CorrelationID, d.Revision} {
		if v != "" && (len(v) > 256 || c.sensitive(v)) {
			return false
		}
	}
	return true
}

func (c *traceClient) reviewInterruption(ctx context.Context, topic, id, action, revision, reason string) (string, error) {
	if !c.CanReplay() {
		return "", queues.ErrReadOnly
	}
	if !queues.Topic(topic) || !queues.RowID(id) || !queues.ValidRevision(revision) || !slices.Contains(interruptionReasons, reason) || !slices.Contains([]string{"hold", "release"}, action) || c.sensitive(topic) || c.sensitive(revision) {
		return "", errors.New("review the current interruption before submitting a decision")
	}
	q := url.Values{"topic": {topic}, "revision": {revision}}
	path := "/api/interruptions/" + id + "/" + action + "?" + q.Encode()
	data, status, err := c.dashboardWithReason(ctx, http.MethodPost, path, c.operator, nil, reason)
	unknown := errors.New("decision unconfirmed. Refresh hatch interruptions and check operator audit before trying again")
	if err != nil {
		return "", unknown
	}
	switch status {
	case http.StatusOK:
		var reply struct{ ID, Topic, State string }
		if !jsonutil.ValidDocument(data) || json.Unmarshal(data, &reply) != nil || reply.ID != id || reply.Topic != topic {
			return "", unknown
		}
		if action == "hold" && (reply.State == "held" || reply.State == "hold_requested") || action == "release" && reply.State == "released" {
			return reply.State, nil
		}
		return "", unknown
	case 400, 501:
		return "", errors.New("service does not support this review, check its version and audit reason")
	case 401, 403:
		return "", errQueueDenied
	case 404, 409, 412:
		return "", fmt.Errorf("delivery changed, committed or unavailable (HTTP %d). Refresh hatch interruptions", status)
	default:
		return "", unknown
	}
}
