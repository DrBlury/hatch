# ![Hatch](assets/banner.jpg)

[![CI](https://github.com/DrBlury/hatch/actions/workflows/ci.yml/badge.svg)](https://github.com/DrBlury/hatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Build an event-driven Go service from your terminal.** Choose a starter, send an event and follow it through [Protoflow](https://github.com/DrBlury/protoflow) handlers. Hatch writes an ordinary Go module with tests, a Dockerfile and a recipe you can reuse.

[Quick start](#quick-start) · [Starters](#choose-a-starter) · [Recipes](#reuse-a-recipe) · [Guide](docs/GETTING_STARTED.md) · [Architecture](docs/ARCHITECTURE.md)

## Quick start

Install with Go 1.26 or newer. Put your Go binary directory on `PATH`.

```sh
go install github.com/drblury/hatch/cmd/hatch@main
hatch init storefront --template orders --with-simulator
cd storefront
hatch doctor
go run .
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

The [OpenAPI document](http://localhost:8080/info/openapi.html), [readiness probe](http://localhost:8080/readyz) and [Prometheus metrics](http://localhost:9090/metrics) are available while the service runs. Press Ctrl+C to stop.

## Choose a starter

Run `hatch init` for interactive setup or `hatch templates show orders` to inspect a starter. All six run locally with the default in-memory channel.

| Starter | What you can do immediately |
| --- | --- |
| `worker` · default | Send a JSON job to `jobs.in` and log its SHA-256 fingerprint. |
| `minimal` | Start with an empty registry. Add just the handlers and HTTP routes you need. |
| `pipeline` | Follow simulated events from `simulator.input` through `simulator.output` to an audit handler. |
| `api` | POST a named job to `/examples` and look up its processed receipt. |
| `orders` | Submit an order over HTTP, calculate the price in integer cents and retrieve the result. |
| `catalog` | Create, list, read, replace and delete products. Protect changes with ETags and consume `products.changed` events. |

Choose a transport with `--transport`. Use `channel`, `io`, `sqlite` or `http` locally, or start a generated Docker Compose stack for `nats`, `nats-jetstream`, `rabbitmq`, `kafka`, `postgres` or `aws`. The AWS development stack runs SNS and SQS through Moto.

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

Restart the service after generating code. The resource uses memory by default. In a service with database support, set `MONGO_URL` to persist records across restarts. See [the resource guide](docs/GETTING_STARTED.md#work-with-stored-records) for paging, conditional updates and change delivery.

## Reuse a recipe

`hatch.yaml` contains the generation inputs, including handlers, schemas, resources and endpoints added with Hatch. It never needs your `.env`. Replaying a recipe generates a new service and leaves the original alone. Keep your custom Go code in source control.

```sh
cd ..
hatch init wholesale --from storefront/hatch.yaml --module example.com/wholesale --dry-run
```

Three recipes ship with this repository. From the repository root, run `hatch init --from examples/support.yaml` to try the first.

| Recipe | Flow |
| --- | --- |
| [Support tickets](examples/support.yaml) | Store a ticket, publish changes and log each notification. |
| [Fulfillment](examples/fulfillment.yaml) | Price an order and expose a validated shipment endpoint. |
| [Protobuf relay](examples/relay.yaml) | Forward Protobuf messages between two NATS JetStream subjects. |

## Development

```sh
git clone https://github.com/DrBlury/hatch.git
cd hatch
go install ./cmd/hatch
go test ./...
```

Use `go test -short ./...` for a fast generator check. The full suite also builds and exercises generated modules. Opt into the Docker tests with `task integration`. See the [contributing guide](CONTRIBUTING.md) for individual transports, CI and snapshot builds.

[MIT license](LICENSE) · [Protoflow](https://github.com/DrBlury/protoflow) · [APIWeaver](https://github.com/DrBlury/apiweaver)
