# Build a service in Hatch Studio

Use a local browser to design a Go service, inspect its files and share the recipe. In an existing project, Studio can also configure that checkout’s private environment.

```sh
go install github.com/drblury/hatch/cmd/hatch@main
hatch studio
```

Run this from the directory where you want the new folder. Use **Hatch Studio** in the [terminal menu](CHARM_INTEGRATION.md) for the same workflow. Open the private link printed in the terminal if the browser stays closed. Keep that terminal running.

![Hatch Studio showing the three business cases and a preview of the service](../assets/studio-start.png)

## Follow a parcel from two storefronts

An online shop and a physical store send different requests. Both should trigger a stock check and an audit log. Add the example to the warehouse service to see the routing alongside a stateful order workflow.

1. In **Service**, name the project `parcel-desk`. Select **Warehouse reservations**. Set a Go module path if you already know where the code will live.
2. In **Stack**, keep the local profile. Change **Message transport** to **SQLite** and **Dashboard access** to **Read + SQL replay**. The records database and the message queue are separate choices. Native SQLite needs Go, CGO and a C compiler.
3. In **Routes**, choose **Add parcel example**. Inspect the two POST routes, the dispatch handler and both consumers. Change the topics to adapt it to another service. The generator checks the wiring before you can create the project.
4. In **Settings**, keep bearer authentication. Optionally add `SESSION_KEY` as an application secret name. Hatch generates the value on disk. Check the port selections and retry settings.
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

## Configure an existing checkout

Run `hatch studio` in a generated module and select **Local settings**. Try changing the log level to `debug`. Review **Changes to .env** and choose **Apply changes**. Restart the service if your runner does not reload it. Shell overrides can still take precedence. Check the final addresses with `hatch config` after automatic port selection.

![Local settings review showing only LOGGER_LEVEL changing](../assets/studio-local.png)

- Studio edits the supported local settings in `.env`. On a fresh clone it can provision a new local installation. Restore a missing environment from backup before trying to reconnect existing volumes.
- Use [`hatch secrets`](SETUP.md#manage-private-values) for key rotation and [`hatch diff`](UPGRADING.md) for source changes. The editor keeps the shared recipe and source untouched.
- For a team handoff, [export a contract bundle](BUNDLES.md) or [preview a new GitHub repository](GITHUB.md). Creating the service in Studio leaves publishing and container startup to you.

## Local access

Studio listens on `127.0.0.1` and chooses a free port by default. Use `hatch studio --no-open --port 8430` to pick one. Each start creates a private link. Anyone with that link and access to the listener can make changes in this workspace. Keep it out of recordings and issue reports. Avoid forwarding the port.

The page removes the invitation from the address bar. Reopen the link printed by the same running process if the session is lost. Studio serves its assets locally. The Go tool can contact your module proxy during creation. Stop Studio with `Ctrl+C` when finished.
