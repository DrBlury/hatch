<h1 align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="assets/brand/banner.svg">
    <img src="assets/banner.gif" width="100%" alt="Hatch · An ASCII capsule opens around a rotating command prompt">
  </picture>
</h1>

[![CI](https://github.com/DrBlury/hatch/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/DrBlury/hatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Build a Go service you can follow from the first HTTP request to the last worker.** Start in a local browser, in the terminal or from a recipe. Hatch generates Go source, [APIWeaver](https://github.com/DrBlury/apiweaver) routes, [Protoflow](https://github.com/DrBlury/protoflow) handlers, storage, Compose infrastructure, contracts and tests. The service runs independently of the generator.

[Quick start](#quick-start) · [Features and limits](docs/FEATURES.md) · [Studio](docs/STUDIO.md) · [Terminal](docs/CHARM_INTEGRATION.md) · [Kubernetes](docs/KUBERNETES.md) · [Operations](docs/QUEUES.md) · [Roadmap](ROADMAP.md) · [Brand kit](assets/brand/README.md)

## Quick start

**Try your own request.** Download [`hatch-start.html` for v1.0.0](https://github.com/DrBlury/hatch/releases/download/v1.0.0/hatch-start.html) and open it in your browser. The Go generator runs in the tab. Inspect the source ZIP before you [run the service](docs/STUDIO.md#download-a-source-project). The [hosted Starter](https://csr.sh/hatch) ships separately and may use a different version.

**Work locally.** [Download and verify a release binary](docs/GETTING_STARTED.md#verify-a-download) or use Go 1.26 or newer with your Go binary directory on `PATH`.

```sh
go install github.com/drblury/hatch/cmd/hatch@v1.0.0
hatch studio
```

Run `hatch --version` to confirm the installed CLI. For a terminal menu run `hatch`. To script a first service, [pick a profile](docs/FEATURES.md#starting-points). Generated modules use [Protoflow v1.0.0](https://github.com/DrBlury/protoflow/tree/v1.0.0) for messaging and [APIWeaver v1.0.0](https://github.com/DrBlury/apiweaver/tree/v1.0.0) when HTTP is enabled. [Upgrading an existing service](docs/UPGRADING.md) requires reviewing the source and dependencies together.

**Already have an app?** Choose the smallest input you have.

- **An APIWeaver or OpenAPI document.** Run `hatch api import ./openapi.yaml` for a read-only inventory. In local Studio choose **Keep API routes** to [bring in several operations](docs/API_IMPORT.md), including path, query and header parameters. Review unsupported cases, synthetic replies and real queue submissions before exporting.
- **A form or a single POST.** [Open the request editor](docs/STUDIO.md#use-a-request-from-your-app) with synthetic JSON, HTTP or cURL without credentials. Choose **Receive a webhook** for a background job or **Save and edit records** for [form submissions](docs/STUDIO.md#save-data-from-a-form). [Set validation rules](docs/STUDIO.md#match-a-client-without-an-openapi-file) and try a body under **Review service**.

[![Hatch Studio with a webhook selected beside an existing Go module](assets/studio-start.png)](docs/STUDIO.md#start-with-your-own-service)

| If your app needs to… | Choose | What you supply |
| --- | --- | --- |
| Keep and edit data | Save and edit records | A name is enough. Rename the suggested `title` field or use your own JSON. |
| Process a POST in the background | Receive a webhook | Keep the default path or [reuse a request](docs/STUDIO.md#use-a-request-from-your-app) from JSON, a POST or OpenAPI. |
| Consume and forward events | Process messages | Enter one topic or several separated by commas. Each can receive JSON from a local HTTP client. |

Hatch rechecks your example bodies when you review the service. **[Try one your app rejects](docs/STUDIO.md#when-the-preview-disagrees-with-your-app)** as well. If the preview accepts it, choose **My app rejects this** to edit a rule. The next review shows whether that edit broke an earlier example. [Keep those cases in CI](docs/CLIENT_REQUESTS.md).

In local Studio choose **Review service** and **Create service**. Start `hatch dev` in the new folder. When the [console](docs/CHARM_INTEGRATION.md#test-a-request) says **running**, press `t` to review a sample, then `Enter` to send it once. After a published message, press `f` to see the handlers for this request. The console uses the local keys for you.

A parent Go application stays in place. The webhook accepts JSON with HTTP 202. An imported preview can exercise client contracts with synthetic replies. Supply your own calculations, authorization and business effects before serving real clients.

The default guided local service uses in-process events and needs no broker. Records use SQLite by default, which needs CGO and a C compiler. Turn off **Keep records after restart** for a memory-only trial. Choose **Full builder** for a shared transport, another database, multiple routes or local tools.

Prefer the keyboard? Run `hatch` and choose **Quick start**. To script the whole launch, pick one of these profiles.

| Profile | Included | Start it |
| --- | --- | --- |
| `local` | In-process events, SQLite records and bbolt keys | `hatch init shop --profile local --dev` |
| `backend` | NATS JetStream, PostgreSQL and Redis | `hatch init shop --profile backend --up` |
| `full` | Backend, mail, S3-compatible storage, data browsers, traces and dashboards | `hatch init shop --profile full --up` |

With the default starter, the profiles include an orders API with bearer authentication, health probes, metrics and a dashboard with read access to recent events. Hatch generates independent credentials and checks local ports when preparing the installation. Native SQLite needs a C compiler. The container stacks need Docker Compose v2.

## Survive a lost worker

Choose **Kubernetes** in the local builder or run the commands below. This creates a Helm chart and starts a development database on your computer. It leaves your cluster untouched.

```sh
hatch init checkout --target kubernetes
cd checkout
hatch cluster
hatch dev --deps
```

Run this in a second terminal inside `checkout`. Repeat it with the same key and body to recover the same receipt.

```sh
hatch request POST /orders --key checkout-4711 --wait -i \
  -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

**What happens if the worker vanishes?** Before commit, another worker can retry. After commit, the inbox recognizes the delivery. PostgreSQL commits the participating business writes, the inbox record and the outgoing messages together. The orders starter increments sales totals so duplicate changes are observable. The database and retained message identities must survive. External effects need an idempotent recipient.

| Where it runs | Default | What you supply |
| --- | --- | --- |
| `--target shared` | Start API and workers together locally or separately on shared PostgreSQL | One durable database and shared credentials |
| `--target kubernetes` | Two APIs and three workers for orders, read-only operations, internal probes | Existing cluster, image, Secrets and external PostgreSQL |
| `--scaling queue` or `--scaling idle` | Keep a worker warm for bursts or allow a cold start from zero | Kubernetes target, KEDA and a separate read-only database login |

A worker can also freeze while a transaction is open. The [database-side time limits](docs/KUBERNETES.md#when-a-worker-freezes) help release its locks even if the pod cannot run cleanup. For a smaller database, expand **Database capacity** in the builder or try `hatch cluster --budget 64` to [size the chart](docs/KUBERNETES.md#sizing-and-shutdown) before deployment.

[Build your own reservations API](docs/KUBERNETES.md#start-with-a-real-interface) · [Verify worker crashes and 10,000 orders](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) · [Review the limits](docs/KUBERNETES.md#what-commits-together)

**Try a lost response.** The [returns example](examples/returns/README.md) imports a warehouse API, drops an actual HTTP 202 and kills the API process. Retry with the same key and inspect the credit and audit records after both consumers run.

## Build a service that waits for two teams

[Run the settlement example](examples/settlement/README.md) from an empty project. Billing and audit each receive a copy of the same event. One reply arrives twice. A deadline decides when to stop waiting. The example records a single outcome and lets you check the actual database revision.

| When you need to… | Start here |
| --- | --- |
| Give handlers independent queues or wait for several results | [Subscriptions, joins and timers](docs/WORKFLOWS.md) |
| Route to different HTTPS APIs and review a lost reply | [Recipients, mapping and reconciliation](docs/DESTINATIONS.md) |
| Prevent a repeating crash from occupying workers | [Inspect interrupted deliveries and opt into holds](docs/QUEUES.md#when-a-worker-keeps-disappearing) |
| Give operators individual access and audit their decisions | [OpenID Connect and topic grants](docs/OIDC.md) |
| Plan an upgrade or check the actual deployment | [PostgreSQL grants, migration, preflight and restore](docs/POSTGRES.md) |

## Try a complete service

Choose **Browse examples** in Studio or the terminal. The recipes ship in the binary. Search for `Protobuf` to open a service with two HTTP inputs, typed messages, SQLite delivery and a dashboard. The Go binding is included.

```sh
hatch examples
hatch init --from example:parcel-scans
cd parcel-scans
hatch try scans.drop --example
hatch dev
```

[![One typed parcel scan travels to the tracking and audit handlers](assets/parcel-routing.svg)](docs/PROTOBUF.md)

For a failure case, [stop and restart the service, then retry one branch](docs/RECOVERY.md). That exercise builds a separate `dispatch` service with SQLite.

The [walkthrough](docs/PROTOBUF.md) follows a scan from APIWeaver through Protoflow, tests a rejected payload and opens the generated schema in Protobuf VSC.

## Connect two inputs and two outputs

A parcel can arrive from the website or the shop. Both should notify stock and audit. In [Studio](docs/STUDIO.md), choose **Add parcel example** under **Routes** to generate both HTTP endpoints, a dispatch handler and the two consumers. To run the complete walkthrough directly, open [parcel-desk.yaml](examples/parcel-desk.yaml) in Studio or run `hatch init --from example:parcel-desk --dev` in an empty directory.

[![POST to the web or shop path, dispatch an order and forward to stock and audit](assets/brand/workflow.svg)](docs/STUDIO.md)

To build just the messaging portion in a fresh project, run the following commands. Each input triggers dispatch independently.

```sh
hatch init parcels --template minimal --operations read
cd parcels
hatch add Dispatch --type json --consume orders.web,orders.shop \
  --publish stock.reserve,audit.orders
hatch add Observe --type json --consume stock.reserve,audit.orders
hatch try orders.web --data '{"sku":"glaze","quantity":3}'
hatch try orders.shop --data '{"sku":"clay","quantity":2}'
hatch contracts
```

`hatch try` runs the Go handlers on an isolated channel. The sample consumers log each delivery. Add your own business logic and make each destination safe to retry. On this local channel the first publication can succeed before the second fails. Shared and Kubernetes targets enqueue all returned outputs together. [Read about multi-topic delivery](docs/EVENTS.md).

<details>
<summary><strong>See the live trace of a parcel sent through Studio’s generated service</strong></summary>

![A request on orders.web delivered to stock.reserve and audit.orders](assets/studio-fanout.png)

One correlation ID links three messages. Each destination receives a separate message ID. [Run this example](docs/STUDIO.md#send-the-two-requests) and follow the other input.

</details>

## Run a business scenario

Can two orders reserve the last unit? What if payment arrives before the invoice? Generate a service that answers these questions with a working API, a SQL journal, Go tests and an executable case study.

```sh
hatch scenarios
hatch init warehouse --scenario inventory --profile backend --up
cd warehouse
hatch exercise --scope trial-01
hatch exercise --check trial-01
```

The first exercise sends **16 distinct commands** through APIWeaver and Protoflow. It verifies the original receipt on retry, a conflict on changed input, 12 applied operations and four expected rejections. The second run reads the history, receipts and final stock again. Run `hatch down` to stop the stack.

| Choose a scenario | Decisions you can inspect | Applied / rejected |
| --- | --- | ---: |
| [`inventory`](examples/inventory.yaml) | Hold multiple SKUs together, replenish after a shortage and catch a cancellation that arrives before the order. | 12 / 4 |
| [`reconciliation`](examples/reconciliation.yaml) | Allocate early EUR payments, reverse receipts and protect the balance against duplicates and overpayment. | 11 / 4 |
| [`rollout`](examples/rollout.yaml) | Collect independent approvals, order telemetry batches and simulate rollback when a canary exceeds its error budget. | 9 / 5 |

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="assets/warehouse.png">
  <img src="assets/terminal.gif" alt="Hatch previews warehouse reservations, invoice reconciliation and canary releases, then reviews a warehouse service on JetStream, PostgreSQL and Redis">
</picture>

*In `hatch`, choose **Business scenarios**, pick the workflow and infrastructure, then inspect the planned files with `f`. For a native run with SQLite, use `--profile local --dev` and run `hatch exercise` in a second terminal.*

[Read the walkthrough](docs/SCENARIOS.md) for individual API calls, recovery after outages and a guide to adding new rules.

## Place an order

Start a different service from its parent directory. This example uses a protected API and persists the receipt in PostgreSQL.

```sh
hatch init storefront --profile backend --with-simulator --secret SESSION_KEY --up
cd storefront
hatch contracts --live
hatch request POST /orders --wait -i -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

APIWeaver validates the order. Protoflow delivers `orders.created` to the pricing handler and `orders.priced` to the receipt handler. The CLI submits just once, then follows the receipt until PostgreSQL returns **3,897 cents**. The CLI checks the record ID and matches its `correlation_id` to the first `X-Request-ID`. If a wait times out, use `hatch receipt` or choose **Check a receipt** in the project menu to resume the read without resubmitting the order.

[![HTTP explorer showing the completed order and its matching request ID](assets/receipt.png)](docs/WORKFLOW.md)

`hatch contracts --live` is read-only. For a repeatable end-to-end test, run `hatch smoke --json`. It submits its own sample order, verifies the receipt and leaves it in the local database.

## Trace a change across the service

After a publishing request, choose **Open Live flow** in the [local API explorer](docs/TRACE.md#follow-from-the-browser). Check the service name and unlock with the read key from `.env`. The timeline opens on the original submission, including after a retry or a matched receipt. You can also choose **Copy trace command** and run it in the service folder. Add `--follow` to watch for new deliveries.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/dashboard-dark.png">
  <img src="assets/dashboard.png" alt="One minute of measured activity in the storefront price, receipts, simulator and audit handlers">
</picture>

*Captured on a local storefront with the simulator enabled. One order passes through multiple handlers. The graph counts attempts, including failures.*

| Question | Where to look |
| --- | --- |
| Which routes and topics should be connected? | [`hatch events` and the contract explorers](docs/EVENTS.md) |
| What did the worker process? | [`hatch trace`](docs/TRACE.md) returns up to 512 observations. Shared targets search a bounded PostgreSQL history across replicas. Local targets search the latest events in one process. |
| Was the record saved? | [`hatch receipt`](docs/WORKFLOW.md#resume-a-receipt-check) checks the stored result. |
| Can I retry one failed delivery? | Choose a SQLite or PostgreSQL **message transport** with [`--operations replay`](docs/SETUP.md#follow-messages-and-handle-dead-letters). A separate operator key unlocks replay. |

### Recover one branch from the terminal

Open [`hatch dlq -i`](docs/QUEUES.md) inside a running SQL queue service. Press `/` on the topic list to find a request across every subscribed queue. You can also run `hatch dlq --correlation-id "$REQUEST_ID" --json` after a restart. Inspect one delivery and press `t` to follow its recent path. A reader can inspect metadata. An operator can confirm one replay after fixing the cause. The shell command `hatch dlq replay <topic> <queue-id>` prints a preview until you supply a reviewed revision.

[Set a delivery limit](docs/SETUP.md#choose-how-often-work-can-run) before rollout. One handler retry on each of two SQL deliveries can run a failing handler four times. Hatch Studio and `hatch config` show how these settings combine.

[![Terminal trace of one stock reservation through publication, failure, replay and successful processing alongside a single audit delivery](assets/terminal-recovery.png)](docs/QUEUES.md)

[Try the recovery lab](docs/RECOVERY.md). Fail the stock branch while audit succeeds, restart the service and replay only the failed delivery. Check the original message and correlation IDs after recovery.

Stop containers with `hatch down`. Your volumes stay intact. To work on Go code, run `hatch dev --deps`. Press `o` to open the local API explorer when enabled, `t` to review an available request, `Tab` for local URLs, `/` to filter logs and `q` to stop. Save an edit to rebuild. A compile error leaves the previous service running.

## Share with a team

In [Hatch Studio](docs/STUDIO.md#open-a-shared-service), download a **Contract ZIP** in Review. A teammate can open it in **Service**, check the SHA-256 and search the routes and topics before creating a copy.

[![Checking the route from the web and shop inputs to the audit handler in a shared parcel service](assets/studio-handoff.png)](docs/STUDIO.md#open-a-shared-service)

For a checked-out service, run these commands inside the module. The first packages its actual contracts. The remaining commands work independently of the checkout.

```sh
hatch bundle ../storefront.zip --json
hatch bundle verify ../storefront.zip
hatch api routes --from ../storefront.zip
hatch events --from ../storefront.zip
hatch init wholesale --from ../storefront.zip --dry-run
```

The [bundle](docs/BUNDLES.md#use-a-bundle-without-extracting-it) contains the recipe, AsyncAPI, a manifest and, for HTTP services, OpenAPI and a Postman collection. The [typed parcel example](docs/PROTOBUF.md) adds its `.proto` schema. It excludes `.env` and Go source code. Review schema examples and use `--sha256` with a digest from a trusted source when exchanging files.

To start a new GitHub repository, preview the initial commit in a fresh generated project with `hatch github owner/repo`. Publishing requires `--publish`. To create and push in one command, pass `--github owner/repo` to `hatch init`. The repository defaults to private. Hatch checks the generated baseline and refuses existing repositories. [Review permissions, scope and recovery](docs/GITHUB.md).

## Review a contract change

A shipping client sends three labels. A proposed release lowers the limit from eight to two. [Run this example](docs/BUNDLES.md#compare-two-releases) to see which HTTP schema and event payloads would change.

[![Hatch Studio showing the three definitions affected by a smaller label limit](assets/studio-comparison.png)](docs/STUDIO.md#review-a-contract-change)

In **Studio**, choose **Compare** for two ZIPs or **Compare with ZIP** to check your current plan. In CI, run `hatch bundle compare released.zip proposed.zip --check --json`. A risk or a change that needs review fails the check after writing the report. Use `--html` in place of `--json` for a printable offline review.

## Tune the setup

```sh
hatch setup -i
hatch setup --port api=8210 --set level=debug,retries=3 --dry-run
hatch secrets list
hatch doctor --live
```

Use [`hatch studio`](docs/STUDIO.md#configure-an-existing-checkout) for a browser review of local settings. The [setup guide](docs/SETUP.md) covers private credentials, port allocation, broker settings, replay and troubleshooting. After cloning a generated module, run `hatch setup` to prepare a new local environment.

## Choose a starter

Run `hatch init` for interactive setup or `hatch templates show orders` to inspect a starter. All seven run locally with the default in-memory channel.

| Starter | What you can do immediately |
| --- | --- |
| `worker` · default | Send a JSON job to `jobs.in` and log its SHA-256 fingerprint. |
| `minimal` | Start with an empty registry. Add just the handlers and HTTP routes you need. |
| `pipeline` | Follow simulated events from `simulator.input` through `simulator.output` to an audit handler. |
| `api` | POST a named job to `/examples` and look up its processed receipt. |
| `orders` | Submit an order over HTTP, calculate the price in integer cents and retrieve the result. |
| `catalog` | Create, list, read, replace and delete products. Protect changes with ETags and consume `products.changed` events. |
| `cache` | Store expiring strings at `/kv/{key}` or process `cache.put` events and emit `cache.stored`. |

Choose a transport with `--transport`. Use `channel`, `io`, `sqlite` or `http` locally, or start a generated Docker Compose stack for `nats`, `nats-jetstream`, `rabbitmq`, `kafka`, `postgres` or `aws`. The AWS development stack runs SNS and SQS through Moto.

## Connect your local stack

Choose storage independently from message delivery. Hatch generates Go adapters, configuration, readiness checks and a matching Compose file. Try `hatch integrations` for the full list.

```sh
hatch init market --template catalog --database postgres --auth bearer --auto-ports \
  --kv redis --with-kv-api --tools adminer,redis-commander,mailpit,jaeger,grafana
cd market
hatch dev --deps
```

| Choose | Available integrations |
| --- | --- |
| `--database` | SQLite, PostgreSQL, MySQL, MariaDB, CockroachDB, MongoDB, memory |
| `--kv` | In-process memory, bbolt, Redis, Valkey, Memcached, NATS JetStream KV |
| `--tools` | Mailpit, S3-compatible RustFS, Adminer, Redis Commander, Jaeger, Prometheus, Grafana |

`hatch stack deps` starts dependencies for native development. `hatch stack up` runs the whole application in containers. Stop it with `hatch stack down` to keep named volumes. The [integration guide](docs/INTEGRATIONS.md) covers credentials, ports, sample requests and storage behavior.

**Keep the Compose stack private.** Profiles protect application routes. Use `--auth bearer` to enable the same protection on a custom starter. Metrics, handler counters, documentation and probes stay open on loopback by default. Keep the listeners private. Select `--kv` alone to give handlers a store without adding HTTP routes. The `cache` starter and `--with-kv-api` enable the HTTP interface.

## Extend a service

In an API-enabled service, add five HTTP operations, request validation, an OpenAPI contract and storage.

```sh
hatch api add-resource Ticket --path /tickets \
  --properties title:string:required,priority:integer,closed:boolean \
  --publish tickets.changed
hatch add TicketChanged --type json --consume tickets.changed
hatch inspect
hatch doctor
```

`hatch dev` picks up the new code automatically. Collections use the selected application database. Without a profile, shared target or explicit database, the `orders` starter starts in memory and can switch to MongoDB with `MONGO_URL`. See [the resource guide](docs/GETTING_STARTED.md#work-with-stored-records) for paging, conditional updates and change delivery.

## Reuse a recipe

`hatch.yaml` contains the generation inputs, including handlers, schemas, resources and endpoints added with Hatch. It never needs your `.env`. Replaying a recipe generates a new service and leaves the original alone. Keep your custom Go code in source control.

```sh
cd ..
hatch init wholesale --from storefront/hatch.yaml --module example.com/wholesale --dry-run
```

From the Hatch repository root, run `hatch init --from examples/storefront.yaml --up` to launch the first recipe in Docker.

| Recipe | Flow |
| --- | --- |
| [Storefront](examples/storefront.yaml) | Set a JetStream group, API port, request timeout and two application secrets. |
| [Parcel desk](examples/parcel-desk.yaml) | Route two storefronts to stock and audit, trace each message and enable SQLite dead-letter replay. |
| [Support tickets](examples/support.yaml) | Store a ticket, publish changes and log each notification. |
| [Fulfillment](examples/fulfillment.yaml) | Price an order and expose a validated shipment endpoint. |
| [Protobuf relay](examples/relay.yaml) | Forward Protobuf messages between two NATS JetStream subjects. |
| [Local cache](examples/keyring.yaml) | Store expiring keys in a bbolt file without starting any containers. |
| [Workshop](examples/workshop.yaml) | Process orders with PostgreSQL, Redis and all seven tools. |

## Development

Use the [v1.0.0 source](https://github.com/DrBlury/hatch/tree/v1.0.0) for the code and tests behind this release. Native archives contain the CLI, user guides and examples. To contribute to the current branch, start from a checkout.

```sh
git clone https://github.com/DrBlury/hatch.git
cd hatch
go install ./cmd/hatch
go test ./...
```

Every new module includes its own `CONTRIBUTING.md`, CI workflow and embedded contract tests. To develop across repositories, see [testing local library changes](CONTRIBUTING.md#test-local-library-changes).

Use `go test -short ./...` for a fast generator check. The full suite also builds and exercises generated modules. Use `task integration` for live transports and `task stores` for databases, key-value stores and tools. See the [contributing guide](CONTRIBUTING.md) for individual transports, CI and snapshot builds.

[Upgrade an existing module](docs/UPGRADING.md) · [Architecture](docs/ARCHITECTURE.md) · [How the ASCII animation works](https://github.com/DrBlury/hatch/blob/v1.0.0/tools/banner/README.md) · [MIT license](LICENSE) · [Protoflow](https://github.com/DrBlury/protoflow) · [APIWeaver](https://github.com/DrBlury/apiweaver)
