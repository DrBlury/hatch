package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/protoflow/transport"
)

var (
	errQueueResponse    = errors.New("the local dashboard returned invalid queue metadata, check the service version and dashboard port")
	errQueueUnavailable = errors.New("use a service with SQLite or PostgreSQL message delivery and --operations read or replay")
	errQueueDenied      = errors.New("the dashboard denied queue access, check the dedicated operations credentials and restart after rotating them")
)

func (c *traceClient) Timeline(ctx context.Context, id string) ([]queues.Step, error) {
	if !c.CanTrace(id) {
		return nil, errors.New("this request ID cannot be traced from the terminal")
	}
	view := *c
	view.id = id
	records, err := view.read(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]queues.Step, 0, len(records))
	for _, e := range records {
		items = append(items, queues.Step{ID: e.ID, At: e.At, Kind: e.Kind, Topic: e.Topic, Handler: e.Handler, MessageID: e.MessageID})
	}
	return items, nil
}

func (c *traceClient) CanTrace(v string) bool {
	return traceIDPattern.MatchString(v) && !c.sensitive(v)
}

func (c *traceClient) SafeLookup(v string) bool {
	return !c.sensitive(v) && (transport.DeadLetterFilter{MessageID: v}).Valid()
}

func (c *traceClient) CanReplay() bool { return c.operator != "" }

