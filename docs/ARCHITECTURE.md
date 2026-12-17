# How Hatch builds a service

Hatch writes a standalone Go module. The generator embeds the same configuration parser and OpenAPI loader it uses for local checks. The running service has no dependency on the Hatch executable.

In the binary archives, links to source files open the matching revision on GitHub.

## From input to a project

1. [Cobra commands](../internal/commands) select a starter or decode a strict, versioned YAML recipe. Explicit flags override its defaults. The [terminal wizard](CHARM_INTEGRATION.md) edits the same project and handler types.
2. [Project.Render](../internal/scaffold/project.go) selects embedded templates, applies feature switches, formats Go sources and builds an in-memory file plan. Additional handlers, schemas, resources and endpoints use the same generator functions as later CLI edits.
3. [Files](../internal/scaffold/files.go) checks output paths and refuses collisions. `init` writes a private staging directory alongside the destination. Dependency resolution runs with `GOWORK=off`. Hatch renames the staged directory into place only after generation succeeds.
4. Edits to existing projects read the required source tree through `os.Root`. The planner parses Go registrations, validates route conflicts and stages changed files. It checks existing content before replacing it and rolls back earlier writes if a later commit fails. Keep source control for crash recovery and review.

`--dry-run` stops after planning. It cannot catch unavailable dependencies or type errors in custom packages. `hatch doctor` validates the recipe, compares the module and expected registration points, checks effective settings and API indexes, and runs `go test -mod=readonly`. Add `--skip-tests` to avoid running project code. With `--live`, the command also checks local HTTP endpoints and dependency ports. Your own Go tests can contact configured services.

### What belongs in the recipe

`hatch.yaml` contains a version, project name, Go module, starter, event transport, application database, key-value store, developer tools and feature flags. It can also describe the target, scaling, runtime options, workflows, scenarios, handlers, schemas, resources, endpoints and imported operations. The CLI records additions so they can be replayed into another directory. Your own source changes, credentials, running data and external dependencies remain outside the recipe.

## Local installation

[Profiles](../internal/scaffold/runtime.go) expand to individual choices before validation. A recipe stores the `runtime` defaults and application secret names. Its file plan contains no generated credentials. During installation, [the environment writer](../internal/scaffold/environment.go) assigns a unique Compose name, probes ports if requested and generates independent values with `crypto/rand`. The sample and recipe stay portable.

`hatch setup` applies a local patch to `.env`. It uses the same [service configuration parser](../internal/serviceconfig/config.go) as the generated module. Validation reads the candidate file in isolation. Runtime loads allow the process environment to override it. The editor sees an allowlist of public options and secret names. Rotation requires explicit key selection. The writer stages a private file, checks for concurrent edits and refuses non-regular files.

## Browser planning and handoff

[Studio](../internal/studio) binds to a loopback listener. A private session authorizes requests. A reviewed plan ties creation to the checked inputs. New services use the scaffolder and installation path from `init`. The separate checkout editor limits writes to the local environment. [The browser tests](../tests/browser/studio.js) exercise both paths with a real generated module.

[Contract bundles](BUNDLES.md) reuse offline validation and rebuild the file inventory on verification. [Studio imports](../internal/studio/handoff.go) accept bounded YAML or ZIP bytes, with no server file selectors. The conversion compares the normalized recipe with the draft’s render before returning it. Downloads require a current review and use the same in-memory encoder as the CLI. A bundle contains the published contracts, which can differ from a fresh render. `hatch contracts --from service.zip` compares both documents before any generation overrides.

[GitHub publishing](GITHUB.md) compares a clean render against the service before creating a disposable Git repository. This distinction keeps a client export independent of the source tree and makes first-push scope explicit.

## Terminal and development runner

The [terminal models](../internal/ui) produce typed requests. A preview calls the same renderer or edit planner as the corresponding command. The UI can inspect the resulting file names before confirmation. [The integration catalog](../internal/scaffold/integrations.go) supplies the direct flags, guided choices and JSON output. Implied settings are resolved before validation.

