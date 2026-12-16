# Follow a typed parcel scan

A counter and a pickup point send scans to the same sorting handler. Each scan goes to tracking and audit. The receivers log delivery, so you can test the route without connecting a carrier account. They do not update a shipment record.

[![HTTP inputs, typed consumer and delivery topics](../assets/parcel-routing.svg)](../examples/parcel-scans.yaml)

## Run it from a new directory

Install [Hatch](../README.md#quick-start) and a C compiler for native SQLite. The recipe and Go binding ship with Hatch. You need network access for uncached Go dependencies. You can inspect the contracts and write a bundle offline without a Protobuf compiler.

```sh
hatch contracts --from example:parcel-scans
hatch events --from example:parcel-scans
hatch init --from example:parcel-scans
cd parcel-scans
go test ./...
hatch try scans.drop --example
hatch dev
```

In [Studio](STUDIO.md), choose **Browse examples**, search for `Protobuf` and open **Protobuf parcel scans**. Review the routes, select **Use recipe** and open **Routes**. The first handler should have both inputs and both outputs. The two receivers use the same message.

![Hatch Studio with ParcelScan, two input topics, two output topics and the service plan](../assets/studio-protobuf.png)

## Submit a scan and follow its deliveries

In a second terminal inside `parcel-scans`, run the following. The CLI uses the local API token and port. Copy one `X-Request-ID` from the output.

```sh
hatch contracts --live
hatch request POST /scans/drop -i \
  --data '{"trackingId":"CX-1050","depot":"CGN","pieces":2,"labels":["fragile"]}'
hatch request POST /scans/pickup -i \
  --data '{"trackingId":"CX-1050","depot":"DUS","pieces":2,"sequence":0}'
```

Pass that request ID to `hatch trace <request-id>`. A `202` confirms acceptance. Check processing separately. A completed [trace](TRACE.md) shows one incoming publication, the sorting handler, two outgoing publications and both receiving handlers. A single correlation links three message IDs. The two final handlers may finish in either order. The worker never waits for a matching second scan.

The [operations dashboard](SETUP.md#follow-messages-and-handle-dead-letters) shows recent activity and lets an operator review the native SQLite dead-letter queue. Each process remembers its last 512 observations. Restarting clears that history. Export the observations or retain your own telemetry when a longer record is required.

## Try the boundaries

[APIWeaver](https://github.com/DrBlury/apiweaver) serves the HTTP schema. The generated endpoint asks [Protoflow](https://github.com/DrBlury/protoflow) to decode the outgoing JSON with the registered local typed receivers before publishing. The message on the queue is ProtoJSON. For the scan recipe, the fields are as follows.

| JSON field | Rule | Boundary to test |
| --- | --- | --- |
| `trackingId` | Required string of 1–64 Unicode code points | An empty string fails. |
| `depot` | Exactly three code points | `"CGN"` passes. The example has no depot directory. |
| `pieces` | Required signed 32-bit integer of at least one | `2147483647` passes. Zero, a fraction or `2147483648` fails. |
| `sequence` | Optional unsigned 32-bit integer | Omission and `0` have distinct Protobuf presence. `4294967295` passes. |
| `labels` | Up to eight strings | Omission and an empty list both represent no labels. |

This HTTP command should return `400`. A missing bearer token returns `401`. Neither case should appear as an accepted message.

```sh
hatch request POST /scans/drop -i \
  --data '{"trackingId":"CX-1050","depot":"CGN","pieces":0}'
```

Run these checks without a running HTTP server. The first preserves the explicitly present zero on both outputs. The second fails in the scan handler. `hatch try` runs on an isolated channel and never writes to the live queue.

```sh
hatch try scans.pickup \
  --data '{"trackingId":"CX-1050","depot":"DUS","pieces":2,"sequence":0}'
hatch try scans.drop \
  --data '{"trackingId":"CX-1050","depot":"CGN","pieces":-1}'
```

Checked JSON publishing tests decoding on this process only. It does not run business rules, middleware or remote handlers. The example enforces the count, tracking ID, depot length and label count again in its consumers. When you change the HTTP schema, review the handler rules too.

## Give another team the contract

```sh
hatch bundle ../scans.zip --json
```

The [checked ZIP](BUNDLES.md) contains `contracts/shipping/v1/parcel.proto` alongside the recipe, HTTP and event documents, client collection and manifest. Send the digest through a trusted channel. In an empty directory containing the ZIP, a teammate can verify and fork it. Set `EXPECTED_SHA256` to the digest received separately.

```sh
hatch bundle verify scans.zip --sha256 "$EXPECTED_SHA256"
hatch init intake --module example.org/team/intake --from scans.zip --sha256 "$EXPECTED_SHA256"
cd intake
hatch contracts
hatch github OWNER/intake
```

Hatch qualifies the import with the new module. The final command previews the [GitHub handoff](GITHUB.md) with no push. Commit the actual source for changes beyond the generator recipe.

## Review and evolve the schema

Open `contracts/shipping/v1/parcel.proto` in [Protobuf VSC](https://github.com/DrBlury/protobuf-vsc-extension). Run **Protobuf: Show Schema Graph**. With the original file committed in Git or a separate baseline on disk, try changing the type of `tracking_id` in the editor and run **Protobuf: Check for Breaking Changes**. Review the field type diagnostic and revert the experiment.

To start a new handler in another generated service, use `hatch add Scan --type proto --proto-type ParcelScan --consume scans.in`. Hatch checks existing files before adding the sample. Choose a qualified Go type for your own messages. For example, `--proto-type example.org/team/intake/contracts/shipping/v1.ParcelScan` uses a package you maintain. Studio supports the included scan and `structpb.Struct`. Use the CLI for other Go imports.

Before editing the included schema permanently, replace every `proto_type: ParcelScan` in `hatch.yaml` with the qualified type of the package your team owns. Keep the Go imports and registrations consistent. For the original package and file layout, the following commands regenerate the binding after a schema edit. They need `protoc` and `protoc-gen-go` on `PATH`. The bundled file was generated with protoc 36.2 and protoc-gen-go v1.36.10.

```sh
schema=contracts/shipping/v1/parcel.proto
module=$(GOWORK=off go list -m)
protoc --go_out=paths=source_relative:. \
  --go_opt="M$schema=$module/contracts/shipping/v1;shippingv1" "$schema"
go mod tidy
hatch events --write
hatch contracts
go test ./...
```

The built-in type reserves its schema and binding for reproducible handoffs. A local change to either stops export while the recipe still selects that type. After switching to an external Go import, publish and version its schema separately. No third-party `.proto` files or Go sources are collected from the working directory. Opening a contract ZIP alone cannot restore custom Go packages.
