package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

type receiptRef struct {
	path, requestID string
	scope           string
	sequence        uint64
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
	if len(values) != 1 || !scaffold.ValidRequestID(values[0]) || a.display(values[0]) != values[0] {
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
	if a.transactional {
		original := reply.header.Values("Hatch-Submission-ID")
		if len(original) != 1 || !scaffold.ValidRequestID(original[0]) || a.display(original[0]) != original[0] {
			return receiptRef{}, errors.New("missing or invalid Hatch-Submission-ID on the write")
		}
		ref.requestID = original[0]
	}
	return ref, nil
}

type operationRecord struct {
	ID          string  `json:"id"`
	Correlation string  `json:"correlation_id"`
	State       string  `json:"state"`
	Scope       string  `json:"scope"`
	Sequence    *uint64 `json:"sequence"`
}

func (op operationRecord) terminal() bool { return op.State == "applied" || op.State == "rejected" }

// A replay has its own HTTP request ID. The original submission ID is the
// stable identifier carried by the queued command and its receipt.
func (a *localAPI) operation(reply localResponse) (receiptRef, error) {
	target, err := reply.recordPath("/operations")
	if err != nil || a.display(target) != target {
		return receiptRef{}, errors.New("the API did not return a valid operation location")
	}
	write, err := a.writeID(reply)
	if err != nil {
		return receiptRef{}, err
	}
	original := reply.header.Values("Hatch-Submission-ID")
	if len(original) != 1 || !scaffold.ValidRequestID(original[0]) || a.display(original[0]) != original[0] {
		return receiptRef{}, errors.New("missing or invalid Hatch-Submission-ID on the command")
	}
	if events := reply.header.Values("Hatch-Event"); len(events) != 1 || events[0] != "queued" {
		return receiptRef{}, errors.New("the API did not acknowledge the queued command")
	}
	replayed := reply.header.Values("Idempotency-Replayed")
	fresh := reply.code == http.StatusAccepted && len(replayed) == 0 && write == original[0]
	replay := reply.code == http.StatusOK && len(replayed) == 1 && replayed[0] == "true" && write != original[0]
	if !fresh && !replay {
		return receiptRef{}, errors.New("inconsistent operation status, replay marker or submission ID")
	}
	var op operationRecord
	if json.Unmarshal(reply.body, &op) != nil || op.Correlation != original[0] ||
		!operationScope.MatchString(op.Scope) || reply.scope != "" && reply.scope != op.Scope ||
		op.Sequence == nil || *op.Sequence == 0 || op.State != "pending" && (!replay || !op.terminal()) {
		return receiptRef{}, errors.New("invalid or mismatched command acknowledgement")
	}
	return receiptRef{path: target, requestID: original[0], scope: op.Scope, sequence: *op.Sequence}, nil
}

func (a *localAPI) operationReceipt(ctx context.Context, ref *receiptRef) (localResponse, error) {
	return a.pollReceipt(ctx, ref.path, func(reply localResponse) (bool, error) {
		if reply.code != http.StatusAccepted && reply.code != http.StatusOK {
			return false, nil // A queued operation already exists. Even a 404 is terminal.
		}
		var op operationRecord
		if json.Unmarshal(reply.body, &op) != nil || !scaffold.ValidRecordID(op.ID) || "/operations/"+op.ID != ref.path ||
			!scaffold.ValidRequestID(op.Correlation) || a.display(op.Correlation) != op.Correlation ||
			ref.requestID != "" && op.Correlation != ref.requestID {
			return false, errors.New("operation receipt does not match the record or submission ID")
		}
		if ids := reply.header.Values("X-Request-ID"); len(ids) != 0 &&
			(len(ids) != 1 || !scaffold.ValidRequestID(ids[0]) || ids[0] == op.Correlation || a.display(ids[0]) != ids[0]) {
			return false, errors.New("invalid request ID on operation receipt")
		}
		if op.Scope != "" {
			if !operationScope.MatchString(op.Scope) || ref.scope != "" && op.Scope != ref.scope {
				return false, errors.New("operation receipt has a different scope")
			}
			ref.scope = op.Scope
		}
		if op.Sequence != nil {
			if *op.Sequence == 0 || ref.sequence != 0 && *op.Sequence != ref.sequence {
				return false, errors.New("operation receipt has a different sequence")
			}
			ref.sequence = *op.Sequence
		}
		pending := reply.code == http.StatusAccepted
		if pending && op.State != "pending" || !pending && !op.terminal() {
			return false, errors.New("operation receipt state does not match HTTP status")
		}
		// Pin the first verified correlation even when resuming by ID alone.
		ref.requestID = op.Correlation
		return pending, nil
	})
}

// The GET has its own request ID. Compare against the original POST and
// verify the actual record before printing anything from the response body.
func (a *localAPI) readReceipt(ctx context.Context, ref receiptRef) (localResponse, error) {
	if a.display(ref.path) != ref.path || a.display(ref.requestID) != ref.requestID ||
		ref.requestID != "" && !scaffold.ValidRequestID(ref.requestID) {
		return localResponse{}, errors.New("invalid receipt identifiers")
	}
	var reply localResponse
	var err error
	id, operation := strings.CutPrefix(ref.path, "/operations/")
	if operation {
		if !scaffold.ValidRecordID(id) {
			return localResponse{}, errors.New("invalid operation ID")
		}
		reply, err = a.operationReceipt(ctx, &ref)
	} else {
		reply, err = a.receipt(ctx, ref.path)
	}
	if err != nil {
		return localResponse{}, fmt.Errorf("read the receipt again with %s: %w", ref.command(), err)
	}
	if reply.code != http.StatusOK {
		return localResponse{}, fmt.Errorf("receipt returned HTTP %d, check again with %s", reply.code, ref.command())
	}
	if operation {
		return reply, nil
	}
	var record struct {
		ID          string `json:"id"`
		Correlation string `json:"correlation_id"`
	}
	if json.Unmarshal(reply.body, &record) != nil || !scaffold.ValidRecordID(record.ID) || !strings.HasSuffix(ref.path, "/"+record.ID) {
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
		Short:   "Wait for an existing order, job or operation without submitting it again",
		Long:    "Read an existing receipt. Use the original POST's X-Request-ID or a replay's Hatch-Submission-ID. Orders and examples retry 404 responses. Operations retry only pending 202 responses.",
		Example: "  hatch receipt /orders/abc --request-id req-123\n  hatch receipt job_1 --timeout 1m -i\n  hatch receipt /operations/op_1 --request-id req-1",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			if cmd.Flags().Changed("request-id") && !scaffold.ValidRequestID(id) {
				return errors.New("use the original X-Request-ID or Hatch-Submission-ID")
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			target, err := p.ReceiptPath(args[0])
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			a, err := projectAPI(ctx, dir, p)
			if err != nil {
				return err
			}
			reply, err := a.readReceipt(ctx, receiptRef{path: target, requestID: id})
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
