# Build a service in Hatch Studio

Use a local browser to design a Go service, inspect its files and share the recipe. In an existing project, Studio can also configure that checkout’s private environment.

```sh
go install github.com/drblury/hatch/cmd/hatch@main
hatch studio
```

Run this from the directory where you want the new folder. Use **Hatch Studio** in the [terminal menu](CHARM_INTEGRATION.md) for the same workflow. Open the private link printed in the terminal if the browser stays closed. Keep that terminal running.

![Hatch Studio showing the three business cases and a preview of the service](../assets/studio-start.png)

## Browse the included recipes

Choose **Browse examples** in **Service**. Search by use case, name or technology, for instance `SQLite proto`. Press `Enter` to review the first result or use the arrow keys to reach another recipe. **Back** returns to the filtered list. **Use recipe** loads the service into your draft. **Undo import** restores the previous draft.

[![Searchable Hatch example library with Protobuf parcel scans, parcel dispatch, warehouse reservations, reconciliation and canary releases](../assets/studio-examples.png)](PROTOBUF.md)

Try **Protobuf parcel scans** for a [typed, two-input service](PROTOBUF.md) or **Parcel dispatch** for the warehouse example below. The same recipes are available from the terminal with `hatch examples`. You can review a local recipe before downloading dependencies.

## Follow a parcel from two storefronts

To run the example immediately, open [parcel-desk.yaml](../examples/parcel-desk.yaml) with **Open recipe or ZIP** and skip to **Review**. To build it yourself, follow the five steps below.

An online shop and a physical store send different requests. Both should trigger a stock check and an audit log. Add the example to the warehouse service to see the routing alongside a stateful order workflow.

