package bundle

import (
	"fmt"
	"slices"
)

func (c *comparison) events(a, b object) {
	if different(a, b, "info") {
		c.note(info, "events", "metadata.changed", "AsyncAPI", "Service description or version changed.")
	}
	c.other("events", "AsyncAPI", a, b, "channels", "operations", "info", "x-hatch-transport")
	channels, next := asObject(a["channels"]), asObject(b["channels"])
	for _, name := range changed(channels, next) {
		before, after := asObject(channels[name]), asObject(next[name])
		switch {
		case after == nil:
			c.note(risk, "events", "channel.removed", name, "An event channel disappeared. Check external subscribers and publishers.")
		case before == nil:
			c.note(added, "events", "channel.added", name, "New event channel.")
		default:
			if different(before, after, "address") {
				c.note(risk, "events", "address.changed", name, "The channel address changed. Update both sides of the connection.")
			}
			c.messages(label(name), asObject(before["messages"]), asObject(after["messages"]))
			c.other("events", name, before, after, "address", "messages")
		}
	}
	x, y := asObject(a["operations"]), asObject(b["operations"])
	for _, name := range changed(x, y) {
		left, right := asObject(x[name]), asObject(y[name])
		switch {
		case right == nil:
			c.note(risk, "events", "event.removed", name, "A publisher or consumer operation was removed.")
		case left == nil:
			c.note(added, "events", "event.added", name, "New publisher or consumer operation.")
		default:
			if different(left, right, "action") || different(left, right, "channel") {
				c.note(risk, "events", "event.changed", name, "The direction or channel of this operation changed.")
			}
			if different(left, right, "x-hatch-handler") {
				c.note(review, "events", "handler.changed", name, "The handler for this topic changed.")
			}
			c.sources(name, "x-hatch-sources", "source", left, right)
			c.wire(name, left, right)
			c.destinations(name, left, right)
			c.other("events", name, left, right, "action", "channel", "x-hatch-handler", "x-hatch-sources", "x-hatch-kind", "x-hatch-encoding", "x-hatch-proto-message", "x-hatch-forward", "x-hatch-forwards")
		}
	}
}

func (c *comparison) messages(subject string, a, b object) {
	for _, key := range changed(a, b) {
		target := subject + " · " + label(key)
		x, y := asObject(a[key]), asObject(b[key])
		switch {
		case y == nil:
			c.note(risk, "events", "message.removed", target, "Message definition removed from this channel.")
		case x == nil:
			c.note(review, "events", "message.added", target, "Another message can reach an existing channel.")
		default:
			c.sources(target, "x-hatch-inputs", "input", x, y)
			c.wire(target, x, y)
			if different(x, y, "contentType") {
				c.note(risk, "events", "content.changed", target, "The event content type changed.")
			}
			if different(x, y, "payload") {
				c.schema("events", target, x["payload"], y["payload"], 0)
			}
			c.other("events", target, x, y, "payload", "contentType", "x-hatch-inputs", "x-hatch-kind", "x-hatch-encoding", "x-hatch-proto-message")
		}
	}
}

func (c *comparison) wire(target string, a, b object) {
	if different(a, b, "x-hatch-kind") || different(a, b, "x-hatch-encoding") || different(a, b, "x-hatch-proto-message") {
		c.note(risk, "events", "encoding.changed", target, "Message kind, encoding or Protobuf message type changed.")
	}
}

// A forwarded message lists the ingress topics that can produce it.
// Identify lost coverage even if the destination address stayed the same.
func (c *comparison) sources(target, key, kind string, a, b object) {
	if !different(a, b, key) {
		return
	}
	removed, addedNames := stringDelta(keys(a[key]), keys(b[key]))
	for _, name := range removed {
		c.note(risk, "events", kind+".removed", target, "No longer lists "+label(name)+" as a source.")
	}
	for _, name := range addedNames {
		c.note(review, "events", kind+".added", target, "Now receives from "+label(name)+". Check downstream assumptions.")
	}
	if len(removed)+len(addedNames) == 0 {
		c.note(review, "events", kind+".changed", target, "The source list changed. Check order and multiplicity.")
	}
}

func destinations(o object) []string {
	if name := asText(o["x-hatch-forward"]); name != "" {
		return []string{name}
	}
	return keys(o["x-hatch-forwards"])
}

func (c *comparison) destinations(target string, a, b object) {
	if !different(a, b, "x-hatch-forward") && !different(a, b, "x-hatch-forwards") {
		return
	}
	x, y := destinations(a), destinations(b)
	removed, inserted := stringDelta(x, y)
	for _, name := range removed {
		c.note(risk, "events", "forward.removed", target, fmt.Sprintf("No longer forwards to %s.", label(name)))
	}
	for _, name := range inserted {
		c.note(review, "events", "forward.added", target, fmt.Sprintf("Now also forwards to %s. Check partial deliveries and retries.", label(name)))
	}
	if len(removed)+len(inserted) == 0 {
		if slices.Equal(x, y) {
			c.note(review, "events", "forward.definition", target, "The forwarding definition changed.")
		} else {
			c.note(review, "events", "forward.order", target, "Forwarding order or multiplicity changed. Check retries and partial delivery.")
		}
	}
}