func (c *traceClient) getQueue(ctx context.Context, path string, reply any) error {
	data, status, err := c.dashboard(ctx, http.MethodGet, path, c.token)
	if err != nil {
		if errors.Is(err, errTraceResponse) {
			return errQueueResponse
		}
		return err
	}
	switch status {
	case http.StatusOK:
		if !jsonutil.ValidDocument(data) || json.Unmarshal(data, reply) != nil {
			return errQueueResponse
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return errQueueDenied
	case http.StatusNotImplemented:
		return errQueueUnavailable
	case http.StatusBadRequest:
		return errors.New("the dashboard declined the lookup, check the identifiers or upgrade Protoflow for exact queue search")
	case http.StatusNotFound:
		return errors.New("queue unavailable, check hatch dlq for the registered topics and restart after updating the service")
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return errors.New("the local dashboard is temporarily unavailable, retry later")
	default:
		return fmt.Errorf("the local dashboard returned HTTP %d", status)
	}
}

func (c *traceClient) Summary(ctx context.Context, lookup queues.Lookup) (queues.Summary, error) {
	if err := lookup.Validate(); err != nil {
		return queues.Summary{}, err
	}
	path := "/api/dlq/summary"
	var expected map[string]string
	if lookup.Key != "" {
		if !c.SafeLookup(lookup.Value) {
			return queues.Summary{}, errors.New("use only non-secret identifiers to look up a delivery")
		}
		expected = map[string]string{lookup.Key: lookup.Value}
		path += "?" + (url.Values{lookup.Key: {lookup.Value}}).Encode()
	}
	var raw struct {
		Filter map[string]string
		Items  []struct {
			Topic string
			Count *int64
		}
		Total *int64
	}
	if err := c.getQueue(ctx, path, &raw); err != nil {
		if lookup.Key != "" && errors.Is(err, errQueueUnavailable) {
			return queues.Summary{}, errors.New("cross-topic search requires an updated Protoflow SQL service, try hatch dlq list <topic> instead")
		}
		return queues.Summary{}, err
	}
	// A previous dashboard or stale response must never turn a failed
	// search into an apparently successful unfiltered result.
	if raw.Items == nil || raw.Total == nil || !maps.Equal(expected, raw.Filter) {
		return queues.Summary{}, errQueueResponse
	}
	out := queues.Summary{Filter: expected, Items: make([]queues.Count, 0, len(raw.Items))}
	seen := make(map[string]bool, len(raw.Items))
	for _, item := range raw.Items {
		if !queues.Topic(item.Topic) || c.sensitive(item.Topic) || seen[item.Topic] || item.Count == nil || *item.Count < 0 || *item.Count > math.MaxInt64-out.Total {
			return queues.Summary{}, errQueueResponse
		}
		seen[item.Topic] = true
		out.Total += *item.Count
		out.Items = append(out.Items, queues.Count{Topic: item.Topic, Count: *item.Count})
	}
	if out.Total != *raw.Total {
		return queues.Summary{}, errQueueResponse
	}
	return out, nil
}

func (c *traceClient) checkRow(q queues.Query, e queues.Entry) bool {
	if !queues.RowID(e.ID) || e.FailedAt.IsZero() || e.RetryCount < 0 || !q.Matches(e) {
		return false
	}
	for _, value := range []string{e.MessageID, e.CorrelationID, e.ID, e.Revision} {
		if c.sensitive(value) || !(transport.DeadLetterFilter{MessageID: value}).Valid() {
			return false
		}
	}
	return e.Revision == "" || e.Reviewed(q.Topic)
}

func (c *traceClient) List(ctx context.Context, q queues.Query) (queues.Page, error) {
	if err := q.Validate(); err != nil {
		return queues.Page{}, err
	}
	if c.sensitive(q.Topic) || c.sensitive(q.Value) {
		return queues.Page{}, errors.New("use only non-secret identifiers to look up a delivery")
	}
	filter := map[string]string{}
	params := url.Values{"topic": {q.Topic}, "limit": {strconv.Itoa(q.Limit)}, "offset": {strconv.Itoa(q.Offset)}}
	if q.Key != "" {
		filter[q.Key] = q.Value
		params.Set(q.Key, q.Value)
	}
	var raw struct {
		Topic string
		Total *int64
		Items []json.RawMessage
	}
	if err := c.getQueue(ctx, "/api/dlq?"+params.Encode(), &raw); err != nil {
		return queues.Page{}, err
	}
	if raw.Topic != q.Topic || raw.Total == nil || *raw.Total < 0 || raw.Items == nil || len(raw.Items) > q.Limit ||
		int64(len(raw.Items)) != min(int64(q.Limit), max(int64(0), *raw.Total-int64(q.Offset))) ||
		(q.Key == "id" && *raw.Total > 1) {
		return queues.Page{}, errQueueResponse
	}
	page := queues.Page{Topic: q.Topic, Filter: filter, Limit: q.Limit, Offset: q.Offset, Total: *raw.Total, Items: make([]queues.Entry, 0, len(raw.Items)), CapturedAt: time.Now().UTC()}
	seen := map[string]bool{}
	for _, v := range raw.Items {
		e := queues.Entry{RetryCount: -1}
		if json.Unmarshal(v, &e) != nil || seen[e.ID] || !c.checkRow(q, e) {
			return queues.Page{}, errQueueResponse
		}
		seen[e.ID] = true
		e.FailedAt = e.FailedAt.UTC()
		page.Items = append(page.Items, e)
	}
	return page, nil
}

// Replay submits one explicit, reviewed row. Never fall back to the legacy
// topic-and-ID operation and never retry after a lost response.
func (c *traceClient) Replay(ctx context.Context, topic string, e queues.Entry) error {
	if !c.CanReplay() {
		return queues.ErrReadOnly
	}
	if !queues.Topic(topic) || c.sensitive(topic) || !e.Reviewed(topic) || !c.checkRow(queues.Query{Topic: topic}, e) {
		return queues.ErrUnreviewable
	}
	params := url.Values{"topic": {topic}, "revision": {e.Revision}}
	path := "/api/dlq/" + e.ID + "/replay?" + params.Encode()
	data, status, err := c.dashboard(ctx, http.MethodPost, path, c.operator)
	if err != nil {
		return queues.ErrUnconfirmed
	}
	switch status {
	case http.StatusOK:
		var saved struct{ ID, Topic, State string }
		if !jsonutil.ValidDocument(data) || json.Unmarshal(data, &saved) != nil || saved.ID != e.ID || saved.Topic != topic || saved.State != "replayed" {
			return queues.ErrUnconfirmed
		}
		return nil
	case http.StatusNotFound:
		return queues.ErrMissing
	case http.StatusPreconditionFailed:
		return queues.ErrChanged
	case http.StatusConflict:
		return errors.New("that message is already active, check the trace before retrying")
	case http.StatusUnauthorized, http.StatusForbidden:
		return errQueueDenied
	case http.StatusBadRequest, http.StatusNotImplemented:
		return errors.New("this service does not accept a reviewed replay, check the Protoflow version")
	default:
		return queues.ErrUnconfirmed
	}
}