1. In **Service**, name the project `parcel-desk`. Select **Warehouse reservations**. Set a Go module path if you already know where the code will live.
2. In **Stack**, keep the local profile. Change **Message transport** to **SQLite** and **Dashboard access** to **Read + SQL replay**. The records database and the message queue are separate choices. Native SQLite needs Go, CGO and a C compiler.
3. In **Routes**, choose **Add parcel example**. Inspect the two POST routes, the dispatch handler and both consumers. Change the topics to adapt it to another service. The generator checks the wiring before you can create the project.
4. In **Settings**, keep bearer authentication. Optionally add `SESSION_KEY` as an application secret name. Hatch generates the value on disk. Check the port selections. Expand **Logging, retries & network** to compare [handler retries and SQL deliveries](SETUP.md#choose-how-often-work-can-run). Leaving them at their defaults matches the example.
5. In **Review**, inspect the file list and secret names. Download `hatch.yaml` to share the plan or choose **Create service** to write the module. The default creation step resolves Go dependencies. If you skip that step, run `go mod tidy` once you have network or module cache access.

![Two source topics feed Dispatch, which publishes to stock.reserve and audit.orders](../assets/studio-route-map.png)

The parcel example demonstrates delivery. The generated stock and audit consumers log each message. Run [the warehouse exercise](SCENARIOS.md) to test the separate inventory rules, including a real stock shortage and duplicate commands.

<details>
<summary>Preview the generated files and portable recipe</summary>

![Studio review with the service settings and downloadable hatch.yaml](../assets/studio-review.png)

The recipe includes settings, names and topic choices. Review these before sharing. The private credentials and Compose installation ID live in `.env`. Recreate the plan with `hatch init another --from hatch.yaml`. Keep hand-written source changes in Git.

</details>

## Send the two requests

Close Studio with `Ctrl+C`. From the parent directory, start the module.

```sh
cd parcel-desk
hatch dev
```

In another terminal inside `parcel-desk`, send one request from each storefront. Each should return `202` with a different `X-Request-ID`.

```sh
hatch config
hatch contracts --live
hatch request POST /parcels/web -i -d '{"sku":"glaze-web","quantity":3}'
hatch request POST /parcels/shop -i -d '{"sku":"glaze-shop","quantity":3}'
```

Open the dashboard address from `hatch config`. Select **Live flow** and unlock it with `PROTOFLOW_OPERATIONS_READ_TOKEN` from the local `.env`. Follow the first request ID. Look for `orders.web`, `stock.reserve` and `audit.orders`. Change the ID to the second request to see `orders.shop` instead. Each output gets its own message ID. A single correlation ID connects the three messages.

![A real parcel submission with six observations across the incoming message and two outputs](../assets/studio-fanout.png)

From the terminal you can [query the same timeline](TRACE.md) with `hatch trace <request-id>`. Use [the operations guide](SETUP.md#follow-messages-and-handle-dead-letters) to inspect a failed delivery. For a deliberate stock failure, follow [the recovery lab](RECOVERY.md) in a separate project. An accepted POST from these parcel endpoints reports that the publisher accepted the message. Check both consumers before counting the work as complete.

## Open a shared service

In **Service**, choose **Open recipe or ZIP**. Drop a `.yaml`, `.yml` or Hatch `.zip` file onto the panel, select it from disk, or paste a recipe. A [contract bundle](BUNDLES.md) works directly. Keep `.env` files and credentials out of the form.

1. For a ZIP, paste the expected SHA-256 if the sender gave you one separately. **Check service** sends the selected bytes to the local Hatch process. No checkout or Go module download is needed.
2. Check the service name and stack. Expand the routes and topics, then search for a path, handler, access level or destination. In the example below, `audit` matches the audit consumer and both inputs to Dispatch.
3. **Use recipe** replaces your draft. **Undo import** on the Service step restores the preceding draft. A directory with the original name can stay in place. Choose a new name before creating the copy.
4. In **Review**, check the changes. Choose **Contract ZIP** to hand the design to someone else without creating it. The download includes the recipe, events and a manifest. HTTP services also include OpenAPI and a Postman collection. A ParcelScan service includes its Protobuf schema. Studio displays the SHA-256 after checking the download. Send it through a separate trusted channel.

![A verified parcel service with 15 HTTP routes and five topics, filtered to show the three connections to audit](../assets/studio-handoff.png)

The service starts from the recipe. A ZIP can contain edits to the API documentation that a new render would lose. Studio identifies changed contract files during review. Keep the original checkout for edited source or contracts. A local plan contains the names of keys, while a new installation generates its own values. The **Generate offline** switch applies only to that creation.

Studio accepts a single recipe up to 256 KiB or a Hatch archive up to 16 MiB. The editable JSON plan fits in 96 KiB. Allow up to 32 handlers, 64 inputs and 64 outputs per handler, 16 collections, 16 simple POST inputs, 32 shared schemas and 32 custom endpoints. Use `hatch init --from` for larger plans and external Go message types.

## Review a contract change

Use **Compare** in the top bar to open two local ZIPs. On small screens look for the two opposing arrows. To check a draft before creating a service, go to **Review** and choose **Compare with ZIP**. Studio builds the current candidate in memory.

1. Choose the last released baseline and the proposed candidate. For each file, enter its SHA-256 from a trusted source if available. **Swap files** switches both files and their digests.
2. Select **Compare contracts**. Expand either version to see its complete digest and counts. Check the direction carefully when both services have the same name.
3. Filter by level or search by topic, route, field or code. In the [parcel example](BUNDLES.md#compare-two-releases), try `scans.pickup labels`.
4. Save **HTML** to read or print offline, or **JSON** for tools. Filters never change either file. Both contain the same first 256 findings and all counts as the CLI. Keep identifying details private when needed.

![Review of the affected HTTP schema and both events](../assets/studio-comparison.png)

Each ZIP is limited to 16 MiB. The comparison runs in the local Hatch process. **Inputs** returns to the selected files. Closing the dialog discards the selection and leaves the draft and service directory alone. A passing check still requires client and behavior tests.

## Find and edit routes

In **Routes**, choose **Find a route** or press `/` when focus is outside a field. Search by a path, topic, schema, field name or operation ID. The results include your unsaved changes. Use the arrow keys to select a result and press Enter to edit it. The finder opens collapsed panels for you.

![Searching for audit finds the Dispatch and AuditLog handlers in the parcel service](../assets/studio-route-finder.png)

The **Product catalog** template starts with a Product collection and an Inventory handler. Edit or remove either entry directly. When writing YAML, put `handlers: []` or `resources: []` in the recipe to remove the corresponding sample. Omitting either key restores its default.

## Reuse a schema across routes

Open [the fulfillment recipe](../examples/fulfillment.yaml) in Studio. In **Routes**, open **Shared schemas and HTTP endpoints**. The `Shipment` request is used by `POST /shipments`. The handler forwards `shipments.in` to `shipments.dispatched`.

1. Add a schema named `ShipmentStatus` in **Responses**. Set **Fields** to `status:string:required`.
2. Add an HTTP endpoint named `LookUp`. Set its method to `GET`, path to `/shipments/{id}`, operation ID to `trackShipment` and response schema to `ShipmentStatus`. Leave its request and topic blank.
3. In **Review**, search the routes for `trackShipment GET`. Download the bundle to try the request in your client or create the service to run it.

The custom endpoint validates the contract and serves an example response until you implement a shipment lookup. Use **Collection** when you need generated record storage and revision checks. Use **POST input** for a new event that needs its own request schema.

## Configure an existing checkout

Run `hatch studio` in a generated module and select **Local settings**. Try changing the log level to `debug`. Review **Changes to .env** and choose **Apply changes**. Restart the service if your runner does not reload it. Shell overrides can still take precedence. Check the final addresses with `hatch config` after automatic port selection.

![Local settings review showing only LOGGER_LEVEL changing](../assets/studio-local.png)

- Studio edits the supported local settings in `.env`. On a fresh clone it can provision a new local installation. Restore a missing environment from backup before trying to reconnect existing volumes.
- Use [`hatch secrets`](SETUP.md#manage-private-values) for key rotation and [`hatch diff`](UPGRADING.md) for source changes. The editor keeps the shared recipe and source untouched.
- For a team handoff, [export a contract bundle](BUNDLES.md) or [preview a new GitHub repository](GITHUB.md). Creating the service in Studio leaves publishing and container startup to you.

## Local access

Studio listens on `127.0.0.1` and chooses a free port by default. Use `hatch studio --no-open --port 8430` to pick one. Each start creates a private link. Anyone with that link and access to the listener can make changes in this workspace. Keep it out of recordings and issue reports. Avoid forwarding the port.

The page removes the invitation from the address bar. Reopen the link printed by the same running process if the session is lost. Studio serves its assets locally. The Go tool can contact your module proxy during creation. Stop Studio with `Ctrl+C` when finished.
