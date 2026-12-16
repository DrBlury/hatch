// Package queues contains the operator-facing metadata shared by the Hatch
// CLI and terminal. Its models deliberately cannot hold a payload or token.
package queues

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/drblury/protoflow/transport"
)

// Service is a local Protoflow dashboard session. A false CanReplay is final
// even if the running service allows another user to replay.
type Service interface {
	Summary(context.Context, Lookup) (Summary, error)
	List(context.Context, Query) (Page, error)
	Replay(context.Context, string, Entry) error
	CanReplay() bool
	SafeLookup(string) bool
	CanTrace(string) bool
	Timeline(context.Context, string) ([]Step, error)
}

// Count is a registered input on the shared SQL message transport.
type Count struct {
	Topic string `json:"topic"`
	Count int64  `json:"count"`
}

// Summary keeps every subscribed input, including topics with zero matches.
// An unfiltered response keeps the original wire format.
type Summary struct {
	Filter map[string]string `json:"filter,omitempty"`
	Items  []Count           `json:"items"`
	Total  int64             `json:"total"`
}

// Step records a completed action on one physical topic. Keep the display
// sequence process-local. A refresh replaces the entire previous snapshot.
type Step struct {
	ID                              string
	At                              time.Time
	Kind, Topic, Handler, MessageID string
}

type Entry struct {
	ID            string    `json:"id"`
	MessageID     string    `json:"message_id"`
	CorrelationID string    `json:"correlation_id"`
	FailedAt      time.Time `json:"failed_at"`
	RetryCount    int       `json:"retry_count"`
	Revision      string    `json:"revision,omitempty"`
}

// Lookup describes a single exact identifier across all subscribed topics.
type Lookup struct {
	Key   string
	Value string
}

type Query struct {
	Topic  string
	Key    string
	Value  string
	Limit  int
	Offset int
}

// Page follows the dashboard's Export page format. Total counts all matches
// on this topic, not just those in Items.
type Page struct {
	CapturedAt time.Time         `json:"captured_at"`
	Topic      string            `json:"topic"`
	Filter     map[string]string `json:"filter"`
	Offset     int               `json:"offset"`
	Limit      int               `json:"limit"`
	Total      int64             `json:"total"`
	Items      []Entry           `json:"items"`
}

var (
	ErrChanged      = errors.New("the delivery changed after review, inspect the queue again")
	ErrReadOnly     = errors.New("this checkout cannot replay, use a replay-enabled service with a separate operator credential")
	ErrMissing      = errors.New("that delivery is no longer waiting on this topic, refresh the queue and check the trace")
	ErrUnconfirmed  = errors.New("replay was not confirmed, inspect the queue and trace before deciding whether to retry")
	ErrUnreviewable = errors.New("this entry has no review revision, check the message identifiers and the service’s Protoflow version")
	topicName       = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	revision        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func Topic(value string) bool         { return len(value) <= 256 && topicName.MatchString(value) }
func ValidRevision(value string) bool { return revision.MatchString(value) }

func RowID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func (q Query) Validate() error {
	if !Topic(q.Topic) {
		return errors.New("use the exact input topic shown by hatch dlq")
	}
	if q.Limit < 1 || q.Limit > 100 || q.Offset < 0 || q.Offset > 1_000_000 {
		return errors.New("use --limit 1–100 and --offset 0–1000000")
	}
	return (Lookup{Key: q.Key, Value: q.Value}).Validate()
}

func (q Lookup) Validate() error {
	switch q.Key {
	case "":
		if q.Value == "" {
			return nil
		}
	case "id":
		if RowID(q.Value) {
			return nil
		}
		return errors.New("use the positive decimal queue ID shown on the delivery")
	case "message_id", "correlation_id":
		if q.Value != "" && (transport.DeadLetterFilter{MessageID: q.Value}).Valid() {
			return nil
		}
	}
	return errors.New("use one complete, non-secret identifier of 1–256 visible ASCII characters without spaces")
}

// Matches uses exact strings throughout, including IDs above 2^53.
func (q Query) Matches(e Entry) bool {
	switch q.Key {
	case "id":
		return q.Value == e.ID
	case "message_id":
		return q.Value == e.MessageID
	case "correlation_id":
		return q.Value == e.CorrelationID
	default:
		return q.Key == "" && q.Value == ""
	}
}

// Reviewed verifies the same metadata the operator can see. A legacy
// response or a redacted identity can be inspected but never submitted.
func (e Entry) Reviewed(topic string) bool {
	if !RowID(e.ID) || !ValidRevision(e.Revision) || e.MessageID == "" || e.FailedAt.IsZero() || e.RetryCount < 0 {
		return false
	}
	id, _ := strconv.ParseInt(e.ID, 10, 64)
	row := transport.DeadLetter{ID: id, MessageID: e.MessageID, CorrelationID: e.CorrelationID, FailedAt: e.FailedAt, RetryCount: e.RetryCount}
	return e.Revision == row.Revision(topic)
}
