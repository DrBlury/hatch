# ![Hatch](assets/banner.jpg)

[![CI](https://github.com/DrBlury/hatch/actions/workflows/ci.yml/badge.svg)](https://github.com/DrBlury/hatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Build an event-driven Go service from your terminal.** Choose a starter, send an event and follow it through [Protoflow](https://github.com/DrBlury/protoflow) handlers. Hatch writes an ordinary Go module with tests, a Dockerfile and a recipe you can reuse.

[Quick start](#quick-start) · [Terminal](docs/CHARM_INTEGRATION.md) · [Starters](#choose-a-starter) · [Integrations](docs/INTEGRATIONS.md) · [Recipes](#reuse-a-recipe) · [Guide](docs/GETTING_STARTED.md)

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="assets/terminal.png">
  <img src="assets/terminal.gif" alt="Hatch builds a storefront with NATS JetStream, PostgreSQL and Redis and previews the project before creating it">
</picture>

*The terminal builder in action. Press `/` to filter, `Space` to toggle a tool and `Ctrl+R` to jump to review. Inspect the file list with `f`.*

## Quick start

Install with Go 1.26 or newer. Put your Go binary directory on `PATH`.

```sh
go install github.com/drblury/hatch/cmd/hatch@main
hatch
```

Choose **Create a service** to build interactively. For a first run with live traffic and no external servers, use these commands.

```sh
hatch init storefront --template orders --with-simulator
cd storefront
hatch doctor
hatch dev
```

Open the [live dashboard](http://localhost:8081/). The simulator sends a message every five seconds. In another terminal, submit an order.

```sh
curl -i http://localhost:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

The API returns `202 Accepted` with a `Location` header. GET that path to read the receipt. Three items at 1,299 cents each should produce `"total_cents":3897`. The first request may return 404 while the handlers finish.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/dashboard-dark.png">
  <img src="assets/dashboard.png" alt="The storefront service dashboard showing a minute of traffic through audit, price, receipts and simulator handlers">
</picture>

*Captured from a generated service processing orders. Filter by handler or topic, open a row for latency and throughput, or pause updates to inspect a sample.*

The [OpenAPI document](http://localhost:8080/info/openapi.html), [readiness probe](http://localhost:8080/readyz) and [Prometheus metrics](http://localhost:9090/metrics) are available while the service runs. While `hatch dev` runs, press `Tab` for local URLs, `/` to filter logs and `q` to stop. Save an edit to rebuild. A compile error leaves the previous service running. You can also start the Go module directly with `go run .`.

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
hatch init market --template catalog --database postgres \
  --kv redis --with-kv-api --tools adminer,redis-commander,mailpit,jaeger,grafana
cd market
hatch stack deps
hatch dev
```

| Choose | Available integrations |
| --- | --- |
| `--database` | SQLite, PostgreSQL, MySQL, MariaDB, CockroachDB, MongoDB, memory |
| `--kv` | In-process memory, bbolt, Redis, Valkey, Memcached, NATS JetStream KV |
| `--tools` | Mailpit, S3-compatible RustFS, Adminer, Redis Commander, Jaeger, Prometheus, Grafana |

`hatch stack deps` starts dependencies for native development. `hatch stack up` runs the whole application in containers. Stop it with `hatch stack down` to keep named volumes. The [integration guide](docs/INTEGRATIONS.md) covers credentials, ports, sample requests and storage behavior.

**Local development only.** The example endpoints have no built-in authentication. Select `--kv` alone to give handlers a store without adding HTTP routes. The `cache` starter and `--with-kv-api` enable the HTTP interface.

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

From the repository root, run `hatch init --from examples/support.yaml` to try the first recipe.

| Recipe | Flow |
| --- | --- |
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

Use `go test -short ./...` for a fast generator check. The full suite also builds and exercises generated modules. Use `task integration` for live transports and `task stores` for databases, key-value stores and tools. See the [contributing guide](CONTRIBUTING.md) for individual transports, CI and snapshot builds.

[Architecture](docs/ARCHITECTURE.md) · [MIT license](LICENSE) · [Protoflow](https://github.com/DrBlury/protoflow) · [APIWeaver](https://github.com/DrBlury/apiweaver)
