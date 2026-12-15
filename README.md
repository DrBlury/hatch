# ![Hatch](assets/banner.jpg)

[![CI](https://github.com/DrBlury/hatch/actions/workflows/ci.yml/badge.svg)](https://github.com/DrBlury/hatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Go from an empty directory to a running Go service in one command.** Hatch builds the API, [Protoflow](https://github.com/DrBlury/protoflow) handlers, storage, local infrastructure and tests. The result is a Go module you own, with a recipe you can share.

[Quick start](#quick-start) · [Terminal](docs/CHARM_INTEGRATION.md) · [Local setup](docs/SETUP.md) · [Starters](#choose-a-starter) · [Integrations](docs/INTEGRATIONS.md) · [Recipes](#reuse-a-recipe) · [Guide](docs/GETTING_STARTED.md)

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="assets/terminal.png">
  <img src="assets/terminal.gif" alt="Hatch builds a storefront with NATS JetStream, PostgreSQL and Redis and previews the project before creating it">
</picture>

*The terminal builder in action. Choose Quick start, edit the local setup and press `Ctrl+R` to review. Inspect the file list with `f`.*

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

### Place an order

```sh
hatch init storefront --profile backend --with-simulator --secret SESSION_KEY --up
cd storefront
hatch status
hatch request POST /orders -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

The API accepts the order and returns a `location`. Run `hatch request /orders/<id>` with that path. The pricing handler multiplies 3 by 1,299 and the receipt handler saves `"total_cents": 3897` in PostgreSQL. If the first read returns 404, retry when the handlers finish.

Run `hatch config` for the dashboard URL and other local addresses. `hatch request` reads the token from the private `.env`. You can keep it out of shell history.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/dashboard-dark.png">
  <img src="assets/dashboard.png" alt="The storefront service dashboard showing a minute of traffic through audit, price, receipts and simulator handlers">
</picture>

*Captured from a generated service processing orders. Filter by handler or topic, open a row for latency and throughput, or pause updates to inspect a sample.*

Stop containers with `hatch down`. Your volumes stay intact. To work on Go code, run `hatch dev --deps`. Press `Tab` for local URLs, `/` to filter logs and `q` to stop. Save an edit to rebuild. A compile error leaves the previous service running.

### Tune the setup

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

Use `go test -short ./...` for a fast generator check. The full suite also builds and exercises generated modules. Use `task integration` for live transports and `task stores` for databases, key-value stores and tools. See the [contributing guide](CONTRIBUTING.md) for individual transports, CI and snapshot builds.

[Architecture](docs/ARCHITECTURE.md) · [MIT license](LICENSE) · [Protoflow](https://github.com/DrBlury/protoflow) · [APIWeaver](https://github.com/DrBlury/apiweaver)
