package commands

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

const deliveriesPath = "/api/hatch/deliveries/"

var (
	errDeliveryUnavailable = errors.New("use a shared or Kubernetes service with a named recipient and --operations read or replay")
	errDeliveryMetadata    = errors.New("invalid delivery metadata, check the selected service and dashboard port")
	errDeliveryUnknown     = errors.New("review outcome unknown. Inspect the ledger and the recipient before deciding whether to retry")
	errDeliveryChanged     = errors.New("this delivery changed. Review the current record before acting")
)

func deliveriesCmd() *cobra.Command {
	var machine bool
	root := &cobra.Command{
		Use: "deliveries", Short: "Inspect named HTTPS deliveries and resolve an uncertain handoff",
		Long:    "Read the protected Protoflow dashboard on loopback. Use a recipient's idempotency key and body digest to check its outcome. Confirm acceptance or authorize one additional attempt only after independent verification. Neither review action sends a request or replays a dead letter.",
		Example: "  hatch deliveries list orders.charge --waiting\n  hatch deliveries show orders.charge <id>\n  hatch deliveries confirm orders.charge <id> --confirm <revision> --ticket OPS-47",
	}
	root.PersistentFlags().BoolVar(&machine, "json", false, "Print delivery metadata as JSON")
	var waiting bool
	var limit, offset int
	var correlation string
	list := &cobra.Command{
		Use: "list <topic>", Short: "List named deliveries for one input, newest updates first", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			topic := args[0]
			if err := (queues.Query{Topic: topic, Limit: limit, Offset: offset}).Validate(); err != nil {
				return err
			}
			client, err := projectDashboard(cmd.Context(), "", "deliveries")
			if err != nil {
				return err
			}
			if client.sensitive(topic) {
				return errors.New("use a non-secret delivery topic")
			}
			q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}, "waiting": {strconv.FormatBool(waiting)}}
			if cmd.Flags().Changed("correlation-id") {
				if !client.CanTrace(correlation) {
					return errors.New("choose one non-secret request correlation ID")
				}
				q.Set("correlation_sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(correlation))))
			}
			var page serviceconfig.DeliveryPage
			if err = client.deliveryRequest(cmd.Context(), deliveriesPath+topic+"?"+q.Encode(), nil, &page); err != nil {
				return err
			}
			if page.Topic != topic || page.Items == nil || len(page.Items) > limit {
				return errDeliveryMetadata
			}
			seen := map[string]bool{}
			for _, rec := range page.Items {
				if !client.validHandoff(rec, topic) || seen[rec.ID] || waiting && rec.State == "accepted" || correlation != "" && rec.CorrelationHash != q.Get("correlation_sha256") {
					return errDeliveryMetadata
				}
				seen[rec.ID] = true
			}
			if machine {
				return printJSON(cmd, page)
			}
			cmd.Println(ui.Heading("HTTPS DELIVERIES   /   " + topic))
			if len(page.Items) == 0 {
				cmd.Println("  No matching deliveries.")
			}
			for _, rec := range page.Items {
				cmd.Printf("  %s   ·   %s   ·   %s   ·   attempts %d\n    %s\n", rec.Updated.UTC().Format(time.RFC3339), rec.Recipient, rec.State, rec.Attempts, rec.ID)
			}
			if len(page.Items) > 0 {
				cmd.Printf("\n  Review one   hatch deliveries show -- %s %s\n", topic, page.Items[0].ID)
			}
			if len(page.Items) == limit && offset+limit <= 1_000_000 {
				cmd.Printf("  Next page    --offset %d\n", offset+limit)
			}
			return nil
		},
	}
	list.Flags().BoolVar(&waiting, "waiting", false, "Hide accepted deliveries")
	list.Flags().IntVar(&limit, "limit", 20, "Entries per page (1–100)")
	list.Flags().IntVar(&offset, "offset", 0, "Entries to skip")
	list.Flags().StringVar(&correlation, "correlation-id", "", "Match a request by its correlation ID digest")
	root.AddCommand(list)
	for _, action := range []string{"show", "confirm", "retry"} {
		root.AddCommand(deliveryActionCmd(action, &machine))
	}
	return root
}

