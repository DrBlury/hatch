<h1 align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="assets/banner.jpg">
    <img src="assets/banner.gif" width="100%" alt="Hatch · An ASCII capsule opens around a rotating command prompt">
  </picture>
</h1>

[![CI](https://github.com/DrBlury/hatch/actions/workflows/ci.yml/badge.svg)](https://github.com/DrBlury/hatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Go from an empty directory to a running Go service in one command.** Hatch builds the [APIWeaver](https://github.com/DrBlury/apiweaver) HTTP API, [Protoflow](https://github.com/DrBlury/protoflow) handlers, storage, local infrastructure and tests. The result is a Go module you own, with a recipe you can share.

[Quick start](#quick-start) · [Business scenarios](#run-a-business-scenario) · [Follow an order](docs/WORKFLOW.md) · [Terminal](docs/CHARM_INTEGRATION.md) · [Local setup](docs/SETUP.md) · [Starters](#choose-a-starter) · [Integrations](docs/INTEGRATIONS.md) · [Recipes](#reuse-a-recipe) · [Guide](docs/GETTING_STARTED.md)

## Quick start

Install with Go 1.26 or newer. Put your Go binary directory on `PATH`.

```sh
go install github.com/drblury/hatch/cmd/hatch@main
hatch
```

Choose **Quick start** and name your service. Review the infrastructure, edit settings and pick how to start. For the same workflow in a script, choose one of three profiles.

| Profile | Included | Start it |
| --- | --- | --- |
| `local` | In-process events, SQLite records and bbolt keys | `hatch init shop --profile local --dev` |
| `backend` | NATS JetStream, PostgreSQL and Redis | `hatch init shop --profile backend --up` |
| `full` | Backend, mail, S3-compatible storage, data browsers, traces and dashboards | `hatch init shop --profile full --up` |

The profiles include an orders API with bearer authentication, health probes, metrics and a live dashboard. Each project gets its own random credentials and free local ports. Native SQLite needs a C compiler. The container stacks need Docker Compose v2.

## Run a business scenario

Can two orders reserve the last unit? What if payment arrives before the invoice? Generate a service that answers these questions with a working API, a SQL journal, Go tests and an executable case study.

```sh
hatch scenarios
hatch init warehouse --scenario inventory --profile backend --up
cd warehouse
hatch exercise --scope trial-01
hatch exercise --check trial-01
```

The first run sends **16 commands** through APIWeaver and Protoflow. It verifies the original receipt on retry, a conflict on changed input, 12 applied operations and four expected rejections. The second run reads the history, receipts and final stock again. Run `hatch down` to stop the stack.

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

```sh
hatch init storefront --profile backend --with-simulator --secret SESSION_KEY --up
cd storefront
hatch contracts --live
hatch request POST /orders --wait -i -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

APIWeaver validates the order. Protoflow delivers `orders.created` to the pricing handler and `orders.priced` to the receipt handler. The CLI submits just once, then follows the receipt until PostgreSQL returns **3,897 cents**. The CLI checks the record ID and matches its `correlation_id` to the first `X-Request-ID`. If a wait times out, use `hatch receipt` or choose **Check a receipt** in the project menu to resume the read without resubmitting the order.

[![HTTP explorer showing the completed order and its matching request ID](assets/receipt.png)](docs/WORKFLOW.md)

`hatch contracts --live` is read-only. For a repeatable end-to-end test, run `hatch smoke --json`. It submits its own sample order, verifies the receipt and leaves it in the local database.

Run `hatch config` for the dashboard URL and other local addresses. `hatch request` reads the token from the private `.env`. You can keep it out of shell history.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/dashboard-dark.png">
  <img src="assets/dashboard.png" alt="The storefront service dashboard showing a minute of traffic through audit, price, receipts and simulator handlers">
</picture>

*Captured from a generated service processing orders. Filter by handler or topic, open a row for latency and throughput, or pause updates to inspect a sample.*

Stop containers with `hatch down`. Your volumes stay intact. To work on Go code, run `hatch dev --deps`. Press `Tab` for local URLs, `/` to filter logs and `q` to stop. Save an edit to rebuild. A compile error leaves the previous service running.

## Trace a change across the service

Open `hatch` inside a project. Search **HTTP routes** for `POST /orders`, choose **Follow event** and inspect the example. Follow the next topic or choose **Try locally** to edit the payload and run the actual handlers on an isolated channel.

[![Hatch showing the order’s event flow and sample payload in the terminal](assets/terminal-events.png)](docs/EVENTS.md)

```sh
hatch api routes orders.created
hatch events
hatch try orders.created --example
hatch contracts
```

The [order walkthrough](docs/WORKFLOW.md) connects both browser explorers to the CLI. The [event guide](docs/EVENTS.md) shows how to add a publisher, export OpenAPI and AsyncAPI documents and test custom handlers. For an existing service, [compare it with current templates](docs/UPGRADING.md) before merging changes.

## Tune the setup

```sh
hatch setup -i
hatch setup --port api=8210 --set level=debug,retries=3 --dry-run
hatch secrets list
hatch doctor --live
```

The [setup guide](docs/SETUP.md) covers private credentials, port allocation, broker settings, replay and troubleshooting. After cloning a generated module, run `hatch setup` to prepare a new local environment.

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

**Local development only.** Profiles protect application routes. Use `--auth bearer` to enable the same protection on a custom starter. Metrics, monitoring, documentation and probes stay open on loopback by default. Select `--kv` alone to give handlers a store without adding HTTP routes. The `cache` starter and `--with-kv-api` enable the HTTP interface.

## Extend a service

From inside the generated project, add two handlers and pass a message through them. `hatch try` runs the project's Go code on an isolated channel, even when your configured broker is offline.

```sh
hatch add Dispatch --type json --consume shipments.in --publish shipments.dispatched
hatch add RecordShipment --type raw --consume shipments.dispatched
hatch try shipments.in --data '{"order_id":"demo","tracking_number":"A42"}'
```

For an API-enabled service, a single command adds five HTTP operations, request validation, an OpenAPI contract and storage.

```sh
hatch api add-resource Ticket --path /tickets \
  --properties title:string:required,priority:integer,closed:boolean \
  --publish tickets.changed
hatch add TicketChanged --type json --consume tickets.changed
hatch inspect
hatch doctor
```

`hatch dev` picks up the new code automatically. Collections use the selected application database. The default `orders` service starts in memory and can switch to MongoDB with `MONGO_URL`. See [the resource guide](docs/GETTING_STARTED.md#work-with-stored-records) for paging, conditional updates and change delivery.

## Reuse a recipe

`hatch.yaml` contains the generation inputs, including handlers, schemas, resources and endpoints added with Hatch. It never needs your `.env`. Replaying a recipe generates a new service and leaves the original alone. Keep your custom Go code in source control.

```sh
cd ..
hatch init wholesale --from storefront/hatch.yaml --module example.com/wholesale --dry-run
```

From the repository root, run `hatch init --from examples/storefront.yaml --up` to launch the first recipe in Docker.

| Recipe | Flow |
| --- | --- |
| [Storefront](examples/storefront.yaml) | Set a JetStream group, API port, request timeout and two application secrets. |
| [Support tickets](examples/support.yaml) | Store a ticket, publish changes and log each notification. |
| [Fulfillment](examples/fulfillment.yaml) | Price an order and expose a validated shipment endpoint. |
| [Protobuf relay](examples/relay.yaml) | Forward Protobuf messages between two NATS JetStream subjects. |
| [Local cache](examples/keyring.yaml) | Store expiring keys in a bbolt file without starting any containers. |
| [Workshop](examples/workshop.yaml) | Process orders with PostgreSQL, Redis and all seven tools. |

## Development

```sh
git clone https://github.com/DrBlury/hatch.git
cd hatch
go install ./cmd/hatch
go test ./...
```

Every new module includes its own `CONTRIBUTING.md`, CI workflow and embedded contract tests. To develop across repositories, see [testing local library changes](CONTRIBUTING.md#test-local-library-changes).

Use `go test -short ./...` for a fast generator check. The full suite also builds and exercises generated modules. Use `task integration` for live transports and `task stores` for databases, key-value stores and tools. See the [contributing guide](CONTRIBUTING.md) for individual transports, CI and snapshot builds.

[Architecture](docs/ARCHITECTURE.md) · [How the ASCII animation works](tools/banner/README.md) · [MIT license](LICENSE) · [Protoflow](https://github.com/DrBlury/protoflow) · [APIWeaver](https://github.com/DrBlury/apiweaver)
