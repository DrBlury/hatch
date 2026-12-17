# From a recipe to a running service

## Local profile or deployment target

`--profile` selects a local stack. `--target shared` and `--target kubernetes` instead tie application writes and message publication to the same PostgreSQL transaction. Choose one flag family. Shared services start locally with `hatch dev --deps`. They use `DATABASE_URL` only, default to zero extra handler retries and four SQL attempts, disallow poison forwarding and use a separate readiness listener. The generated chart reads values from Secrets outside the local `.env`. Use `hatch cluster` to see its required keys and connection budget, `--init FILE` outside the checkout for private values, and `--check FILE` to validate the result. Add `--for scaler` for KEDA or `--for recipient` for outbound HTTPS. [Plan capacity, roles, rotation and recovery](KUBERNETES.md).

[Quick start](../README.md#quick-start) · [Browser setup](STUDIO.md) · [Keyboard controls](CHARM_INTEGRATION.md) · [Integration details](INTEGRATIONS.md) · [Storefront recipe](../examples/storefront.yaml)

If you have [an existing API](API_IMPORT.md), start with `hatch api import ./openapi.yaml`. For PostgreSQL workers decide whether handlers should compete or [each get a copy](WORKFLOWS.md). For Kubernetes, use the [database rollout guide](POSTGRES.md) before installing the chart. Local setup writes no cluster configuration.

## Pick a starting point

Run `hatch` and choose **Quick start**. Select a profile, enter a directory name and review the plan. **Setup** controls the launch mode, ports, logging, authentication and secret names. Press `Ctrl+R` to review and `f` to see the file list. Hatch waits for confirmation before writing the project.

For a script, choose one of these profiles. All three default to the `orders` starter with bearer authentication, a dashboard, probes, metrics and automatic port selection. Override the starter with `--template`.

| Profile | Events | Records | Keys | Other infrastructure |
| --- | --- | --- | --- | --- |
| `local` | In process | SQLite | bbolt | No external servers |
| `backend` | NATS JetStream | PostgreSQL | Redis | Docker Compose |
| `full` | NATS JetStream | PostgreSQL | Redis | Mailpit, RustFS, Adminer, Redis Commander, Jaeger, Prometheus and Grafana |

```sh
# Work on Go code with hot reload. SQLite needs a C compiler and CGO.
hatch init inventory --profile local --template catalog --dev

# Run the whole service in containers.
hatch init storefront --profile backend --up \
  --with-kv-api --secret SESSION_KEY,WEBHOOK_SECRET \
  --set nats-stream=SALES,nats-group=receipts,timeout=15s

# Include all seven developer tools and a background traffic generator.
hatch init workshop --profile full --with-simulator --set interval=2s --up
```

You can also configure each component independently. `hatch profiles` compares presets, `hatch templates` lists the starters and `hatch integrations` shows the available databases, key-value stores and tools. Each command accepts `--json`. Use `--dry-run` to inspect a plan before creating it.

| Startup flag | Result after generation | Equivalent inside a project |
| --- | --- | --- |
| Omitted | Write the module and resolve Go dependencies | `hatch setup` prepares a fresh clone |
| `--dev` | Start dependencies, build locally and watch for edits | `hatch dev --deps` |
| `--deps` | Start only the external dependencies | `hatch stack deps` |
| `--up` | Build and start the application and its infrastructure | `hatch up` |

Use a single startup flag. The Docker modes require Compose v2. Stop the containerized service with `hatch down` before running it natively. Quit the dev console with `q` before starting the application in Compose. Dependencies can keep running after `hatch dev` exits.

## Verify the service

In the `storefront` project, try the protected application and the key-value routes.

```sh
cd storefront
hatch status --wait 30s
hatch request POST /orders -d '{"sku":"lamp","quantity":4,"unit_price_cents":1299}'
hatch request PUT /kv/greeting -i -d '{"value":"hello","ttl_seconds":60}'
hatch request /kv/greeting
hatch config
```

Use the `location` from the POST response with `hatch receipt /orders/<id>`, replacing `<id>` with the order ID. Pass `--request-id` with the original POST's `X-Request-ID` for a correlation check. Once the asynchronous handlers finish, expect `state` to be `priced` and `total_cents` to be `5196`. The key expires after one minute.

`hatch request` uses the local API port and attaches the application token automatically. Pass a path starting with one slash. The client ignores HTTP proxies and rejects redirects. Use `-i` to see response metadata, `--if-match '"1"'` to send a revision and `-d -` to read a JSON body from standard input. For browser use, open the API explorer from `hatch config`. Enter `HATCH_API_TOKEN` from `.env` when prompted. Copying curl uses a shell variable reference for the token.

`hatch status --json` distinguishes HTTP readiness from a TCP port accepting connections. A TCP check alone cannot verify credentials or process an event. Use `hatch doctor --live` to combine live probes with project checks and Go tests. `hatch stack status` shows Compose health and `hatch stack logs` shows recent container output.

## Change a setting

Use `hatch studio` for [browser settings](STUDIO.md#configure-an-existing-checkout). In the terminal, use `hatch setup -i` or choose **Configure environment** from the project menu. Search with `/`, press `Enter` to edit a number, use the arrow keys to cycle choices, then press `Ctrl+R` to review. The file preview lists only affected keys. A cancelled edit leaves `.env` untouched.

```sh
hatch down
hatch setup --auto-ports --port api=8210,db=5544 --set level=debug,retries=3 --dry-run
hatch setup --auto-ports --port api=8210,db=5544 --set level=debug,retries=3
hatch up
hatch config --json
```

New projects created with `hatch init` check for available ports on first setup. Use `hatch init shop --auto-ports=false` for fixed defaults. A saved recipe keeps its own policy when replayed with `--from`. Existing local ports stay put until you request a change.

`--auto-ports` keeps available defaults and selects free loopback ports for conflicts. Explicit `--port` values stay fixed. Ports are probed, then released before startup. Another process can still claim one. Stop your stack before reallocating ports so your own services do not appear busy. Hatch updates matching generated connection strings and preserves hand-edited addresses. Check custom URLs separately.

If a project you created earlier fails to start alongside another one, keep the other service running. In this project's folder, stop its console with `q` and use `hatch down` if you started containers here. Choose [**Find available ports** in Studio](STUDIO.md#work-alongside-a-service-that-is-already-running), use **Port conflicts** in `hatch setup -i` or run the following commands.

```sh
hatch setup --auto-ports --dry-run
hatch setup --auto-ports
hatch config
```

Start the service again with `hatch dev`, adding `--deps` for Compose dependencies. For a containerized service, repeat `hatch stack up`. If a port comes from your shell, change or unset that override first. Setup only changes the local `.env`. It keeps existing credentials unless you explicitly rotate them.

Available port names depend on your project. Run `hatch config` for the active set.

| Component | `--port` names |
| --- | --- |
| Service | `api`, `dashboard`, `metrics` |
| Dependencies | `broker`, `db`, `kv` |
| Development tools | `smtp`, `mailpit`, `s3-api`, `s3`, `adminer`, `redis-commander`, `otlp`, `jaeger`, `prometheus`, `grafana` |

The same `--set` flags work on `init` and `setup`. Use positive Go durations up to `24h`, such as `250ms`, `10s` or `2m`. Body and message limits are in bytes, up to 64 MiB.

| Scope | Options | Example |
| --- | --- | --- |
| Logging | `log`, `level` | `--set log=pretty,level=debug` |
| SQL message transport | `sql-max-deliver` | `--set sql-max-deliver=2` |
| Handler retries | `retries`, `retry-initial`, `retry-max` | `--set retries=3,retry-initial=250ms,retry-max=4s` |
| Failed events | `poison-queue` | `--set poison-queue=orders.failed` |
| Browser origins | `cors` | `--set cors=http://localhost:5173` |
| Application API | `timeout`, `body-limit` | `--set timeout=10s,body-limit=2097152` |
| Native listeners | `bind`, `metrics-bind` | `--set bind=127.0.0.1,metrics-bind=127.0.0.1` |
| Simulator | `interval` | `--set interval=5s` |
| HTTP event transport | `message-limit` | `--set message-limit=524288` |
| Core NATS and JetStream | `nats-group` | `--set nats-group=workers` |
| JetStream | `nats-stream`, `nats-ack-wait`, `nats-max-deliver` | `--set nats-stream=ORDERS,nats-ack-wait=1m,nats-max-deliver=7` |
| Kafka | `kafka-client`, `kafka-group`, `kafka-offset` | `--set kafka-client=shop,kafka-group=workers,kafka-offset=newest` |

For a frontend running on another port, set the exact origin including the scheme. Use `hatch setup --set 'cors=http://localhost:5173 https://app.example.org'` to allow two origins. Do not include paths, credentials or wildcards. Browser clients can read `Location` and `ETag` and send `If-Match` on updates. Set `cors=off` for the default same-origin behavior. This setting does not replace bearer authentication.

### Choose how often work can run

Two settings affect a failed handler. **Handler retries** (`retries`) are additional calls within one delivery. **SQL deliveries** (`sql-max-deliver`) count the initial delivery and subsequent deliveries after negative acknowledgements. A retryable failure can invoke a handler several times, while the dashboard records one outcome per delivery.

| Handler retries | SQL deliveries | Calls when every attempt fails with a retryable error | Native redeliveries |
| --- | --- | --- | --- |
| 0 | 1 | 1 | 0 |
| 1 | 2 | 4 | 1 |
| 0 | 4 | 4 | 3 |

The table assumes normal worker ownership, no manual replay and no poison forwarding. Use the same configuration for workers on the same queue. A crash or lost lease can cause additional work. Keep external effects safe to repeat.

```sh
hatch init dispatch --from example:parcel-desk --set retries=1,sql-max-deliver=2
cd dispatch
hatch config
hatch setup --set retries=0,sql-max-deliver=1 --dry-run
```

Set `sql-max-deliver` from 1 through 16 on native SQL transports. New services keep the usual defaults of **one** delivery for SQLite and **four** for PostgreSQL. The local target allows five extra handler calls by default. Shared and Kubernetes targets default to zero. `retries=0` disables only the generated handler retry middleware. A service that should stop on its first negative acknowledgement needs `sql-max-deliver=1`. Select `--operations replay` or set `poison-queue=off` for native handling. A local service without replay normally forwards to `messages-poison`. Shared and Kubernetes targets require poison forwarding to stay off. Successful forwarding acknowledges the original message and ends native redelivery.

In **Hatch Studio**, open **Logging, retries & network** to see how the two numbers combine. In the terminal, choose **Configure environment** or run `hatch setup -i`. Settings on a checkout update only the private `.env`. A service generated before this control existed needs the new config reader and Protoflow dependency. Generate a separate copy with `hatch init upgrade --from hatch.yaml` and compare the code before migrating. Preserve your hand-written changes, credentials and data.

The handler retry delay grows from `retry-initial` up to `retry-max`. The [SQL transport schedules redelivery independently](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/configuration/README.md#sql-delivery-limits). Allow enough time for processing and retries before a JetStream message is eligible for redelivery. A new consumer group has its own delivery history. Kafka accepts `oldest` or `newest` for a group without committed offsets.

### When a worker dies before reporting an error

A lost lease has its own counter, independent of handler retries. The default `max-interruptions=0` tracks losses while allowing takeover. With replay access, set `--set max-interruptions=3` when creating a shared or Kubernetes service to hold one delivery after three consecutive losses. For deployed pods set `worker.maxInterruptions` in Helm. [Review the affected message](QUEUES.md#when-a-worker-keeps-disappearing) and test the release process before relying on automatic holds.

## Follow messages and handle dead letters

Select a dashboard access level when creating the service. Profiles and business scenarios enable read access by default. Custom starters can opt in. `--with-webui=false` disables the dashboard. The application bearer token and dashboard credentials have separate purposes.

| Generation option | What the private key allows |
| --- | --- |
| `--operations off` | No operations keys. If the dashboard is enabled it still serves public counters. |
| `--operations read` | `PROTOFLOW_OPERATIONS_READ_TOKEN` reads recent activity and supported queue metadata, including individual SQL failures. |
| `--operations replay` | Includes the read key and a separate `PROTOFLOW_OPERATIONS_TOKEN` for reviewing and requeueing an individual native SQL dead letter. On shared targets it also permits [interruption decisions](QUEUES.md#when-a-worker-keeps-disappearing) and [named delivery review](DESTINATIONS.md#review-a-delivery). |

```sh
hatch init dispatch --profile local --transport sqlite --operations replay --dev
```

1. From another terminal, enter `dispatch` and run `hatch config`. Open the dashboard and unlock **Live flow** with the read key from `.env`. The dashboard page and `/api/handlers` are public on this listener. Keep it private.
2. Run `hatch request POST /orders -i --wait -d '{"sku":"glaze","quantity":2,"unit_price_cents":1299}'`. Follow the submission’s `X-Request-ID` in the browser or use [`hatch trace`](TRACE.md). Each process keeps up to 512 recent observations in memory. Payloads are excluded. Review identifiers before sharing exports.
3. For an exhausted delivery on a native SQL message transport, run [`hatch dlq -i`](QUEUES.md) or open **Dead letters**. If the original subscription is unknown, search across topics using the request ID. A healthy service can have an empty queue. Check the handler, dependency and logs before retrying. To practise with a deliberate failure, [run Hatch’s stock and audit lab](RECOVERY.md) or use [Protoflow’s disposable parcel demo](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/operations.md).
4. Lock the console and unlock with the replay key. Review the selected row and confirm replay. Refresh the trace and check the resulting receipt. A successful replay moves one message back to its queue with its identity intact. A handler can still fail again. If a response is lost, check the queue and timeline before retrying.

Replay requires `sqlite` or `postgres` as the **message transport**. PostgreSQL application storage with JetStream delivery does not provide a SQL delivery queue. Hatch keeps `POISON_QUEUE` empty in replay mode so rejected deliveries can reach the native queue. Separate poison topics, CloudEvents dead-letter channels and broker-managed failure queues use their own recovery paths. Keep downstream writes idempotent and allow for partial fan-out when a destination fails.

Use `hatch secrets rotate PROTOFLOW_OPERATIONS_READ_TOKEN` to issue a fresh reader key. Rotate the replay key separately. Restart the service and update clients. If another team needs to investigate a trace, share only the access they need. The [trace guide](TRACE.md#when-a-trace-is-missing) covers a reader-only checkout.

## Manage private values

- Use `--auth bearer` on a custom HTTP service. `--auth none` turns off application authentication at generation time. The bearer middleware covers application routes, including later additions. Probes, documentation, metrics, the dashboard and developer tools have separate access rules. Keep them private.
- Pass **names only** to `--secret`. Use uppercase names ending in `_KEY`, `_SECRET`, `_TOKEN`, `_PASSWORD` or `_SALT`. Hatch generates a different value for each name. Use `cfg.Value("SESSION_KEY", "")` on the generated configuration. Your code decides how to use that key.
- Git and Docker build contexts exclude `.env`. On Unix, Hatch writes it with mode `0600`. It contains plaintext values. Anyone with sufficient access to the machine or Docker daemon can read them. Avoid sharing raw Compose configuration or environment dumps.
- `.env.example` lists keys with empty secret values. `hatch.yaml` records portable choices, including explicit port overrides. Per-installation ports, credentials and the Compose project ID live in `.env`. Commit the recipe and sample. Keep the local file private.

```sh
hatch secrets list --json
hatch secrets rotate HATCH_API_TOKEN SESSION_KEY --dry-run
hatch secrets rotate HATCH_API_TOKEN SESSION_KEY
hatch up
```

Rotation replaces only the selected keys. Application, reader and replay credentials rotate independently. A running `hatch dev` reloads on change. For containers, rerun `hatch up`. Update other clients that still use the old credentials. Process environment overrides, including empty values, take precedence in a native run. Remove stale overrides if a change appears ineffective.

Database, broker, store, Grafana and object storage passwords must stay synchronized with their servers. Hatch refuses to rotate these through the application-key command. Back up `.env` with persistent data. Restore the matching file to reconnect an existing stack. Running `hatch setup` without that file assigns a fresh project identity and creates a separate installation.

## Share a service

Use [`hatch bundle`](BUNDLES.md) to hand off a verified contract and client collection. To start a new repository from the generated baseline, [preview GitHub publishing](GITHUB.md) first. These actions have different scopes. A bundle carries contracts and a recipe. A repository also includes the generated source and CI.

To recreate the same choices as a new project, run `hatch init another --from storefront/hatch.yaml` from its parent directory. To work on existing source code, clone the module and run `hatch setup`, then `hatch dev --deps` or `hatch up`. Existing generated modules that predate managed credentials keep their original Compose namespace. Use [hatch diff and a separate service](UPGRADING.md) to compare changes before migrating them.

The generated infrastructure targets local development. The AWS starter uses Moto by default. No cloud account is needed for the examples. Review authentication, transport encryption, permissions, backups and resource limits before any shared deployment.
