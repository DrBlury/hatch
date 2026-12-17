# Follow an order from HTTP to a receipt

For Kubernetes or multiple processes, use [the shared deployment walkthrough](KUBERNETES.md). It uses the same order contract with a required `Idempotency-Key`. A retried write can recover a submitted operation by its original `Hatch-Submission-ID`.

Use this walkthrough to see where a submitted order goes, test one handler in isolation and decide what to check before shipping a change. It uses [APIWeaver](https://github.com/DrBlury/apiweaver) for HTTP and [Protoflow](https://github.com/DrBlury/protoflow) for message delivery. Hatch generates a standalone module with both libraries pinned in `go.mod`.

## Start the stack

Use Go 1.26 or newer and Docker Compose v2. The backend profile starts a protected orders API, NATS JetStream, PostgreSQL and Redis on local ports.

```sh
go install github.com/drblury/hatch/cmd/hatch@v1.0.0
hatch init storefront --profile backend --secret SESSION_KEY --up
cd storefront
hatch status --wait 30s
hatch config
```

`SESSION_KEY` is an extra random application secret available to your own code. The API uses a separate `HATCH_API_TOKEN`. The private `.env` stays in the project directory and outside version control. `hatch config` shows actual ports and public addresses. The documentation, health checks, metrics and dashboard are intended for local use.

To run without containers, start with `hatch init storefront --profile local --dev` instead. This uses SQLite, bbolt and an in-process channel. You need a C compiler and CGO. Run the remaining commands from `storefront` in a second terminal.

## Inspect the route before sending anything

```sh
hatch contracts --live
hatch api routes orders.created
hatch events
```

The route list identifies `POST /orders`, its bearer requirement and the topic it publishes. The event map shows which handler consumes that topic and what it sends next. The generated service can expose additional operations based on the recipe.

| Boundary | What to look for |
| --- | --- |
| HTTP | APIWeaver validates the request against the embedded OpenAPI document and assigns `X-Request-ID`. |
| Submission | The service allocates an order ID and publishes `orders.created`. Successful acceptance returns `202` and a local `Location`. |
| Pricing | Protoflow invokes `price` and forwards `orders.priced` with a total in integer cents. |
| Persistence | The `receipts` handler stores a record by order ID. Its `correlation_id` carries the original HTTP request ID. |
| Read | A GET at the returned location reads the completed receipt. This separate request has its own HTTP request ID. |

## Submit once

```sh
hatch request POST /orders --wait -i \
  -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

The CLI reads the local token. `-i` shows the status and selected headers of both requests. `--wait` polls the validated receipt location for up to 30 seconds. Set `--timeout 1m` for a slower stack. If the API accepted the order and the wait expired, use the suggested `hatch receipt` command to continue reading. A second POST creates another order.

A successful receipt has `state` set to `priced`, `total_cents` equal to `3897` and a `correlation_id` matching the submission’s `X-Request-ID`. Keep the order ID separate when investigating retries. It identifies the record, while each message also has its own ID.

### Resume a receipt check

Use the original `Location` and the POST's `X-Request-ID` from `-i`. For example, an order accepted at `/orders/abc` with request ID `req-123` can be checked again with the following command.

```sh
hatch receipt /orders/abc --request-id req-123 --timeout 1m
```

This sends only GET requests. It keeps polling while the service returns 404. Any other error stops the check. The CLI verifies the record ID before printing a receipt. With `--request-id` it also requires an exact match to the receipt's `correlation_id`. The GET has its own request ID, which is unrelated to the original submission.

In the [terminal menu](CHARM_INTEGRATION.md#check-an-existing-receipt), search for `/receipt` and review the GET before running it.

You can also pass a bare record ID. Hatch uses `/orders` or `/examples` according to the recipe. A [smoke check](#choose-a-check) prints a ready-to-run command. In `hatch smoke --json` use the `receipt` and `request_id` fields.

## Explore in the browser

In the running dev console press `o` or open the API explorer address shown by `hatch config`. Check the project name and select **POST /orders**. On a protected service paste just the value of `HATCH_API_TOKEN` from its `.env` in **Bearer token**. Sending a request here makes a real write. These screenshots use a disposable `storefront` on loopback with the local profile, `--with-simulator` and `--auth none`. The backend profile requires the application token.

![An order accepted in the embedded API explorer with the submission ID and receipt location](../assets/http.png)

Choose **Open receipt**. The browser retries the read briefly when the consumer is still processing the order. The result shows whether the receipt’s correlation ID matches the submission.

![Receipt for the same order with 3897 cents and matching request ID](../assets/receipt.png)

With dashboard read access enabled, [open the original request directly](TRACE.md#follow-from-the-browser) using **Open Live flow**. Unlock with the separate read key from the generated service.

Choose **Copy trace command** on a successful submission or matched receipt to query recent deliveries from the project directory. The copied command contains the original correlation ID. It uses the project’s local dashboard credential at execution time. Add `--follow` to [watch subsequent events](TRACE.md). The same ID works in **Live flow**. The browser’s client files for Go, curl, Python and Node.js omit request data by default. Review your input before including real data.

Use the topic link to open **Events**. Select `orders.created` and follow the output to `orders.priced`. The event page shows the schema, example and linked HTTP operations. Copy a local command when the topic has a compatible consumer.

![AsyncAPI explorer showing the order’s producer, consumer, next topic and example](../assets/events.png)

## Reproduce the handler locally

```sh
hatch events --example orders.created
hatch try orders.created --example
```

The example includes an order ID because it represents the message **after** the HTTP adapter. The local runner uses your handlers with a separate in-process channel and in-memory stores. It does not submit another HTTP order. Direct calls your own handlers make to outside systems still execute.

In a terminal, open `hatch` and choose **HTTP routes**. Search `/orders.created`, open the route, choose **Follow event** and then **Try locally**. Edit the sample and confirm the review. The event browser also offers the option to follow a downstream topic.

## Choose a check

| Command | Scope | Effect |
| --- | --- | --- |
| [`hatch trace <request-id>`](TRACE.md) | Recent events from one process or the shared PostgreSQL window | Read-only. Can include failures and later attempts. |
| [`hatch bundle ../service.zip`](BUNDLES.md) | Offline contract checks and client handoff | Writes the reviewed files to a new archive. |
| `hatch contracts` | Recipe, generated Go registrations, API indexes, linked publishers and request schemas | Reads project files only |
| `hatch contracts --live` | Local checks and complete served OpenAPI and AsyncAPI documents | Two unauthenticated GETs on a probe-enabled API |
| `hatch status --wait 30s` | Reachable application and selected dependencies | Readiness and connection checks |
| `hatch doctor --skip-tests` | Module, environment, registrations, event contract and OpenAPI validation | Skips project execution |
| `hatch doctor --live` | Doctor, live readiness, served contracts when available and Go tests | Executes your tests |
| `hatch smoke --json` | Live write, read and verification against this service | Retains a sample order or job. Catalog and cache flows remove the temporary record after success. |

`hatch smoke` prefers order or job submission, then catalog, then cache. For a service with probes it checks readiness and compares both contracts before sending a write. It never follows HTTP redirects. Use `hatch try` for a worker with no built-in HTTP flow.

## Share a contract or reproduce a recipe

```sh
hatch contracts
hatch api export > openapi.json
hatch events --check --json > asyncapi.json
```

`hatch api export` bundles and validates the local YAML, including manual edits. `hatch events --json` derives the document from the recipe. `--check` verifies the checked-in event document and wiring before export. Review user-defined examples and descriptions before sharing files.

From the Hatch repository, inspect a recipe in memory without building the module or creating a private environment.

```sh
hatch contracts --from examples/fulfillment.yaml
hatch api routes --from examples/fulfillment.yaml
hatch events --from examples/fulfillment.yaml
```

## Test a broker outage

Use the disposable `storefront` stack from this guide. These commands interrupt its event traffic. Run them in the project directory with no external Compose project override.

```sh
docker compose stop broker
hatch status
hatch request GET /healthz
hatch request GET /readyz
```

The status and readiness commands should exit with an error after the clients detect the disconnect. Liveness stays at HTTP 200. Readiness returns 503. During a known Core NATS or JetStream disconnect, the orders API refuses a submission without handing out a receipt. A smoke check also stops before writing.

```sh
docker compose start broker
hatch status --wait 1m
hatch contracts --live
hatch smoke
```

The clients normally reconnect on their own after a short outage. The final command creates a new order and verifies its receipt. If you already have a receipt URL, check it again with `hatch receipt /orders/<id>` using the real ID. Repeating a successful POST on this local profile creates another order. For persistent admission keys across replicas, follow the [shared PostgreSQL workflow](KUBERNETES.md#what-commits-together).

## Stop and investigate

Use `hatch down` inside the generated service to stop containers while keeping named volumes. For a native dev session, press `q` first. If the running document differs, rebuild with `hatch up` or restart the dev session after fixing the local checks. If an older service lacks event routes, follow the [upgrade guide](UPGRADING.md). See [delivery and recovery](ARCHITECTURE.md#delivery-and-recovery) for retry, outbox and persistence boundaries.