[The development runner](../internal/dev/runner.go) scans relevant file metadata every 400 ms and alternates build destinations in a temporary directory. It checks configuration and compiles with `-mod=readonly` before signaling its own previous child. This protects the running binary from build errors. A later startup error requires another edit or manual retry.

## Replaceable workers

[Target selection](../internal/scaffold/deployment.go) applies before explicit overrides. Shared and Kubernetes services use one PostgreSQL database for application tables, the command journal, the Protoflow inbox, queue, dead letters and optional metadata window. The generator injects the [admission middleware](../internal/scaffold/templates/project/internal/server/idempotency.go.tmpl) inside authentication and validation. It saves bounded success responses under a service-scoped client key. Domain writes and output inserts use the same transaction context.

The [chart](../internal/scaffold/templates/helm) separates roles. An API publishes without claiming, a worker consumes without binding the API and `all` is for local development. The internal port returns 204 on healthy probes. Readiness includes dependencies. Liveness does not. Pod replacement recovers from shared storage. See [the commit and failure model](KUBERNETES.md#what-commits-together) and [fault harness](../tests/kubernetes/README.md).

[The migration plan](../internal/dbplan/plan.go) ships with both the CLI and the service. In a managed rollout, use a separate login to apply the [reviewed plan](POSTGRES.md), grant the runtime only the required operations and set `transactions.requireSchema=true`. The chart and [preflight](../internal/commands/cluster_preflight.go) use the same schema for Helm values. Check capacity for overlapping replicas before replacing a deployment.

A logical topic can have [named subscriptions](WORKFLOWS.md). Each subscriber has its own queue identity, lease history and dead-letter entry. The generator includes the actual consumer addresses and any internal timer topic in the scaler query. The [settlement service](../examples/settlement/README.md) persists two replies and a deadline. See the [recovery test](../tests/kubernetes/settlement.py) for the transaction boundaries when the process dies during expiry.

For [external recipients](DESTINATIONS.md), a database transaction cannot roll back a remote action. The delivery ledger remembers the attempted request before sending. With the default review policy, an uncertain reply requires reconciliation. [Operator sign-in](OIDC.md) gives individual, topic-scoped access to review and recovery. The [dispatch test](../tests/kubernetes/intake.py) exercises independent recipients, an uncertain outcome and credential rotation.

## Service lifecycle

[The application](../internal/scaffold/templates/project/internal/app) loads configuration, sets up structured logging and optional telemetry, opens the selected receipt and key-value stores, and prepares the application listener. [The events package](../internal/scaffold/templates/project/internal/events) constructs a Protoflow service, binds the generated registry and starts the Watermill router.

The main process owns SIGINT and SIGTERM. It uses [Protoflow’s context-controlled lifecycle](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/configuration/README.md#service-lifecycle). Publishers can wait for subscriptions with `WaitReady`. The NATS adapter flushes the subscription before marking it ready. The HTTP probe checks `Ready` and the configured application stores. Losing a worker subscription invalidates local readiness. For Core NATS and JetStream, Protoflow also checks the client's connection state. A disconnect on either the publish or subscribe side temporarily returns `protoflow.ErrTransportDisconnected`.

| Local observation | What it tells you |
| --- | --- |
| `GET /healthz` returns `200` | The HTTP process can answer. A temporary NATS outage does not require a process restart. |
| `GET /readyz` returns `503` | Startup is incomplete, a configured store check failed, or the worker cannot accept traffic. |
| `hatch status` flags both `api` and `broker` | The readiness probe failed and Hatch could not reach the broker's published port. |
| `hatch smoke` returns a matching receipt | One new request reached the worker, which stored a correlated result. |

A connection check reads local state. It cannot confirm delivery or detect every network failure immediately. Other transports report worker lifecycle unless their adapter implements [connection status](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/configuration/README.md#service-lifecycle). Use [the recovery exercise](WORKFLOW.md#test-a-broker-outage) on a disposable project.

A permanent loss of a JetStream consumer or its parent stream ends the worker with `ErrSubscriptionLost`. The HTTP host shuts down even if the broker port is still open. Inspect `hatch stack logs` for the failed topic and check the stream's retention and replay policy before restarting. In a disposable backend stack, `docker compose start service` recreates the missing consumer. Verify `hatch status --wait 1m` and use `hatch receipt` on an earlier submission before testing a new write. Recreating a consumer can redeliver stored events. Deleting a stream can lose the messages it contained.

During normal shutdown the [HTTP host](../internal/scaffold/templates/project/internal/app/http_server.go.tmpl) marks the service as draining and refuses new work. It allows active requests to finish publishing before stopping workers. Startup cancellation and worker failures close the remaining listeners. The app joins the simulator, closes stores and flushes telemetry. Cancellation alone does not send an event to the poison queue.

## Follow an order

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant Price
    participant Receipts
    participant Store
    Client->>API: POST /orders
    API->>Price: orders.created
    API-->>Client: 202 + Location
    Price->>Receipts: orders.priced
    Receipts->>Store: Store receipt by ID
    Client->>API: GET /orders/{id}
    API->>Store: Look up receipt
    Store-->>API: Result or missing
    API-->>Client: 200 or 404
```

[APIWeaver](https://github.com/DrBlury/apiweaver) validates the request. The [server adapter](../internal/scaffold/templates/project/internal/server/config.go.tmpl) carries the server-issued request ID in a Protoflow context. The publisher preserves that correlation ID through pricing and persistence. The receipt includes it alongside the order ID. Each GET receives a new HTTP request ID. See [the full walkthrough](WORKFLOW.md).

The pricing function validates again because other producers can publish directly. Amounts use integer cents with bounded inputs. Memory stores the latest 1,000 receipt IDs per process. The local SQL and MongoDB adapters upsert receipts by ID. On shared and Kubernetes targets a [transactional insert](../internal/scaffold/templates/project/internal/database/sql.go.tmpl) rejects an existing receipt ID. Even a new message ID cannot repeat the sales increment for that receipt. The failed transaction rolls back.

### Delivery and recovery

- Transports have different durability and redelivery behavior. The channel transport is local to one process. Broker-backed services should make side effects idempotent.
- Retry middleware handles transient handler errors. Canceled and explicitly unprocessable messages skip retry. When configured, the poison queue receives failed events. Retention and redrive are operational choices.
- In the local target with SQL or MongoDB configured, the outbox middleware records outgoing handler messages by UUID. This is a message log. It supplies neither an atomic transaction with unrelated writes nor a background replay worker.
- On the local target a generated HTTP resource writes the record before publishing a change notification. The `Hatch-Event` header distinguishes publication success from failure. Consumers should handle duplicates. Workflows that need guaranteed delivery should coordinate writes and pending events transactionally.
- The [local runner](../internal/scaffold/templates/project/internal/tryflow) replaces external transport and storage with an in-process channel, an in-memory receipt store and an isolated key-value store when selected. It prints each publication and surfaces handler errors directly. Use real transport tests to verify broker behavior.

## Ordered commands

The [scenario catalog](../internal/scaffold/scenarios.go) combines a domain, HTTP and event schemas, exercise fixtures and tests with a standard infrastructure profile. The command URL and event topic come from the catalog. Generated handlers and endpoints cannot impersonate the journal publisher or shadow its scope and operation routes.

1. APIWeaver checks the HTTP request. The service runs the same typed field validator on `POST /{collection}/{scope}/commands/validate` and the real admission route. Validation needs no key and creates no operation.
2. Admission saves the command, idempotency hash, sequence and correlation ID in SQL before returning 202. Only a retry of the same command under the same key can return that operation. `protoflow_commands` and `protoflow_command_scopes` hold the queue and projection.
3. On shared targets dispatch and its marker commit together. The queue handles retries. With a separate transport the Protoflow relay publishes the next pending command in each scope and retries until the worker records a decision. A lost in-process channel message can therefore be delivered again after restart. An arbitrary channel publish has no such persistence.
4. The worker verifies the envelope against SQL before deciding. A rejection saves the reason and advances the cursor without mutating the projection. A storage error or invalid projection leaves the command pending. The resource-change outbox described above is a separate mechanism.
5. [Exercise verification](../internal/commands/exercise.go) compares command digests, ordered receipts and the final snapshot. Only the write run tests key reuse. `--check` is GET-only.

[Run the warehouse](SCENARIOS.md) and see the [journal design](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/command-journal.md) for failure semantics.

## API and storage

For `--auth bearer`, the [router configuration](../internal/scaffold/templates/project/internal/server/config.go.tmpl) verifies a single Authorization header, compares fixed-length digests and removes credentials before forwarding requests. Probes and documentation remain available. Dashboard, metrics and event transport listeners are separate from the application API. The browser explorer keeps the entered token in a password field and the CLI sends it directly to the local listener. Both clients reject redirects.

[API generation](../internal/scaffold/api.go) writes OpenAPI operations, indexes and matching Go routes. The generated module embeds YAML, resolves references from its own filesystem image and validates the contract in tests. APIWeaver checks requests against that contract. The [offline loader](../internal/apicontract/load.go) validates the same local resource and schema trees in the CLI and service. Both embedded explorers render locally and send requests to the same origin.

[Importing an existing contract](API_IMPORT.md) starts with [an operation inventory](../internal/scaffold/import_api.go). The user selects supported operations and chooses local previews or eligible asynchronous writes. Review the [generated handlers](../internal/scaffold/templates/project/internal/server/handler/apihandler/contract.go.tmpl) when implementing the real behavior. A tenant identifier in the contract still requires an authorization decision.

[Event generation](../internal/scaffold/events.go) derives AsyncAPI from the recipe and literal registrations. [The contract check](../internal/commands/contracts.go) matches each outgoing HTTP topic to its AsyncAPI operation, compares linked payload definitions and checks generated Go wiring. `--live` also compares both complete served documents. The offline checks do not execute hand-written logic or guarantee that arbitrary dynamic registrations work. Test custom behavior at its boundary.

[Resource generation](../internal/scaffold/resource.go) adds a collection route, an item route, schemas, a registration and shared code under `internal/resource`. A collection stores the original JSON object alongside its ID and revision. Cursor pagination uses ordered IDs. Conditional PUT and DELETE check the revision under a lock in memory or as part of the MongoDB write filter. SQLite, PostgreSQL and CockroachDB return the changed row from a single statement. MySQL and MariaDB lock the record inside a transaction before comparing the revision and applying the change.

### Key-value stores

When configured, [the store adapter](../internal/scaffold/templates/project/internal/kv) validates names, values, TTLs and canceled contexts consistently. Only the chosen network or disk backend is rendered. The in-memory implementation also backs isolated event tests. The optional key-value API uses the same store as event handlers. See [the adapter guide](INTEGRATIONS.md) for retention, limits and local tools.

## Monitoring

The application mounts [Protoflow’s dashboard](https://github.com/DrBlury/protoflow/tree/v1.0.0/dashboard) when enabled. The [trace command](TRACE.md) uses the protected events endpoint on loopback. Activity is separate from the business journal. Shared targets persist a bounded window in PostgreSQL. Local targets retain recent events per process. Native SQL queue inspection and replay require separate transport support and the appropriate dashboard role.

The dashboard samples Protoflow's `/api/handlers` every two seconds and computes rates from consecutive counts. The chart covers the most recent minute of active sampling. Counts refer to handler invocations, so one event can cause several increments. CloudEvents counters unavailable from the underlying library appear as dashes. Prometheus runs on a separate listener. OpenTelemetry uses HTTP/protobuf for the enabled signals.

## Extending the generator

Add a starter in [recipe.go](../internal/scaffold/recipe.go), expose it through the common preset list and add conditional output in [project.go](../internal/scaffold/project.go). Keep configuration changes in [serviceconfig](../internal/serviceconfig) so generated applications and CLI checks stay aligned. Add a generated-service test that proves the new behavior from outside the generator.

[Contributor checks](../CONTRIBUTING.md) · [Getting started](GETTING_STARTED.md)
