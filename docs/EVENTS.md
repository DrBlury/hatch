# Follow an event from HTTP to a Go handler

**When workers can disappear** choose a [shared target](KUBERNETES.md#what-commits-together). Its inbox serializes attempts by topic and message ID. The handler's participating SQL and all returned output rows commit together. The destinations can complete in different orders and each can be retried. Other transports may publish some destinations before a failure. A terminal JSON consumer can [deliver over HTTPS](KUBERNETES.md#call-another-service) to one shared, idempotent API. For separate credentials, field mappings and manual review by recipient, use [named destinations](DESTINATIONS.md). No adapter can roll back an independent remote effect.

Hatch generates an [AsyncAPI 3.0.0 document](https://www.asyncapi.com/docs/reference/specification/v3.0.0) for every service, including workers with no HTTP server. Inspect a recipe from this repository before creating a project.

```sh
hatch events --from examples/fulfillment.yaml
hatch events --from examples/fulfillment.yaml --json > fulfillment.asyncapi.json
```

The [fulfillment recipe](../examples/fulfillment.yaml) prices orders and accepts shipment notifications. Follow the first four topics below to see where each request enters the service and how the output reaches its next handler.

| Topic | Sent by | Received by |
| --- | --- | --- |
| `orders.created` | `POST /orders` | `price` |
| `orders.priced` | `price` | `receipts` |
| `shipments.in` | `POST /shipments` | `dispatch` |
| `shipments.dispatched` | `dispatch` | `shipmentlog` |
| `simulator.input` | Built-in simulator | `simulator` |
| `simulator.output` | `simulator` | `audit` |

## Run a documented payload

```sh
hatch init --from examples/fulfillment.yaml
cd fulfillment
hatch events --check
hatch try orders.created --example
hatch events --example shipments.in | hatch try shipments.in
```

The first run sends three units at 1,299 cents each. Look for `orders.priced` with `total_cents` equal to `3897`. The HTTP adapter normally assigns an order ID, so the event example includes `id`. The shipment run uses the request schema’s `order_id` and `tracking_number` fields. The starter handles these two workflows independently.

`hatch events` runs offline. `hatch try` compiles and executes the project’s Go code with an in-memory transport and store. The Go dependencies must be available, and custom handlers can still have external effects. Choose a topic with a `receive` operation.

In the terminal, open `hatch` and choose **Event contracts**. Search by topic or handler with `/`. Choose a topic to print its documented example or open **Try locally**. The editor uses the same payload as `hatch try <topic> --example` and lets you change it before confirming.

`hatch events --example` prints only examples present in the contract. For local testing, `hatch try --example` can also supply simple input for a generic JSON, raw or CloudEvents handler. It wraps CloudEvent data automatically. If several message types share a topic or you use a custom Protobuf type, inspect `hatch events --json` and provide `--data` in the expected format.

**Live smoke test** exercises a running API. The review screen names the route and shows the write. Orders and example submissions leave a receipt. The catalog and key-value flows create and then delete a temporary record. Use **Check running stack** for a read-only check.

## Add a publisher and consumer

Inside a service with an HTTP API, generate a resource and its consumer together.

```sh
hatch api add-resource Ticket --path /tickets \
  --properties title:string:required,closed:boolean --publish tickets.changed
hatch add IndexTicket --type json --consume tickets.changed
hatch events --example tickets.changed | hatch try tickets.changed
```

The change event wraps a complete versioned record. The `action` is `created`, `updated` or `deleted`. The embedded `record.data` uses the same schema as the validated request.

```json
{
  "action": "created",
  "record": {
    "id": "record-42",
    "revision": 1,
    "data": {"title": "example", "closed": true}
  }
}
```

For a custom `hatch api add-endpoint ... --publish` operation, the event is the JSON request object. Give it a `--request` schema to document its fields. A generic JSON handler accepts an object. Protoflow exchanges Protobuf messages as ProtoJSON. The contract records the Go type and supplies a sample for the default `structpb.Struct`. CloudEvents identify the envelope type, and raw handlers accept bytes. Hatch leaves unknown payload fields unspecified.

## Route several inputs to several outputs

Take orders from two sales channels. Each arrival should update stock and produce an audit record. Start in an empty directory.

```sh
hatch init router --template minimal
cd router
hatch add RouteOrder --type json --consume orders.web,orders.shop \
  --publish stock.reserve --publish audit.orders
hatch add Observe --type json --consume stock.reserve,audit.orders
hatch contracts
hatch events
hatch try orders.shop --example
hatch try orders.web --example
```

Each run prints the selected input, then `stock.reserve` and `audit.orders`. The sample handlers forward the order and log each delivery. Put the stock and audit writes in separate consumers when you add business logic. Each input triggers independent work immediately. To combine several events into one order, persist the parts under an order ID and decide when the order is complete.

Separate topics with commas or repeat `--consume` and `--publish`. The terminal builder accepts comma-separated topics and shows both lists before writing. In **Event contracts**, follow either output or navigate back to an input and try a sample. The `consume` and `publish` fields in `hatch.yaml` remain strings. Omit `publish` for a terminal consumer. Hatch rejects conflicting subscriptions and loops through generated routes. Use [independent copies](WORKFLOWS.md#give-each-handler-its-own-copy) for two handlers that need every publication.

For an existing service, preview `hatch add` with `--dry-run`. If the project pins an older Protoflow version, Hatch shows the upgrade command. Review `hatch diff --file go.mod` and [the upgrade guide](UPGRADING.md) before updating. Local replacements and forks need to provide the `Register*Routes` functions themselves. Single-topic handlers keep their original registration API.

JSON, Protobuf, raw and CloudEvents handlers all support these routes. Use the same input format on every source. Inspect `protoflow.InputTopic(ctx)` inside a handler to identify the source. CloudEvents use the input and output types as topics. A route with multiple inputs or outputs forwards the original data and source with a new ID per output. A [single-input, single-output handler](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/handlers/cloudevents.tmpl) instead sets the source to `urn:hatch:<handler>` using the lowercase handler name. A custom Protobuf type still needs a compatible payload passed with `--data`.

Publishers enqueue destinations in the listed order. On the shared targets a failure rolls the entire set back. On independent transports an error stops later sends and can cause redelivery of the input, including a repeat of any earlier successful sends. For routes with several inputs or outputs, downstream handlers can read `protoflow.MetadataKeyRouteID` from message metadata or the forwarded CloudEvent extension. Store it alongside the business change to handle repeated deliveries. Keep a separate business key for orders that could be submitted twice with different IDs. See [Protoflow routing](https://github.com/drblury/protoflow/blob/v1.0.0/docs/handlers/routing.md) for retry behavior and examples.

## Independent copies of one publication

For shared and Kubernetes services use `--subscription billing` and `--subscription audit` on two handlers for the same topic. Publish once to the logical topic. [Each named queue](WORKFLOWS.md) has its own identity, recovery and delivery progress. The generated AsyncAPI `x-hatch-subscriptions` extension maps the source to those queues. Run `hatch try` against the source to preview both branches. A durable test requires PostgreSQL. To join results or schedule a deadline, see [the settlement service](../examples/settlement/README.md).

## Read the contract

The service is the subject of each operation. `send` publishes a message and `receive` consumes one. A single topic can have both operations. For example, the `orders` starter sends to `orders.created` from HTTP and consumes it in the same process locally or in a worker pod on Kubernetes. Direct storage calls, including `PUT /kv/{key}`, do not create an event.

- `channels` includes logical topics and the physical queues for independent subscriptions. `operations` uses `send.<topic>` and `receive.<topic>`. For a named copy, look for a receive operation such as `receive.payments.authorized.pfsub.billing`.
- Each operation references its channel and messages locally. A publisher’s output describes the message on that channel. For an input-only topic, Hatch documents the consumer’s expected message.
- `x-hatch-sources` lists senders. `x-hatch-handler` and `x-hatch-kind` identify a consumer. `x-hatch-operation-id` links an event to its HTTP operation. `x-hatch-operation-ids` lists the create, replace and delete operations for a resource. `x-hatch-transport` records the recipe’s chosen transport.
- Each input has a receive operation. `x-hatch-forward` identifies a single destination and `x-hatch-forwards` lists multiple destinations in publication order. For multi-topic handlers, each outgoing message lists its possible sources under `x-hatch-inputs`.
- `info.version` starts at `1.0.0` for the contract. Runtime settings, local addresses, credentials and `.env` are excluded. Review topic names, type names and schemas before sharing a document.

New API services with probes enabled expose `/info/asyncapi.html` and `/info/asyncapi.json`. With the service running, `hatch request /info/asyncapi.json` uses the local configuration. Go embeds `internal/eventcontract/asyncapi.json` in the binary, so rebuild after contract changes.

### Check both directions

```sh
hatch api routes
hatch contracts
hatch api export > openapi.json
hatch events --check --json > asyncapi.json
```

A publishing HTTP operation declares `x-hatch-publish`. Each corresponding event message links back to the operation. `hatch contracts` checks both directions, including field types and constraints for generated HTTP publishers, even when both documents are individually valid. `hatch contracts --live` verifies that a probe-enabled service actually serves the current documents. See the [request and receipt walkthrough](WORKFLOW.md).

## Keep changes reviewable

Commit `hatch.yaml`, the generated document and `internal/eventcontract/embed.go` alongside the service. `hatch add` and `hatch api` edits that update the recipe also update a managed document in the same transaction. A dry run previews all affected files. Hatch stops if a local edit would be overwritten.

```sh
hatch events --check
hatch events --write --dry-run
hatch events --write
git diff -- hatch.yaml internal/eventcontract
```

`--write` explicitly replaces the JSON using `hatch.yaml`. Save intentional changes elsewhere first. It preserves the Go wrapper and creates it if missing. Older projects can opt in this way. Adding the files alone leaves existing HTTP routes unchanged. See [upgrading an existing service](UPGRADING.md) to merge the HTTP changes.

Use `hatch events --check --json > contract.json` in CI to export only after checks pass. `--check` compares generated bytes, handler registrations, literal subscriptions and generated publication sites. It fails on missing files. `hatch doctor` also checks managed contracts.

If a topic in Go differs from the recipe, reconcile the source and `hatch.yaml`. Regenerating the document alone cannot change Go code. Additional hand-written handlers, dynamic routing, edits to request YAML and changes inside business logic are outside the generator’s model. Keep application-specific examples or overlays in separately maintained files and exercise them in your service tests.
