package serviceconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// DeliveryRoute is deliberately credential-free. Bind a logical recipient to
// its worker Secret at deployment. One topic maps to one action at a recipient.
type DeliveryRoute struct {
	Recipient, Action, Policy, Timeout, Fields string
	Attempts                                   int
	Lookup                                     bool
}

var (
	recipientName  = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$`)
	deliveryAction = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}$`)
	deliveryField  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]{0,99}$`)
	deliveryTicket = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	deliveryHex    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func RecipientPrefix(name string) string {
	return "HATCH_DELIVERY_" + strings.ReplaceAll(strings.ToUpper(name), "-", "_")
}

func (r DeliveryRoute) Resolve() (DeliveryRoute, error) {
	if !recipientName.MatchString(r.Recipient) {
		return r, errors.New("use a 1–32 character recipient name starting with a lowercase letter, with lowercase letters, digits and interior hyphens")
	}
	if r.Action == "" {
		r.Action = "post"
	}
	if !deliveryAction.MatchString(r.Action) {
		return r, errors.New("use a stable action of 1–80 letters, digits, hyphens, underscores or dots starting with a letter or digit")
	}
	if r.Policy == "" {
		r.Policy = "review"
	}
	if r.Policy != "idempotent" && r.Policy != "review" {
		return r, errors.New("choose --delivery-policy review or idempotent")
	}
	if r.Attempts == 0 {
		r.Attempts = 1
		if r.Policy == "idempotent" {
			r.Attempts = 4
		}
	}
	if r.Attempts < 1 || r.Attempts > 16 || r.Policy == "review" && r.Attempts != 1 {
		return r, errors.New("use one send for review or 1–16 attempts for an idempotent recipient")
	}
	if r.Timeout == "" {
		r.Timeout = "5s"
	}
	d, err := time.ParseDuration(r.Timeout)
	if err != nil || d < 100*time.Millisecond || d > 5*time.Second {
		return r, errors.New("choose a delivery timeout between 100ms and 5s")
	}
	r.Timeout = d.String()
	if _, err := r.mapping(); err != nil {
		return r, err
	}
	return r, nil
}

// Parse explicit output=input.path pairs. Values come from the message only.
// Never interpret expressions, URLs, credentials or scripting languages.
func (r DeliveryRoute) mapping() (map[string][]string, error) {
	if r.Fields == "" {
		return nil, nil
	}
	if len(r.Fields) > 4096 || strings.Count(r.Fields, ",") >= 64 {
		return nil, errors.New("limit --delivery-fields to 64 fields and 4096 bytes")
	}
	fields := map[string][]string{}
	for i, pair := range strings.Split(r.Fields, ",") {
		name, source, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || !deliveryField.MatchString(name) || fields[name] != nil {
			return nil, fmt.Errorf("delivery field %d needs a unique output=input.path, for example amount=price.cents", i+1)
		}
		path := strings.Split(source, ".")
		if len(path) > 16 {
			return nil, errors.New("use up to 16 nested object fields in a delivery path")
		}
		for _, part := range path {
			if !deliveryField.MatchString(part) {
				return nil, fmt.Errorf("invalid input path in delivery field %d", i+1)
			}
		}
		fields[name] = path
	}
	return fields, nil
}

// Project encodes a deterministic object and preserves large JSON integers.
// A missing field blocks the request. Never fall back to forwarding everything.
func (r DeliveryRoute) Project(input map[string]json.RawMessage) ([]byte, error) {
	if input == nil {
		return nil, errors.New("delivery needs a JSON object")
	}
	fields, err := r.mapping()
	if err != nil {
		return nil, err
	}
	output := input
	if fields != nil {
		output = make(map[string]json.RawMessage, len(fields))
		// Share a decoded object across all rules selecting its children.
		objects := map[string]map[string]json.RawMessage{}
		for name, path := range fields {
			object := input
			for i, part := range path {
				value, ok := object[part]
				if !ok {
					return nil, fmt.Errorf("missing delivery source for %q", name)
				}
				if i+1 == len(path) {
					output[name] = value
					break
				}
				prefix := strings.Join(path[:i+1], ".")
				sub := objects[prefix]
				if sub == nil {
					if json.Unmarshal(value, &sub) != nil || sub == nil {
						return nil, fmt.Errorf("expected a nested object for %q", name)
					}
					objects[prefix] = sub
				}
				object = sub
			}
		}
	}
	// Stop a projection from expanding one large value many times before
	// allocating an output buffer. JSON encoding can still add escaping.
	budget := 1 << 20
	for key, value := range output {
		budget -= len(key) + len(value)
		if budget < 0 {
			return nil, errors.New("delivery exceeds the 1 MiB field limit")
		}
	}
	payload, err := json.Marshal(output)
	if err != nil || len(payload) > 1<<20 {
		return nil, errors.New("delivery must be valid JSON of at most 1 MiB")
	}
	return payload, nil
}

// DeliveryRecord contains operational metadata only. The recipient endpoint,
// authorization, response and JSON payload never belong in the review API.
type DeliveryRecord struct {
	ID              string    `json:"id"`
	Topic           string    `json:"topic"`
	Recipient       string    `json:"recipient"`
	Action          string    `json:"action"`
	Policy          string    `json:"policy"`
	Key             string    `json:"key"`
	SHA256          string    `json:"body_sha256"`
	CorrelationHash string    `json:"correlation_sha256,omitempty"`
	State           string    `json:"state"`
	Attempts        int       `json:"attempts"`
	ManualRetries   bool      `json:"manual_retries"`
	HTTP            int       `json:"http_status"`
	Revision        string    `json:"revision"`
	Updated         time.Time `json:"updated_at"`
}

type DeliveryEvent struct {
	Event    string    `json:"event"`
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	HTTP     int       `json:"http_status"`
	At       time.Time `json:"at"`
	Ticket   string    `json:"ticket,omitempty"`
}

type DeliveryReview struct {
	Revision string `json:"revision"`
	Action   string `json:"action"`
	Ticket   string `json:"ticket"`
}

type DeliveryDetail struct {
	Record  DeliveryRecord  `json:"record"`
	History []DeliveryEvent `json:"history"`
}

type DeliveryPage struct {
	Topic string           `json:"topic"`
	Items []DeliveryRecord `json:"items"`
}

func DeliveryID(id string) bool { return deliveryHex.MatchString(id) }
func (review DeliveryReview) Valid() bool {
	return (review.Action == "confirm" || review.Action == "retry") && deliveryTicket.MatchString(review.Ticket) && DeliveryID(review.Revision)
}

func (r DeliveryRecord) Valid() bool {
	return DeliveryID(r.ID) && DeliveryID(r.Revision) &&
		recipientName.MatchString(r.Recipient) && deliveryAction.MatchString(r.Action) &&
		(r.Policy == "review" || r.Policy == "idempotent") &&
		strings.HasPrefix(r.Key, "pf1_") && DeliveryID(strings.TrimPrefix(r.Key, "pf1_")) &&
		DeliveryID(r.SHA256) && (r.CorrelationHash == "" || DeliveryID(r.CorrelationHash)) &&
		validDeliveryStatus(r.State, r.HTTP, r.Attempts, r.Updated)
}

func (e DeliveryEvent) Valid() bool {
	if !validDeliveryStatus(e.State, e.HTTP, e.Attempts, e.At) {
		return false
	}
	switch e.Event {
	case "confirmed", "retry_approved":
		return deliveryTicket.MatchString(e.Ticket)
	case "reserved", "accepted", "unconfirmed", "matched", "unknown", "absent", "held":
		return e.Ticket == ""
	}
	return false
}

func validDeliveryStatus(state string, http, attempts int, at time.Time) bool {
	if attempts < 1 || at.IsZero() || (http != 0 && (http < 100 || http > 599)) {
		return false
	}
	switch state {
	case "sending", "uncertain", "held", "approved", "accepted":
		return true
	}
	return false
}
