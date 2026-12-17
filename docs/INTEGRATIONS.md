# Databases, key-value stores and local tools

For local targets, [Hatch](../README.md) treats the event transport, application storage and key-value store as separate choices. For example, you can publish messages over NATS JetStream, store receipts in PostgreSQL and use Redis for expiring keys. Run `hatch integrations` or open **Browse integrations** in the [terminal](CHARM_INTEGRATION.md).

## Start with a working project

For a single-machine service with persistent records and keys, use SQLite and bbolt. Native SQLite builds need a C compiler and `CGO_ENABLED=1`.

```sh
hatch init shop --template orders --database sqlite --kv bbolt --with-kv-api
cd shop
hatch doctor
hatch dev
```

For the larger example, start in the Hatch repository root. The [workshop recipe](../examples/workshop.yaml) includes PostgreSQL, Redis and all seven tools. It requires Docker Compose v2 with support for optional environment files. Stop any previous example using the same ports first.

```sh
hatch init --from examples/workshop.yaml
cd workshop
hatch stack deps
go run ./cmd/demo mail
go run ./cmd/demo s3
hatch dev
```

| Command | What it does |
| --- | --- |
| `hatch stack deps` | Starts selected dependencies and directs Prometheus to the host service. |
| `hatch stack up` | Builds and starts the complete stack. Stop a native service first to free its ports. |
| `hatch stack status` | Shows actual port mappings, containers and health. |
| `hatch stack logs` | Prints the latest 80 lines per container. |
| `hatch stack down` | Stops and removes project containers while retaining named volumes. |

Append `--dry-run` to preview the Compose command. `hatch init` creates files by default. Choose `--up` for containers, `--dev` for Go with live reload or `--deps` for dependencies alone. [Profiles and private settings](SETUP.md) work with every starter. The generated stack publishes host ports on loopback. Keep local tools private, restrict access and configure authentication, TLS and backups before sharing a deployment.

## Application data

