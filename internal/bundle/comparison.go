package bundle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode"
)

// Comparison describes the direction of the upgrade, from Baseline to
// Candidate. A clean check is a policy decision, not a proof of compatibility.
type Comparison struct {
	Baseline    Summary      `json:"baseline"`
	Candidate   Summary      `json:"candidate"`
	Identical   bool         `json:"identical"`
	NeedsReview bool         `json:"needs_review"`
	Counts      ChangeCounts `json:"counts"`
	Changes     []Change     `json:"changes"`
	Omitted     int          `json:"omitted"`
}

type ChangeCounts struct {
	Risk   int `json:"risk"`
	Review int `json:"review"`
	Added  int `json:"added"`
	Info   int `json:"info"`
}

// Change includes contract identifiers and a description, never an example,
// the body of a request or arbitrary before/after document fragments.
type Change struct {
	Level  string `json:"level"`
	Area   string `json:"area"`
	Code   string `json:"code"`
	Target string `json:"target"`
	Detail string `json:"detail"`
}

const maxChanges = 256

type level int

const (
	risk level = iota
	review
	added
	info
)

type comparison struct {
	report Comparison
	groups [4][]Change
}

// Keep high-risk changes first even when a large document hits the display
// limit. The check and counts always include the entire comparison.
func (c *comparison) note(l level, area, code, target, detail string) {
	n := &c.report.Counts
	switch l {
	case risk:
		n.Risk++
	case review:
		n.Review++
	case added:
		n.Added++
	case info:
		n.Info++
	}
	if len(c.groups[l]) >= maxChanges {
		return
	}
	name := [...]string{"risk", "review", "added", "info"}[l]
	c.groups[l] = append(c.groups[l], Change{name, area, code, label(target), detail})
}

func (c *comparison) finish() Comparison {
	out := c.report
	n := out.Counts
	out.NeedsReview = n.Risk > 0 || n.Review > 0
	out.Changes = []Change{}
	for _, g := range c.groups {
		out.Changes = append(out.Changes, g[:min(len(g), maxChanges-len(out.Changes))]...)
	}
	out.Omitted = n.Risk + n.Review + n.Added + n.Info - len(out.Changes)
	return out
}

func label(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 192 {
			b.WriteRune('…')
			break
		}
		if !unicode.IsPrint(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

func asObject(v any) object { m, _ := v.(object); return m }
func asText(v any) string   { s, _ := v.(string); return s }
func different(a, b object, key string) bool {
	x, left := a[key]
	y, right := b[key]
	return left != right || !reflect.DeepEqual(x, y)
}

// Return the original keys in a stable order. Labels are shortened only for display.
func changed(a, b object) []string {
	var keys []string
	for k := range a {
		if different(a, b, k) {
			keys = append(keys, k)
		}
	}
	for k := range b {
		if _, seen := a[k]; !seen {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func keys(v any) []string {
	var out []string
	if vals, ok := v.([]any); ok {
		for _, item := range vals {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func parse(data []byte) (object, error) {
	var root object
	if len(data) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil || root == nil {
		return nil, fmt.Errorf("invalid contract in a bundle")
	}
	return root, nil
}

// Compare consumes two verified, in-memory documents returned by Open or Decode.
// Walk the actual contracts, not a render of their recipes. In particular,
// handwritten OpenAPI changes and the exact AsyncAPI payloads must be visible.
func Compare(ctx context.Context, base, candidate Document) (Comparison, error) {
	if err := ctx.Err(); err != nil {
		return Comparison{}, err
	}
	var c comparison
	out := &c.report
	out.Baseline, out.Candidate = base.Summary, candidate.Summary
	out.Baseline.Path, out.Candidate.Path = "", ""
	out.Identical = out.Baseline.SHA256 != "" && out.Baseline.SHA256 == out.Candidate.SHA256
	if out.Identical {
		return c.finish(), nil
	}
	p, q := base.Project, candidate.Project
	if p.ProjectName != q.ProjectName || p.Module != q.Module {
		c.note(review, "service", "identity.changed", "Service identity", "Project name or Go module changed. Confirm you have the right pair.")
	}
	if p.Transport != q.Transport {
		c.note(risk, "service", "transport.changed", "Transport", fmt.Sprintf("Delivery changed from %s to %s. Check broker and replay support.", label(p.Transport), label(q.Transport)))
	}
	if p.ParcelContract() != q.ParcelContract() {
		if p.ParcelContract() {
			c.note(risk, "events", "protobuf.removed", "shipping.v1.ParcelScan", "The bundled .proto is no longer present.")
		} else {
			c.note(added, "events", "protobuf.added", "shipping.v1.ParcelScan", "The bundle now includes the parcel schema.")
		}
	}
	if p.Database != q.Database || p.KV != q.KV || p.WithDatabase != q.WithDatabase {
		c.note(review, "service", "stores.changed", "Data stores", "Database or key-value configuration changed. Review persistence and migrations.")
	}
	if !reflect.DeepEqual(p.Runtime, q.Runtime) {
		c.note(review, "service", "runtime.changed", "Runtime settings", "Check credentials, ports and delivery settings in the recipes. Values are omitted.")
	} else if !reflect.DeepEqual(p, q) {
		c.note(info, "service", "recipe.changed", "hatch.yaml", "The normalized service recipe changed. Review infrastructure and build settings separately.")
	}
	for _, part := range []struct {
		before, after []byte
		compare       func(object, object)
	}{{base.OpenAPI, candidate.OpenAPI, c.http}, {base.AsyncAPI, candidate.AsyncAPI, c.events}} {
		if bytes.Equal(part.before, part.after) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Comparison{}, err
		}
		a, err := parse(part.before)
		if err != nil {
			return Comparison{}, err
		}
		b, err := parse(part.after)
		if err != nil {
			return Comparison{}, err
		}
		part.compare(a, b)
	}
	if err := ctx.Err(); err != nil {
		return Comparison{}, err
	}
	if c.report.Counts == (ChangeCounts{}) {
		c.note(info, "service", "archive.changed", "ZIP", "Archive bytes changed with no structural contract differences found.")
	}
	return c.finish(), nil
}

// Ensure each class of previously unrecognised structural edits is surfaced,
// without dumping values or assuming future schema features are harmless.
func (c *comparison) other(area, subject string, before, after object, handled ...string) {
	descriptions, unknown := false, false
	for _, key := range changed(before, after) {
		if slices.Contains(handled, key) {
			continue
		}
		switch key {
		case "description", "summary", "example", "examples", "externalDocs":
			descriptions = true
		default:
			unknown = true
		}
	}
	if unknown {
		c.note(review, area, "definition.changed", subject, "Additional contract details changed. Inspect the source definitions.")
	} else if descriptions {
		c.note(info, area, "documentation.changed", subject, "Documentation or examples changed.")
	}
}
