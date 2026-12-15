# From a recipe to a running service

[Quick start](../README.md#quick-start) · [Keyboard controls](CHARM_INTEGRATION.md) · [Integration details](INTEGRATIONS.md) · [Storefront recipe](../examples/storefront.yaml)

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

Use `hatch setup -i` or choose **Configure environment** from the project menu. Search with `/`, press `Enter` to edit a number, use the arrow keys to cycle choices, then press `Ctrl+R` to review. The file preview lists only affected keys. A cancelled edit leaves `.env` untouched.

```sh
hatch down
hatch setup --auto-ports --port api=8210,db=5544 --set level=debug,retries=3 --dry-run
hatch setup --auto-ports --port api=8210,db=5544 --set level=debug,retries=3
hatch up
hatch config --json
```

`--auto-ports` keeps available defaults and selects free loopback ports for conflicts. Explicit `--port` values stay fixed. Ports are probed, then released before startup. Another process can still claim one. Stop your stack before reallocating ports so your own services do not appear busy. Hatch updates matching generated connection strings and preserves hand-edited addresses. Check custom URLs separately.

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
| Event retries | `retries`, `retry-initial`, `retry-max` | `--set retries=3,retry-initial=250ms,retry-max=4s` |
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

Hatch sends failures to `messages-poison` after retries. Use `poison-queue=off` to leave failed messages to the transport. The retry delay grows from `retry-initial` up to `retry-max`. Set `retries=0` to disable retries. Allow enough time for processing and retries before a JetStream message is eligible for redelivery. A new consumer group has its own delivery history. Kafka accepts `oldest` or `newest` for a group without committed offsets.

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

Rotation replaces only the named application values. A running `hatch dev` reloads on change. For containers, rerun `hatch up`. Update other clients that still use the old credentials. Process environment overrides, including empty values, take precedence in a native run. Remove stale overrides if a change appears ineffective.

Database, broker, store, Grafana and object storage passwords must stay synchronized with their servers. Hatch refuses to rotate these through the application-key command. Back up `.env` with persistent data. Restore the matching file to reconnect an existing stack. Running `hatch setup` without that file assigns a fresh project identity and creates a separate installation.

## Share a service

To recreate the same choices as a new project, run `hatch init another --from storefront/hatch.yaml` from its parent directory. To work on existing source code, clone the module and run `hatch setup`, then `hatch dev --deps` or `hatch up`. Existing generated modules that predate managed credentials keep their original Compose namespace. Use [hatch diff and a separate service](UPGRADING.md) to compare changes before migrating them.

The generated infrastructure targets local development. The AWS starter uses Moto by default. No cloud account is needed for the examples. Review authentication, transport encryption, permissions, backups and resource limits before any shared deployment.
