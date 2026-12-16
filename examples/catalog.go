// Package examples exposes the reviewed recipes shipped in the Hatch binary.
// Adding a local YAML file to this directory never makes it a Studio download.
package examples

import (
	"embed"
	"errors"

	"github.com/drblury/hatch/internal/scaffold"
)

//go:embed parcel-scans.yaml parcel-desk.yaml inventory.yaml fulfillment.yaml
//go:embed reconciliation.yaml rollout.yaml relay.yaml support.yaml keyring.yaml
//go:embed storefront.yaml workshop.yaml
var sources embed.FS

// Recipe identifies a starting point. The service name in the YAML can differ
// from ID, for instance the inventory example creates a service named warehouse.
type Recipe struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Stack   string `json:"stack"`
	YAML    string `json:"yaml,omitempty"`
}

var catalog = []Recipe{
	{ID: "parcel-scans", Title: "Protobuf parcel scans", Summary: "Route counter and pickup scans to tracking and audit with a typed ProtoJSON message.", Stack: "SQLite · CGO"},
	{ID: "parcel-desk", Title: "Parcel dispatch", Summary: "Receive web and store orders on two inputs. Forward each to stock and audit handlers alongside an inventory exercise.", Stack: "SQLite · bbolt · CGO"},
	{ID: "inventory", Title: "Warehouse reservations", Summary: "Reserve, release and ship stock. Check retry handling and rejected moves.", Stack: "SQLite · bbolt · CGO"},
	{ID: "reconciliation", Title: "Invoice reconciliation", Summary: "Track invoices, payments and corrections in a per-account journal.", Stack: "JetStream · PostgreSQL · Redis"},
	{ID: "rollout", Title: "Canary releases", Summary: "Exercise staged rollouts, approvals and recovery with a SQL journal and local tools.", Stack: "JetStream · PostgreSQL · Redis"},
	{ID: "support", Title: "Support tickets", Summary: "Create and edit tickets, then follow each change through an audit handler.", Stack: "In-process channel"},
	{ID: "fulfillment", Title: "Order fulfillment", Summary: "Price orders and send a separate shipment notification using an HTTP endpoint.", Stack: "In-process channel"},
	{ID: "relay", Title: "Protobuf relay", Summary: "Forward flexible Protobuf Struct messages between two event topics.", Stack: "JetStream"},
	{ID: "keyring", Title: "Local key-value API", Summary: "Read and write cached values backed by a local bbolt file.", Stack: "Channel · bbolt"},
	{ID: "storefront", Title: "Retail backend", Summary: "Price orders with bearer authentication and a configured JetStream consumer.", Stack: "JetStream · PostgreSQL · Redis"},
	{ID: "workshop", Title: "Developer workshop", Summary: "Explore an order service with a cache, mail, object storage, traces and dashboards.", Stack: "PostgreSQL · Redis · Docker tools"},
}

// List returns a fresh slice so callers can filter or sort it independently.
func List() []Recipe { return append([]Recipe(nil), catalog...) }

func Read(id string) ([]byte, error) {
	for _, item := range catalog {
		if id == item.ID {
			return sources.ReadFile(item.ID + ".yaml")
		}
	}
	return nil, errors.New("unknown built-in example, run hatch examples for the available names")
}

func Project(id string) (scaffold.Project, error) {
	raw, err := Read(id)
	if err != nil {
		return scaffold.Project{}, err
	}
	return scaffold.DecodeProject(raw)
}
