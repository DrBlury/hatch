# From a blank directory to a running service

**Need a worker to survive a restart?** [Choose your stack](FEATURES.md) before generating. This walkthrough starts locally. For a service under Kubernetes, use [the reservations walkthrough](KUBERNETES.md#start-with-a-real-interface). It starts empty and adds a real input, storage, two consumers and independent downstream work. The CLI and local Studio support shared targets even when an older public browser download lacks them.

[Hatch](../README.md) is a Go CLI. The generated module has its own source, configuration, tests and build files. Developers working on that module need Hatch only when using its generation and diagnostic commands.

To download a project first, try [Hatch Starter in your browser](STUDIO.md#download-a-source-project). For local setup, install the CLI below and run `hatch studio`. Pick records, a webhook or a message worker and type a name. The [guided setup](STUDIO.md#start-with-your-own-service) can reuse fields from a JSON object, HTTP request, cURL POST or OpenAPI 3 document. For a terminal-only walkthrough, continue here.

## Install

Use Go 1.26 or newer to build a service. You can install Hatch from the [release archives](https://github.com/DrBlury/hatch/releases/tag/v1.0.0) or with the command below. A working C compiler is also needed for native SQLite builds and Go's race detector. Docker Compose v2 and [Task](https://taskfile.dev) are optional for local development.

```sh
go install github.com/drblury/hatch/cmd/hatch@v1.0.0
hatch --version
hatch profiles
hatch examples
hatch templates
hatch integrations
```

If a module download gets interrupted, Hatch can retry dependency resolution twice on recognized proxy and checksum-service connection errors. It keeps your Go proxy and verification settings. An invalid version, checksum mismatch or certificate error needs investigation. Use `--skip-tidy` to generate offline, then run `go mod tidy` yourself once the dependency source is ready.

The hosted browser builder is published separately. Its download includes a matching CLI command. If a teammate can open a project but your CLI reports an unknown field, check `hatch --version`. Keep `hatch.yaml` intact and use the version that generated it. The [v1.0.0 browser download](https://github.com/DrBlury/hatch/releases/download/v1.0.0/hatch-start.html) uses the CLI version above.

If the shell cannot find Hatch, check `go env GOBIN`. If empty, add the `bin` directory under `go env GOPATH` to your `PATH`. From a source checkout, use `go install ./cmd/hatch`.

### Verify a download

Pick a file from the [v1.0.0 downloads](https://github.com/DrBlury/hatch/releases/tag/v1.0.0) and save `checksums.txt` in the same directory. The checksums cover the six native archives, four Linux packages and `hatch-start.html`. The **Source code** links are GitHub’s repository exports.

| Platform | Intel or AMD 64-bit | ARM 64-bit |
| --- | --- | --- |
| macOS | `hatch_darwin_amd64.tar.gz` | `hatch_darwin_arm64.tar.gz` |
| Linux | `hatch_linux_amd64.tar.gz` | `hatch_linux_arm64.tar.gz` |
| Windows | `hatch_windows_amd64.zip` | `hatch_windows_arm64.zip` |

Match the SHA-256 digest before opening a file. On macOS or Linux with `shasum`, set `file` to the name you downloaded. The following example checks the standalone Starter.

```sh
file=hatch-start.html
awk -v file="$file" '$2 == file { print }' checksums.txt | shasum -a 256 -c -
```

Look for `hatch-start.html: OK`. On Linux you can also use `sha256sum -c -` in place of `shasum -a 256 -c -`. On Windows, compare the output of `Get-FileHash .\hatch_windows_amd64.zip -Algorithm SHA256` with the matching line in `checksums.txt`. Stop if the line is missing or the hash differs.

Extract the archive into a new directory. Check `./hatch --version` (PowerShell `.\hatch.exe --version`) before putting the executable on `PATH`. Expect `Hatch v1.0.0` followed by the revision and build time for packaged binaries. The release workflow supplies checksums without Apple notarization or Windows Authenticode signing. Follow your organization’s installation policy. The Go command above builds from source.

## Start a configured service

For SQLite and bbolt, run `hatch init shop --profile local --dev`. For a containerized service with NATS JetStream, PostgreSQL and Redis, use `hatch init shop --profile backend --up`. From inside `shop`, run `hatch status` and `hatch request POST /orders --wait -i -d '{"sku":"book","quantity":2,"unit_price_cents":1299}'`. The [setup guide](SETUP.md) shows how to select infrastructure, allocate ports and generate credentials. The examples below use custom starters with default ports and open application routes.

## Choose a workflow

Type `hatch` for the [interactive builder](CHARM_INTEGRATION.md). Run it again inside a service to open the project menu. To try the same workflow with explicit choices, start in a directory where you want to create a new project.

```sh
hatch templates show orders
hatch init storefront --module example.com/storefront --template orders
cd storefront
hatch doctor
hatch try orders.created --data '{"id":"demo","sku":"clay","quantity":3,"unit_price_cents":1299}'
```

The local run prints `orders.created` and `orders.priced` with a total of 3,897 cents. Both registered Go handlers run. The temporary transport and receipt store are discarded afterward. A handler you write can still make external calls, so use `try` only in a module you trust.

Start `hatch dev`. When you see **running**, press `o` to [open your API explorer](CHARM_INTEGRATION.md#use-your-own-request), or press `Tab` for the current address. Check the project name. If asked for **Bearer token**, paste the value after `HATCH_API_TOKEN=` in this folder’s `.env`.

Select **POST /orders**. Set your own SKU and quantity or keep the example. Press **Send request** once. HTTP 202 means the order was accepted. Choose **Open receipt** to check the result. The explorer retries a pending receipt for a few seconds. With read access enabled, choose [Open Live flow](TRACE.md#follow-from-the-browser) for observed deliveries. Check that the request ID matches, then use **Events** to see how `orders.created` becomes `orders.priced`. The [order walkthrough](WORKFLOW.md) covers the same flow from the CLI.

![The embedded API explorer after submitting an order](../assets/http.png)

The explorer reads this service’s own contract. Use **OpenAPI JSON** in the header to inspect it. It supports local requests, path parameters, JSON bodies, ETags, response inspection and copying or saving Go, curl, Python and Node.js requests with placeholders. Include actual request data only after reviewing it. No client assets are fetched from a CDN. Changes made from this page affect the running service.

To check the inputs your client already sends, [run your JSON bodies against the contract](CLIENT_REQUESTS.md). This works before the server starts.

For a long first request, use the method and path in your generated README with `--sample`. For example, `hatch request POST /orders --sample -i` sends the orders starter’s synthetic JSON once. The flag checks the current project’s first example and rejects a different method or path. Use `--data` for your own body.

In a running [development console](CHARM_INTEGRATION.md#test-a-request), press `t` to review a sample and `Enter` to send it. Use `f` when offered to follow a published message. Press `Tab` to find the configured local addresses. Save a Go or API file to rebuild. A failed build leaves the previous process running. Use `q` to stop. If you have only Go installed, `go run .` starts the same module.

### Setup options

Run `hatch init` for the [terminal wizard](CHARM_INTEGRATION.md) or use flags for a script. Feature defaults depend on the starter. For example, `--with-otel=false` removes OpenTelemetry support from `orders`. `hatch templates show orders --json` prints the defaults.

| Flag | Effect |
| --- | --- |
| `--template` | `worker` (default), `minimal`, `pipeline`, `api`, `orders`, `catalog` or `cache` |
| `--scenario` | Start a complete [journal example](SCENARIOS.md) for stock, invoices or rollout decisions. |
| `--openapi`, `--operation` | Start from a [supported API contract](API_IMPORT.md). Use `--reply` for a preview or `--accept` for a real queue submission on a declared 202. |
| `--subscription` | Name the first consumer on each `--accept` topic for a shared or Kubernetes import. [Add independent copies](API_IMPORT.md#give-two-teams-the-same-submission) before sending traffic. |
| `--module` | Go import path. Usually the project name. For a reserved name such as `log` Hatch suggests `example.com/log-service` to avoid an ambiguous import. |
| `--transport` | Select a queue or broker and the matching local environment. |
| `--with-api` | Mount an HTTP server with OpenAPI request validation. `minimal --with-api` starts with no sample business routes. |
| `--with-probes` | Include the API, readiness, health, version, status, OpenAPI and AsyncAPI pages. |
| `--with-examples` | Add the example message and receipt handlers. An example-backed API exposes `/examples`. |
| `--with-simulator` | Periodically send messages to `simulator.input` and consume confirmations. |
| `--database` | Select `memory`, `optional`, `sqlite`, `postgres`, `mysql`, `mariadb`, `cockroachdb` or `mongodb` for receipts and collections. |
| `--with-database` | Select optional MongoDB storage. Use either this flag or `--database`. |
| `--kv` | Add `memory`, `bbolt`, `redis`, `valkey`, `memcached` or `nats`. Select `none` to omit it. |
| `--with-kv-api` | Mount GET, PUT and DELETE at `/kv/{key}`. Enabled for `cache`. |
| `--tools` | Include a comma-separated selection from `hatch integrations`. |
| `--port api=8210` | Pin this port. New projects find free alternatives for busy defaults. Use `--auto-ports=false` to disable that behavior. |
| `--with-otel` | Include OTLP/HTTP exporters for traces, metrics and logs. |
| `--with-webui`, `--with-metrics` | Enable the dashboard and Prometheus listener by default. |
| `--operations read`, `--operations replay` | Enable protected [message inspection or SQL replay](SETUP.md#follow-messages-and-handle-dead-letters) with separate keys. |
| `--github owner/repo` | Create and push a [new repository](GITHUB.md). Use `--dry-run` to preview offline. |
| `--profile` | Start with `local`, `backend` or `full`. Override individual components with flags. |
| `--target` | Choose a local setup or select [`shared` or `kubernetes`](KUBERNETES.md) for PostgreSQL-backed writes and delivery. Use separately from `--profile`. |
| `--scaling` | For Kubernetes workers, choose `fixed` or supply KEDA for `queue` or `idle`. |
| `--with-workflows` | Add the [timer and join API](WORKFLOWS.md) for shared or Kubernetes workers. Define the decisions in Go. |
| `--auth`, `--secret` | Select `bearer` or `none` and generate app keys by name. |
| `--set` | Choose runtime defaults such as `--set level=debug,timeout=20s`. |
| `--dev`, `--up`, `--deps` | Choose a startup mode after writing the project. |
| `--from` | Read a saved recipe. An explicit name, module, transport or feature flag overrides its value. |
| `--dry-run` | Validate and print the generation plan without writing files or resolving modules. |
| `--skip-tidy` | Generate offline and run `go mod tidy` yourself before the first build. |

Hatch refuses to replace an existing directory. If you want another variation, use a different name. To replay a project, run `hatch init second --from storefront/hatch.yaml --module example.com/second` from its parent directory. Custom source edits and local credentials remain in the original directory.

## Add storage and tools

The [integration guide](INTEGRATIONS.md) explains the adapters, ports and setup. Here is a small persistent cache that needs no Docker services. Use a separate directory. Hatch can [find available ports](STUDIO.md#work-alongside-a-service-that-is-already-running) alongside other applications.

```sh
hatch init pocket --template cache --kv bbolt
cd pocket
hatch dev
```

In a second terminal in `pocket`, save a key and read it. Stop and start the application within a minute to verify persistence. Once the key expires, GET returns 404.

```sh
hatch request PUT /kv/greeting -i --data '{"value":"hello","ttl_seconds":60}'
hatch request GET /kv/greeting -i
```

## Connect handlers

Run these commands from a service directory. Each `add` writes handler code, inserts a registration and updates `hatch.yaml`. Preview changes with `--dry-run`.

```sh
hatch add Relay --type json --consume events.new --publish events.received
hatch add Archive --type raw --consume events.received
printf '%s' '{"id":"A7","message":"hello"}' | hatch try events.new
hatch inspect
```

| Message type | Starting behavior |
| --- | --- |
| `json` | Accept a JSON object and preserve its raw field values. Replace the input and output types with your own structs as the contract stabilizes. |
| `raw` | Accept message bytes and metadata. An outgoing copy receives a fresh message ID. |
| `proto` · default | Decode a Protobuf message using `structpb.Struct` or the Go type supplied by `--proto-type`. |
| `cloudevents` | Consume by event type. The single route below sets a new source. [Multi-topic forwarding](EVENTS.md) preserves the source. Both create fresh event IDs. |

```sh
hatch add Notice --type cloudevents --consume device.online --publish device.seen
hatch try device.online --cloudevent --data '{"device":"lobby"}'
```

For the [complete scan example](PROTOBUF.md), use `hatch init --from example:parcel-scans`. To add just its message and a handler, use `hatch add Scan --type proto --proto-type ParcelScan --consume scans.in`. For your own generated Protobuf code, pass a qualified type such as `--proto-type example.com/storefront/gen.Order`. The package must exist and implement the Protobuf Go API. Run `go mod tidy` after adding a new dependency. Protobuf handlers use Protobuf JSON. Pipe binary payloads to raw handlers on standard input. The local runner accepts up to 1 MiB.

Use one consumer per ordinary topic and a new topic for the next processing stage. Shared and Kubernetes services can also [give each handler its own named copy](WORKFLOWS.md). Hatch rejects duplicate queue registrations, repeated handler names and routing loops it can identify in generated code. Keep the `logic.Expect` call when editing `handlers/registry.go` by hand.

## Work with stored records

Try the dedicated starter from a new directory.

```sh
hatch init inventory --template catalog
cd inventory
hatch dev
```

In a second terminal in `inventory`, create a product.

```sh
hatch request POST /products -i \
  --data '{"sku":"clay","title":"Sculpting clay","price_cents":1299}'
```

Use the returned `Location` for individual requests. An item has a server-generated `id`, a numeric `revision` and a `data` object containing the submitted fields.

| Operation | Behavior |
| --- | --- |
| `POST /products` | Validate and create a record. Respond with 201, `Location` and `ETag`. |
| `GET /products?limit=10` | Return `items` in ID order. Pass `next` as `after` to read another page. The default limit is 25 and the maximum is 100. |
| `GET /products/{id}` | Read the latest version and its quoted ETag. |
| `PUT /products/{id}` | Replace the full data object and advance the revision. |
| `DELETE /products/{id}` | Remove the record and return 204. |

Set `If-Match` on PUT or DELETE to the last ETag you read, including the quotes. A stale conditional change returns 412. Omit the header for an unconditional change or use `*` to require that the record exists.

The starter emits `products.changed` events with `action` and `record` fields. The `inventory` handler consumes them. Storage happens first. When a notification is configured, the response header `Hatch-Event` reports `published` or `failed`. In this local example a failed notification can still mean the record was saved. Reconcile from storage before retrying. On [shared targets](KUBERNETES.md#what-commits-together), the generated record change and PostgreSQL queue insert commit together.

To generate your own collection in any new API-enabled Hatch service, run the following and restart the service.

```sh
hatch api add-resource Ticket --path /tickets \
  --properties title:string:required,priority:integer,closed:boolean,labels:array \
  --publish tickets.changed
hatch add TicketChanged --type json --consume tickets.changed
hatch doctor
```

The CLI generates request and response schemas, five operations, a Go route registration, a shared collection implementation and tests. The memory backend refuses additional data at 1,000 records or 16 MiB per collection. Collections use the configured application database when one is connected. You can select [SQLite, a SQL server or MongoDB](INTEGRATIONS.md#application-data) independently of the event transport.

## Define individual HTTP operations

Use a custom route when the main job is sending an event. This example accepts an object, validates its fields, publishes it and returns the input with HTTP 202.

```sh
hatch api generate-schema Shipment --type requests \
  --properties order_id:string:required,tracking_number:string:required
hatch add Dispatch --type json --consume shipments.in
hatch api add-endpoint Dispatch --method post --path /shipments \
  --request Shipment --publish shipments.in
hatch doctor
```

Property types include `string`, `integer`, `int32`, `uint32`, `number`, `boolean`, `object` and `array` of strings. Mark a field `required` or omit that suffix for an optional field. Add richer constraints directly in the YAML schema.

Use `:min=` and `:max=` with `--properties` for an inclusive range. For example, `sku:string:required:min=1:max=64,units:uint32:required:min=1,labels:array:max=8` checks a SKU length, a positive unit count and up to eight labels. These rules also apply to collection input and the Studio fields editor. Generated examples are chosen inside the range.

- For `string` the limits count Unicode code points. For `array` they count strings. Keep the minimum at or below 1,024 characters or 64 items so Hatch can construct a bounded example. Size limits are whole numbers from zero through 2,147,483,647.
- For `integer` set whole-number bounds within ±9,007,199,254,740,991. For `number` use finite JSON numbers. Boolean and object properties take no bounds.
- A bound alone leaves a field optional. Add `:required` for presence. With `:min=1` a single space counts as a character. Use `id:string:required:nonblank` to require at least one character outside Unicode whitespace. This leaves surrounding whitespace in the value. A field with `:nonblank` alone may be omitted. This rule appears as a fixed pattern in OpenAPI and the matching event schema.

**What if a request has a list of records?** [Import the POST from your own API](STUDIO.md#review-a-nested-request) and inspect `hatch.yaml`. A request schema or resource can use `fields` in place of `properties`. Use one of these per schema or resource. This fragment belongs inside a schema.

```yaml
fields:
  - name: service
    type: string
    required: true
    choices: [ground, priority, overnight]
  - name: items
    type: objects
    required: true
    min: "1"
    max: "12"
    fields:
      - {name: sku, type: string, required: true, min: "1"}
      - {name: quantity, type: integer, required: true, min: "1"}
      - {name: fragile, type: boolean}
```

Use `object` for one record and `objects` for a list. A bare `object` allows arbitrary keys. Named fields restrict the keys at that level. Omitting `required` makes a field optional. Each choice must have 1–64 ASCII characters, starting with a letter or digit. Letters, digits, dots, underscores, hyphens and interior spaces are allowed. Keep the generated example under 56 KiB, including any repeated items. The full builder preserves nested field definitions when you import a plan. Change their structure in the source document and import it again.

For a Protobuf consumer, match the request to its ProtoJSON field names and types. Use `pieces:int32:required` for a signed 32-bit quantity or `sequence:uint32` for an unsigned one. Hatch adds explicit minimum and maximum values to the HTTP schema and to the corresponding event payload. A bare `integer` has no 32-bit limit. For example, `2147483648` fits a `uint32` but would fail in an `int32` consumer. Match the rest of the message too, including optional fields and nested objects.

A standalone `add-endpoint` creates an editable Go handler. A JSON input can be echoed, while a distinct `--response` schema supplies an example response until you implement the data source. A parameterized GET without a response schema reports its operation and path values. Use `add-resource` for stored records. Use `--operation-id` when multiple operations would share an identifier.

After editing contracts, run `hatch api regenerate-indexes` and `hatch doctor`. Each resource file's `x-hatch-path` preserves its URL, including path parameters. Go embeds the contract at build time, so restart with a fresh build.

## Run transports locally

Run `hatch stack deps` to start the selected dependencies, then `hatch dev` for native development. Alternatively, `hatch stack up` builds and starts the whole stack. Use `hatch stack status` for container health and port assignments or `docker compose logs -f service` to follow service output.

If Docker Hub resets or times out while resolving an image, `hatch stack up` and `hatch stack deps` retry that operation once. An access denial, build error or failed health check still needs attention.

| Transport | Native settings | Local behavior |
| --- | --- | --- |
| `channel` | None | In-process subscribers, no persistence. |
| `io` | `IO_FILE` | Append to a local message log. Plan for file growth. |
| `sqlite` | `SQLITE_FILE` | Local SQL queue. Build with CGO and a C compiler. |
| `http` | `HTTP_SERVER_ADDRESS`, `HTTP_PUBLISHER_URL` | Watermill messages on port 8082. Separate from the application API. |
| `postgres` | `POSTGRES_URL` | PostgreSQL queue on port 5432. |
| `nats` | `NATS_URL`, `NATS_CONSUMER_GROUP` | Core NATS on port 4222. |
| `nats-jetstream` | `NATS_URL`, `NATS_CONSUMER_GROUP`, `NATS_STREAM_NAME`, `NATS_ACK_WAIT`, `NATS_MAX_DELIVER` | Persistent stream with a named consumer group. |
| `kafka` | `KAFKA_BROKERS`, `KAFKA_CONSUMER_GROUP`, `KAFKA_CLIENT_ID`, `KAFKA_INITIAL_OFFSET` | KRaft broker on port 9092. Fresh groups default to the oldest available offset. |
| `rabbitmq` | `RABBITMQ_URL` | Compose waits for the broker’s AMQP listener on internal port 5672. Use the allocated host port for a local client. |
| `aws` | `AWS_REGION`, `AWS_ACCOUNT_ID`, `AWS_ENDPOINT_URL` | Moto on port 5000 emulates SNS/SQS with dummy credentials. Keep the emulator endpoint set for local use. |

SNS/SQS physical names encode `_` as `__` and `.` as `_d`. The registry and dashboard use the original logical topics. Clearing `AWS_ENDPOINT_URL` selects the real AWS adapter, which requires an intentional account, credentials, permissions and infrastructure setup. Cloud usage can incur charges.

Use `hatch stack down` to stop the stack and retain volumes. The generated Compose files bind published host ports to loopback. Native servers listen on their configured ports. Native listeners default to loopback. `--auth bearer` protects application routes. Protect access to probes, documentation, metrics and the dashboard separately. [Operations credentials](QUEUES.md) control access to detailed activity and SQL queue actions. Restrict access before deployment and replace development credentials.

## Configure and diagnose

Run `hatch setup` after cloning. Use `hatch setup -i` to change machine-local values. `hatch doctor --live` also probes running endpoints and compares the embedded contracts of current probe-enabled APIs.

The generated application reads single-line `KEY=value` entries from `.env` when present. It supports comments, single or double quotes and literal dollar signs. The process environment takes precedence, including explicit empty values. Compose also reads `.env` and applies its own interpolation rules. Keep secrets outside the recipe.

- `hatch validate --verbose` checks settings without opening broker or database connections. Supply an explicit path to require a particular file.
- `hatch contracts` checks local wiring and both contracts without compiling a project. `hatch contracts --live` compares them with the running API. `hatch smoke` makes one test write. [See the differences](WORKFLOW.md#choose-a-check).
- `hatch api routes`, `hatch api export`, `hatch events --json` and `hatch contracts` accept `--from example:parcel-scans` or `--from path/to/recipe.yaml` to preview a new service. Use `hatch diff` to [review an existing one](UPGRADING.md).
- `hatch inspect --json` prints the saved recipe. `hatch doctor --skip-tests` checks the module, registrations, configuration and OpenAPI indexes. On current projects it also validates linked message schemas. The default `hatch doctor` also executes the module's Go tests.
- `APP_SERVER_PORT`, `WEBUI_PORT` and `METRICS_PORT` default to 8080, 8081 and 9090. Set distinct free ports. `WEBUI_ENABLED` and `METRICS_ENABLED` control the two monitoring listeners.
- `PROTOFLOW_RETRY_MAX_RETRIES` defaults to 5. The initial interval is 1 second and the maximum is 16 seconds. Set retries to 0 to disable the retry middleware. Configure `POISON_QUEUE` for failed messages.
- On SQLite and PostgreSQL, `PROTOFLOW_SQL_MAX_DELIVER` limits total native deliveries after negative acknowledgements. The first delivery counts. See [handler retries and redelivery](SETUP.md#choose-how-often-work-can-run).
- The in-memory receipt store holds up to 1,000 IDs. With `--with-database`, run `task up-mongo` and set `MONGO_URL=mongodb://localhost:27017` for native use. Run `task stack-mongo` to use Compose for both the service and MongoDB. `task down` stops both.
- With `--with-otel`, configure `OTEL_EXPORTER_OTLP_ENDPOINT` for OTLP HTTP/protobuf, typically `http://localhost:4318`. Enable traces with `TRACING_ENABLED=true`, metrics with `OTEL_METRICS_ENABLED=true` and logs with `LOGGER=otel-and-console` or `LOGGER=otel`. Choose `--tools jaeger` for a local trace collector. Use a suitable OTLP collector for metrics and logs.

See [Architecture](ARCHITECTURE.md) for delivery guarantees and [Contributing](../CONTRIBUTING.md) to run the test suites.
