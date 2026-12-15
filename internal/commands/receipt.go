package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// APIWeaver allows periods and colons in trusted trace identifiers. A record
// ID, by contrast, must be one safe path segment.
var safeRequestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type receiptRef struct {
	path, requestID string
}

func (ref receiptRef) command() string {
	cmd := "hatch receipt " + ref.path
	if ref.requestID != "" {
		cmd += " --request-id " + ref.requestID
	}
	return cmd
}

// Only use identifiers that are safe to print in a recovery command. Reject
// an echoed credential even when it happens to be a syntactically valid ID.
func (a *localAPI) writeID(reply localResponse) (string, error) {
	values := reply.header.Values("X-Request-ID")
	if len(values) != 1 || !safeRequestID.MatchString(values[0]) || a.display(values[0]) != values[0] {
		return "", errors.New("missing or invalid X-Request-ID on the write")
	}
	return values[0], nil
}

func (a *localAPI) submission(reply localResponse, base string, allowLegacy bool) (receiptRef, error) {
	target, err := reply.recordPath(base)
	if err != nil || a.display(target) != target {
		return receiptRef{}, errors.New("the API did not return a valid receipt location")
	}
	ref := receiptRef{path: target}
	events := reply.header.Values("Hatch-Event")
	if len(events) == 0 && allowLegacy && len(reply.header.Values("X-Request-ID")) == 0 {
		// Older services provided only a receipt ID.
		return ref, nil
	}
	if len(events) != 1 || events[0] != "published" {
		return receiptRef{}, errors.New("the API did not confirm event publication")
	}
	ref.requestID, err = a.writeID(reply)
	if err != nil {
		return receiptRef{}, err
	}
	return ref, nil
}

// The GET has its own request ID. Compare against the original POST and
// verify the actual record before printing anything from the response body.
func (a *localAPI) readReceipt(ctx context.Context, ref receiptRef) (localResponse, error) {
	if a.display(ref.path) != ref.path || a.display(ref.requestID) != ref.requestID {
		return localResponse{}, errors.New("invalid receipt identifiers")
	}
	reply, err := a.receipt(ctx, ref.path)
	if err != nil {
		return localResponse{}, fmt.Errorf("read the receipt again with %s: %w", ref.command(), err)
	}
	if reply.code != http.StatusOK {
		return localResponse{}, fmt.Errorf("receipt returned HTTP %d, check again with %s", reply.code, ref.command())
	}
	var record struct {
		ID          string `json:"id"`
		Correlation string `json:"correlation_id"`
	}
	if json.Unmarshal(reply.body, &record) != nil || !safeLocalID.MatchString(record.ID) || !strings.HasSuffix(ref.path, "/"+record.ID) {
		return localResponse{}, errors.New("the receipt does not match the record ID")
	}
	if ref.requestID != "" && ref.requestID != record.Correlation {
		return localResponse{}, errors.New("the receipt does not match the submission request ID")
	}
	return reply, nil
}

func receiptCmd() *cobra.Command {
	var id string
	var headers bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "receipt <id-or-path>", Args: cobra.ExactArgs(1),
		Short:   "Wait for an existing order or job without submitting it again",
		Long:    "Read an existing receipt from the local service. Supply the original POST's X-Request-ID to verify the event correlation. Only 404 responses are retried.",
		Example: "  hatch receipt /orders/abc --request-id req-123\n  hatch receipt job_1 --timeout 1m -i",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			if cmd.Flags().Changed("request-id") && !safeRequestID.MatchString(id) {
				return errors.New("use the X-Request-ID of the original submission")
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if !p.Submissions() {
				return errors.New("this service has no order or job receipts")
			}
			prefix := submissionPath(p) + "/"
			key := strings.TrimPrefix(args[0], prefix)
			if !safeLocalID.MatchString(key) {
				return fmt.Errorf("use a record ID or a %s<id> path", prefix)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			a, err := projectAPI(ctx, dir, p)
			if err != nil {
				return err
			}
			reply, err := a.readReceipt(ctx, receiptRef{path: prefix + key, requestID: id})
			if err != nil {
				return err
			}
			if headers {
				a.showHeaders(cmd, reply)
			}
			return a.printReply(cmd, reply)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Second, "Maximum time to poll for a receipt")
	cmd.Flags().StringVar(&id, "request-id", "", "Require this original submission ID in the receipt's correlation_id")
	cmd.Flags().BoolVarP(&headers, "include", "i", false, "Show response status and selected headers")
	return cmd
}