`--database` selects the receipt store, the backend for [HTTP collections](GETTING_STARTED.md#work-with-stored-records) and, for persistent local-target stores, the outgoing handler message log. `--transport` controls delivery. With the local target a PostgreSQL queue uses `POSTGRES_URL` independently of the records database. The [shared and Kubernetes targets](KUBERNETES.md) require a single PostgreSQL `DATABASE_URL` for the inbox, queue and business changes. They use no separate broker container.

| Option | Native configuration | Behavior |
| --- | --- | --- |
| `memory` | None | Process-local records. Receipt history holds 1,000 IDs. Each collection admits 1,000 records or 16 MiB. |
| `optional` | `MONGO_URL` | Start in memory. Connect to MongoDB if the URL is present. Equivalent to the existing `--with-database` flag. |
| `sqlite` | `DATABASE_URL=records.db` | Local SQLite file with WAL. Choose a different path for the event queue and bbolt. |
| `postgres` | `DATABASE_URL=postgres://hatch@127.0.0.1:5432/hatch?sslmode=disable` | Uses host port 5433 only when there is a separate PostgreSQL broker. |
| `mysql` | `DATABASE_URL=mysql://hatch@127.0.0.1:3306/hatch` | MySQL 8.4 with InnoDB. The URL accepts a `tls` option. |
| `mariadb` | Same URL format as MySQL | MariaDB 11.4 with MySQL-compatible client support. |
| `cockroachdb` | `DATABASE_URL=postgres://root@127.0.0.1:26257/defaultdb?sslmode=disable` | One insecure local development node over the PostgreSQL protocol. |
| `mongodb` | `MONGO_URL=mongodb://127.0.0.1:27017` | MongoDB is required at startup. `MONGO_DB` defaults to the project name. |

On the local target the SQL adapter creates `hatch_receipts`, `hatch_outbox` and `hatch_records` on first use. Supply a database with table creation privileges. Track later schema changes with migrations. The outgoing message log records messages by ID. It has no replay worker, and an HTTP change notification can fail after a record commits. See the [delivery model](ARCHITECTURE.md#delivery-and-recovery).

On shared and Kubernetes targets the [PostgreSQL queue](KUBERNETES.md#what-commits-together) serves as the outbox. The generated handler writes its participating business changes and enqueues returned messages in the same transaction. Use [separate migration and runtime logins](POSTGRES.md) for a managed deployment. Independent KV and HTTPS effects stay outside that transaction.

Generated `.env.example` files document native settings. Hatch generates passwords separately in `.env`. The native adapters add them to matching local connections in memory. Compose supplies its own container addresses. Native SQLite and bbolt files live in the service directory. The corresponding container files live on the `data` volume, so switching between native and container runs changes the files in use.

## Expiring keys

`--kv` injects a `kv.Store` into `AppLogic.KV` with `Set`, `Get`, `Delete` and `Ping`. The store is private to service code unless you select `--with-kv-api` or the `cache` starter. `none` omits these files. Choosing the HTTP interface without specifying a store defaults to memory locally and Redis on shared targets. KV updates are independent from SQL and can repeat.

| Option | Native `KV_URL` | Notes |
| --- | --- | --- |
| `memory` | None | Per-process store capped at 1,000 keys and 16 MiB. |
| `bbolt` | `keys.db` | On-disk transactions. Use a single application process per file. |
| `redis` | `redis://127.0.0.1:6379/0` | Service-prefixed keys with server-side expiry. |
| `valkey` | Same URL format as Redis | Valkey server with the Redis-compatible client. |
| `memcached` | `127.0.0.1:11211` | Volatile cache. Memory pressure may evict keys early. |
| `nats` | `nats://hatch@127.0.0.1:4222` | Dedicated file-backed JetStream KV bucket. Uses port 4223 when a NATS transport occupies 4222. |

Use 1–120 ASCII letters, digits, hyphens or underscores for the key. Go code can store up to 256 KiB per value. The HTTP example accepts strings up to 65,536 characters. Set `ttl_seconds` to a whole number between 0 and 2,592,000. Zero disables expiration. A missing or expired key returns 404. Removing a missing key succeeds.

```sh
curl -i -X PUT http://localhost:8080/kv/greeting \
  -H 'Content-Type: application/json' \
  -d '{"value":"hello","ttl_seconds":60}'
curl -i http://localhost:8080/kv/greeting
curl -i -X DELETE http://localhost:8080/kv/greeting
```

Redis, Valkey and Memcached manage expiration on the server. In memory, bbolt and NATS KV, an encoded deadline prevents expired reads. bbolt sweeps expired entries in bounded batches on open and mutations. NATS removes expired entries on read with a revision check. Expiration does not guarantee immediate space reclamation.

The `cache` starter also handles `cache.put` and emits `cache.stored` containing only the key. `hatch try` deliberately uses isolated memory, so the following example does not populate the running server.

```sh
hatch try cache.put --data '{"key":"greeting","value":"hello","ttl_seconds":60}'
```

## Local development tools

Supply multiple IDs with `--tools mailpit,s3,jaeger,grafana` or toggle them individually in the wizard. Tool settings and sample code are generated only for your selection.

| ID | Default address | How to use it |
| --- | --- | --- |
| `mailpit` | [Inbox](http://localhost:8025/) | `go run ./cmd/demo mail` sends a preview to the local capture server at `SMTP_ADDRESS` on port 1025. |
| `s3` | [RustFS console](http://localhost:9001/) | `go run ./cmd/demo s3` creates the bucket if needed and uploads, reads and deletes a test object via `S3_ENDPOINT` on port 9000. Sign in with `S3_ACCESS_KEY` and `S3_SECRET_KEY` from `.env`. |
| `adminer` | [Adminer](http://localhost:8083/) | Choose PostgreSQL or MySQL for MariaDB and MySQL. Use server `database`, username and database `hatch`, and `HATCH_DB_PASSWORD` from `.env`. |
| `redis-commander` | [Redis Commander](http://localhost:8084/) | Browse the selected Redis or Valkey instance. |
| `jaeger` | [Jaeger](http://localhost:16686/) | Enables OTLP traces to port 4318. Send a request, then search for the project name. |
| `prometheus` | [Prometheus](http://localhost:9091/) | Scrapes the service metrics endpoint, normally on port 9090. Check the **Targets** page. |
| `grafana` | [Grafana](http://localhost:3000/) | Includes Prometheus, a provisioned data source and an anonymous read-only dashboard. Start the simulator or submit orders. For administration, use `admin` with `HATCH_GRAFANA_PASSWORD` from `.env`. |

For port conflicts, stop the stack and run `hatch setup --auto-ports`. To choose a port, use `hatch setup --port db=5544`. Hatch updates matching generated addresses and leaves custom remote URLs alone. `hatch config` shows the selected ports. `hatch stack status` shows the running containers.

After cloning a generated module, run `hatch setup`. Keep `.env` private and back it up with the volumes. The [example recipes](https://github.com/DrBlury/hatch/tree/v1.0.0/examples) contain only generation choices.