func deliveryActionCmd(action string, machine *bool) *cobra.Command {
	var review serviceconfig.DeliveryReview
	cmd := &cobra.Command{
		Use: action + " <topic> <id>", Args: cobra.ExactArgs(2),
		Short: map[string]string{
			"show":    "Read one delivery, its current revision and up to 100 recent events",
			"confirm": "Record verified acceptance. Future queue attempts settle without another POST",
			"retry":   "Authorize one POST after verifying absence and fencing earlier senders",
		}[action],
		RunE: func(cmd *cobra.Command, args []string) error {
			topic, id := args[0], args[1]
			if !queues.Topic(topic) || !serviceconfig.DeliveryID(id) {
				return errors.New("supply an exact input topic and 64-character ID from hatch deliveries list")
			}
			review.Action = action
			if action != "show" && !review.Valid() {
				return errors.New("provide --confirm <reviewed revision> and --ticket <non-secret reference>")
			}
			client, err := projectDashboard(cmd.Context(), "", "deliveries")
			if err != nil {
				return err
			}
			if client.sensitive(topic) || client.sensitive(id) || client.sensitive(review.Ticket) || client.sensitive(review.Revision) {
				return errors.New("use non-secret review identifiers")
			}
			if action != "show" && !client.CanReplay() {
				return queues.ErrReadOnly
			}
			path := deliveriesPath + topic + "/" + id
			var detail serviceconfig.DeliveryDetail
			if err = client.deliveryRequest(cmd.Context(), path, nil, &detail); err != nil {
				return err
			}
			rec := detail.Record
			if !client.validHandoff(rec, topic) || rec.ID != id || len(detail.History) < 1 || len(detail.History) > 100 {
				return errDeliveryMetadata
			}
			for _, e := range detail.History {
				if !e.Valid() || client.sensitive(e.Ticket) {
					return errDeliveryMetadata
				}
			}
			latest := detail.History[0]
			if latest.State != rec.State || latest.Attempts != rec.Attempts || latest.HTTP != rec.HTTP || !latest.At.Equal(rec.Updated) {
				return errDeliveryMetadata
			}
			if action == "show" {
				if *machine {
					return printJSON(cmd, detail)
				}
				cmd.Println(ui.Heading("HTTPS DELIVERY   /   " + topic))
				cmd.Printf("  %s   ·   %s   ·   %s   ·   %s\n", rec.Recipient, rec.Action, rec.Policy, rec.State)
				cmd.Printf("  Provider key   %s\n  Body SHA-256   %s\n  Revision       %s\n", rec.Key, rec.SHA256, rec.Revision)
				for _, e := range detail.History {
					cmd.Printf("  %s   ·   %s   ·   attempt %d", e.At.UTC().Format(time.RFC3339), e.Event, e.Attempts)
					if e.HTTP != 0 {
						cmd.Printf("   ·   HTTP %d", e.HTTP)
					}
					if e.Ticket != "" {
						cmd.Printf("   ·   %s", e.Ticket)
					}
					cmd.Println()
				}
				if rec.State == "approved" {
					cmd.Println("\n  One POST authorized. Check the recipient and original queue entry before replay.")
				} else if rec.State != "accepted" {
					cmd.Println("\n  Check the key and body digest at the recipient. Use confirm only after verified acceptance.")
					cmd.Println("  Use retry only after proving the request had no effect and stopping all earlier senders.")
				}
				return nil
			}
			if rec.Revision != review.Revision || rec.State == "accepted" || rec.State == "approved" && action != "confirm" {
				return errDeliveryChanged
			}
			var updated serviceconfig.DeliveryRecord
			if err = client.deliveryRequest(cmd.Context(), path+"/review", &review, &updated); err != nil {
				return err
			}
			expected := "accepted"
			if action == "retry" {
				expected = "approved"
			}
			if !client.validHandoff(updated, topic) || updated.ID != id || updated.Key != rec.Key || updated.SHA256 != rec.SHA256 || updated.Recipient != rec.Recipient || updated.Policy != rec.Policy || updated.Action != rec.Action || updated.Attempts != rec.Attempts ||
				updated.CorrelationHash != rec.CorrelationHash || updated.HTTP != rec.HTTP ||
				action == "retry" && !updated.ManualRetries || updated.State != expected || updated.Revision == review.Revision {
				return errDeliveryUnknown
			}
			if *machine {
				return printJSON(cmd, updated)
			}
			cmd.Printf("  %s   ·   %s   ·   %s\n", updated.Recipient, updated.State, review.Ticket)
			cmd.Println("  Review saved. If the original is in dead letters, inspect it with hatch dlq before replay.")
			return nil
		},
	}
	if action != "show" {
		cmd.Flags().StringVar(&review.Revision, "confirm", "", "Exact revision from hatch deliveries show")
		cmd.Flags().StringVar(&review.Ticket, "ticket", "", "Non-secret external verification reference, for example OPS-47")
	}
	return cmd
}

func (c *traceClient) validHandoff(r serviceconfig.DeliveryRecord, topic string) bool {
	if !r.Valid() || r.Topic != topic {
		return false
	}
	for _, v := range []string{r.ID, r.Recipient, r.Action, r.Key, r.SHA256, r.CorrelationHash, r.Revision} {
		if c.sensitive(v) {
			return false
		}
	}
	return true
}

func (c *traceClient) deliveryRequest(ctx context.Context, path string, review *serviceconfig.DeliveryReview, out any) error {
	method, credential := http.MethodGet, c.token
	var body []byte
	if review != nil {
		if !c.CanReplay() {
			return queues.ErrReadOnly
		}
		if !review.Valid() {
			return errDeliveryChanged
		}
		method, credential = http.MethodPost, c.operator
		body, _ = json.Marshal(review)
	}
	data, status, err := c.dashboardRequest(ctx, method, path, credential, body)
	if err != nil {
		if review != nil {
			return errDeliveryUnknown
		}
		if errors.Is(err, errTraceResponse) {
			return errDeliveryMetadata
		}
		return err
	}
	switch status {
	case http.StatusOK:
		if !jsonutil.ValidDocument(data) || json.Unmarshal(data, out) != nil {
			if review != nil {
				return errDeliveryUnknown
			}
			return errDeliveryMetadata
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return errQueueDenied
	case http.StatusNotFound:
		return errors.New("named delivery unavailable. Check the topic, ID and running service version")
	case http.StatusPreconditionFailed:
		return errDeliveryChanged
	case http.StatusConflict:
		return errors.New("delivery is active or already resolved. Inspect its current status before acting")
	default:
		if review != nil {
			return errDeliveryUnknown
		}
		return fmt.Errorf("the local dashboard returned HTTP %d", status)
	}
}
