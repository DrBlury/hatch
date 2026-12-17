# Which Hatch features do I need?

**Hatch v1.0.0** · [Starting points](#starting-points) · [Messages and storage](#messages-and-storage) · [Local tools](#local-tools) · [CLI](#command-reference-by-task) · [Test coverage](#what-the-tests-cover) · [Roadmap](../ROADMAP.md)

Start with **one real input and one expected result**. Keep infrastructure out of the first decision. You can run the Go service independently of Hatch once generated. A recipe describes the generated parts. Keep your domain logic, tests and migrations in source control too.

## Pick an entry point

| Starting material | First action | What it produces |
| --- | --- | --- |
| A form or webhook | [Open Starter](STUDIO.md#download-a-source-project) and paste a sanitized request | A source ZIP rendered in the browser. Review the fields and check one rejected example too. Building the service still requires Go and access to its dependencies. |
| An existing OpenAPI file | Run `hatch api import openapi.yaml`, then choose [Keep API routes](API_IMPORT.md) in Studio | An inventory with unsupported cases. Select synthetic replies or connect eligible 202 operations to queues. Implement the real business behavior in Go. |
| A folder on your machine | Run [`hatch studio`](STUDIO.md) | Create a new service, inspect a recipe or bundle, or configure a Hatch checkout. Check the destination before writing files. |
| A terminal or a script | Run [`hatch`](CHARM_INTEGRATION.md) for a menu or `hatch init shop --profile local --dev` for the local orders service | Use [a real request](WORKFLOW.md) to see the response, receipt and handler activity. The local profile needs a C compiler for SQLite. |
| A team handoff | Run `hatch contracts --from service.zip` | Inspect a [contract bundle](BUNDLES.md) without starting a service. Verify the digest from the sender before using a recipe. |

The generator pins [Protoflow v1.0.0](https://github.com/DrBlury/protoflow/tree/v1.0.0) and includes [APIWeaver v1.0.0](https://github.com/DrBlury/apiweaver/tree/v1.0.0) for HTTP. Installing the CLI leaves existing applications unchanged. See [the upgrade guide](UPGRADING.md) before adopting a newer template.

## Five questions before you generate

| Question | Recommended first choice | When to change it |
| --- | --- | --- |
| What does the caller send? | Paste a redacted JSON object or POST in `hatch studio`. Keep the path the caller uses. | For editable data choose records. For events choose one or more topics. A webhook accepts work with 202. Clients expecting a synchronous result need a different contract. |
| Can unfinished work disappear? | Use this computer for a throwaway trial. | Choose `shared` or `kubernetes` to keep pending messages and deduplication in PostgreSQL. Persisting records alone does not preserve the queue. |
| Who acts on the result? | Add a handler here for each output. | Leave a topic for an existing consumer on the same queue or send JSON to a receiver that deduplicates HTTPS requests. Unconsumed PostgreSQL outputs accumulate. |
| Can the first job wait? | Use `fixed` for predictable traffic and no autoscaler. | `queue` keeps a warm worker for bursts. `idle` can reach zero. Both need KEDA and a separate read-only PostgreSQL login. Check peak database connections first. |
| Who can recover failures? | Use `read` to follow work and inspect SQL failures. | Enable `replay` only for operators who can check for earlier side effects. Keep separate tokens. [Track worker restarts too](KUBERNETES.md#when-workers-keep-restarting). `off` disables protected operations. Public counters can remain visible. |

If clients cannot tolerate losing an accepted change, check the **database** too. Worker replacement relies on a surviving copy of all the transaction data. Review [the writer endpoint and failover policy](KUBERNETES.md#when-the-database-primary-changes) before choosing an infrastructure provider.

### When a basic route is no longer enough

| The team needs… | Start with | What still needs a decision |
| --- | --- | --- |
| An existing client to keep its methods, paths and parameters | [Keep API routes](API_IMPORT.md) | Select the operations, review rejected features and implement real responses. |
| Two teams to work independently | [Named subscriptions](WORKFLOWS.md#give-each-handler-its-own-copy) | Name each copy. With `init --openapi`, use [`--subscription` with `--accept`](API_IMPORT.md#give-two-teams-the-same-submission) for the first copy. Use one plain queue for competing workers. |
| An approval or timeout after several replies | [Joins and timers](WORKFLOWS.md) with `--with-workflows` | Implement deadlines and compensation in Go. The clock uses shared PostgreSQL. |
| Separate external systems | [HTTPS recipients](DESTINATIONS.md) | Map only necessary fields. Start with manual review if the receiver could apply an effect twice. |
| A response to crash loops | [Interruption review](QUEUES.md#when-a-worker-keeps-disappearing) | Start with tracking. Require staffed replay access before enabling automatic holds. |
| A team to operate one service | [Individual sign-in](OIDC.md) on Kubernetes | Map people or groups to permitted topics. Application authentication stays separate. |
| A reviewed production change | [Database rollout](POSTGRES.md) | Own the database, backups, grants, image, Kubernetes credentials and rollout policy. |

### What gets generated

| Layer | Included when selected | Your part |
| --- | --- | --- |
| [HTTP](GETTING_STARTED.md) | APIWeaver routes, OpenAPI schemas, input validation, bearer authentication, probes and local API explorer | Decide authorization, tenancy, request compatibility, TLS and rate limits. Probes and docs need network protection. |
| [Events](EVENTS.md) | Protoflow consumer registrations, typed or untyped handlers, AsyncAPI and an isolated runner | Implement business decisions, version contracts and test retries. One input starts one independent execution. Multiple inputs do not join records. |
| [Storage](INTEGRATIONS.md) | Selected Go adapters and development infrastructure | Define retention, restore, schema evolution and domain constraints. The local Compose stack is for development. |
| [Operations](TRACE.md) | Optional dashboard, correlation IDs, queue tools, Prometheus and OTLP integrations | Limit access, monitor backlog and dead letters, configure alerting and store durable audit evidence separately. |
| [Delivery](KUBERNETES.md) | Dockerfile, Compose, generated tests and GitHub Actions. Kubernetes adds Helm, role-specific deployments, probes, disruption budgets and optional scaling. | Build and publish the image, provide the database and Secrets, review manifests and operate the rollout. |
| [Team handoff](BUNDLES.md) | Shareable recipe, checked contracts, client examples and comparison tools | Review the exported content. A bundle cannot recover hand-edited source, data or credentials. |

## Starting points

`hatch init name` uses `worker` by default. A profile or a shared or Kubernetes target starts with `orders` unless you select a starter, scenario or existing recipe. A template selects code. A profile selects a local stack. A target selects where state lives. Use `--profile` and `--target` separately.

| `--template` | Choose it for | Know the boundary |
| --- | --- | --- |
| `minimal` | Your own API or a consumer built from scratch | Empty registry. Add `--with-api` or a handler before deploying. |
| `worker` | A JSON job on `jobs.in` | The handler fingerprints the job. Connect a producer and add domain logic. |
| `pipeline` | Seeing multiple handlers run without a caller | The simulator emits synthetic traffic. This is a local-only template. |
| `api` | A validated job submission and receipt at `/examples` | A learning workflow with example handlers. |
| `orders` | Pricing in integer cents, two delivery stages and a receipt | The caller supplies the unit price. Add authoritative pricing and authorization before commerce use. Shared targets also update additive SQL totals. |
| `catalog` | Create, list, read, replace and delete products with change events | Use `If-Match` with the quoted ETag to detect stale updates. A page is a cursor through changing data. |
| `cache` | HTTP access to expiring strings plus `cache.put` and `cache.stored` | Key expiry or eviction is expected. KV effects cannot be committed together with the SQL queue. |

| `--profile` or `--target` | Best fit | Requirement or tradeoff |
| --- | --- | --- |
| Profile `local` | SQLite records and bbolt keys without Docker | Native CGO build. In-process events disappear on stop. |
| Profile `backend` | JetStream events, PostgreSQL records and Redis keys | Docker Compose. Separate products have separate failure boundaries. |
| Profile `full` | Inspect a backend with all seven local tools | More ports, memory and development credentials to manage. |
| Target `local` | Customizable transport, storage and tools | Keeps the selected starter defaults. Does not select the local profile. |
| Target `shared` | Multiple processes connected to one durable database | PostgreSQL required for data and delivery. Optional remote KV and external effects are separate. |
| Target `kubernetes` | API and worker pods that can disappear independently | Same SQL rules plus a chart. [Review the install and capacity plan](KUBERNETES.md#install-the-chart). |

### Examples and business cases

Use `hatch examples` to list these IDs or `hatch init demo --from example:parcel-desk` to create a fresh copy. To compose your own service, see [the incremental reservations example](KUBERNETES.md#start-with-a-real-interface). The three [business scenarios](SCENARIOS.md) are also available through `--scenario`, with a choice of deployment or profile. They implement deterministic domain rules. Adapt them to your business before use.

| ID | What you can learn | Boundary to test |
| --- | --- | --- |
| `parcel-scans` | Route typed ParcelScan events from two inputs to two outputs | Check ProtoJSON names, large integers and schema evolution. |
| `parcel-desk` | Fan out web and shop submissions through SQLite | Stock and audit log their input. To simulate a failure, build the separate [recovery lab](RECOVERY.md). |
| `inventory` | Reserve, release and ship stock per warehouse | Reject stale or impossible holds. Different scopes are independent. |
| `reconciliation` | Settle invoices and apply corrections in account order | Uses business amounts in a journal. No bank or payment provider is contacted. |
| `rollout` | Approve or stop a staged release | Models release decisions only. It never deploys to a cluster. |
| `support` | Editable tickets with an audit handler | Add identity, policy and durable audit storage. |
| `fulfillment` | Connect an order receipt to a shipment notification | Supply the receipt ID and call the notification endpoint separately. Disable its simulator before selecting replicas. |
| `relay` | Forward flexible Protobuf Struct data | Use a typed schema for exact identifiers and stronger validation. |
| `keyring` | Exercise a bbolt-backed KV HTTP API | Keys are data. Use a secret manager for credentials. |
| `storefront` | Explore a protected JetStream, Redis and PostgreSQL stack | Consumer settings are broker-specific. |
| `workshop` | Inspect local mail, objects, telemetry and dashboards | A development lab. Disable the simulator before generating a shared version. |

## Messages and storage

Choose only the dependencies you need. See [settings](SETUP.md) for retry, port and credential controls and [integrations](INTEGRATIONS.md) for environment keys, clients, limits and default addresses.

| `--transport` | Useful for | Recovery boundary |
| --- | --- | --- |
| `channel` | Fast local execution with running subscribers | Process memory only. |
| `io` | Inspecting events through a local file | Manage file growth and access. Avoid shared worker coordination. |
| `http` | Transporting events to an HTTP peer | Independent of the application API. Requires a reachable receiver, limits and a retry design. |
| `sqlite` | A persistent local queue with inspectable dead letters | Keep the queue file, records file and bbolt file separate. A native build requires CGO. |
| `postgres` | SQL deliveries, leases and native dead letters | For atomic application and queue changes select a shared target. Plain local transport uses a separate connection. |
| `nats` | NATS Core for online subscribers | Offline consumers can miss publications. |
| `nats-jetstream` | A retained stream with consumer configuration | Plan stream retention, durable identity and acknowledgement timing. SQL effects are separate. |
| `kafka` | Partitioned streams and existing consumer groups | Plan keys, offsets, retention and duplicates during rebalances. No global processing order. |
| `rabbitmq` | Existing exchanges and queues | Configure durable infrastructure, binding, acknowledgement and dead-letter policies for the broker. |
| `aws` | SNS and SQS integration | Generated Compose uses Moto and dummy credentials. Verify AWS permissions, redrive, limits and visibility separately. |

| `--database` | Best fit | Operational limit |
| --- | --- | --- |
| `memory` | Short trials | Lost at restart. At most 1,000 receipt IDs and 1,000 records or 16 MiB per collection. |
| `optional` | Run in memory until `MONGO_URL` is supplied | Existing in-memory data is not migrated. |
| `sqlite` | Records in one local file | CGO and a writable directory. One file cannot follow an arbitrary pod. |
| `postgres` | Durable relational data and the shared worker model | Budget connections. Persistence depends on database durability and backups. |
| `mysql` | MySQL 8 with InnoDB | Separate event transport. No shared Protoflow transaction. |
| `mariadb` | MariaDB-compatible deployments | Test collation, JSON and migrations against the actual server. |
| `cockroachdb` | Experiment with PostgreSQL-compatible storage | Generated Compose uses one development node. Test transaction retries, quorum and topology independently. |
| `mongodb` | Required document storage | Separate event transport. Configure and test your replica set and write concern. |

The `--kv` interface exposes get, set, delete and ping. Choose `none` to omit it. Use `--with-kv-api` only when clients need the HTTP paths. The local default for that API is memory. Shared targets select Redis when no other store is specified.

| `--kv` | Best fit | Operational limit |
| --- | --- | --- |
| `none` | No KV layer | No KV adapter or key API. Select a store before adding expiring values. |
| `memory` | Local expiring keys | Process-local, 1,000 keys and 16 MiB total. |
| `bbolt` | A durable file on one machine | One writer process. Keep a separate key file. |
| `redis` | Shared cache with server-side expiry | The local server enables append-only persistence. Production durability and eviction depend on the provider. |
| `valkey` | Redis-compatible shared keys | Review persistence, credentials and network controls separately. |
| `memcached` | Disposable values | Eviction or restart can remove values even before TTL. |
| `nats` | A dedicated JetStream KV bucket | File-backed bucket. Expiration is checked on access. Provision and operate the server separately. |

### Event types

| `hatch add --type` | Use it for | Check first |
| --- | --- | --- |
| `json` | JSON objects, including IDs preserved as raw JSON values | Add domain validation. For shared or Kubernetes workers, use [named HTTPS recipients](DESTINATIONS.md) for per-route fields, keys and review. `--deliver-http` uses one shared idempotent API. |
| `proto` | [Protobuf](PROTOBUF.md) with a Struct, the built-in ParcelScan type or your own Go message | Supply compatible generated Go code for your type and check field numbering and ProtoJSON conversions. |
| `cloudevents` | Routing by CloudEvents type | Keep the event type, envelope and data contract compatible. |
| `raw` | Direct Watermill message access | You own encoding and metadata conventions. Transactional handlers leave settlement to Protoflow. |

Use `--consume a,b --publish c,d` for separate inputs and fan-out. Avoid cycles. Outside a shared transaction an earlier destination may succeed before a later one fails. Even with atomic enqueue, a destination may need independent retry. See [events](EVENTS.md) and [the recovery lab](RECOVERY.md).

## Local tools

Choose `--tools` with a comma-separated list. These services run under Compose. Their generated demo clients demonstrate connectivity. Configure replacements for shared environments and keep web consoles private.

| Tool | What you get | Limits and dependencies |
| --- | --- | --- |
| `mailpit` | SMTP capture and an inbox | Local preview only. No production mail delivery. |
| `s3` | RustFS and a Go object-storage demo | The demo creates a bucket if needed and writes, reads and deletes a test object. Review bucket permissions and retention separately. |
| `adminer` | Browser for PostgreSQL, MySQL and MariaDB | Needs a compatible records database. Treat access as database access. |
| `redis-commander` | Browser for Redis and Valkey | Requires one of those stores. The browser can reveal and change data. |
| `jaeger` | Trace viewer and OTLP endpoint | Enables OpenTelemetry support. Sampling and retention affect visibility. |
| `prometheus` | Metrics collection | Enables the metrics endpoint. Scope network access. No paging policy is included. |
| `grafana` | Provisioned dashboard and data source | Adds Prometheus. The local read-only view allows anonymous access. |

## Command reference by task

Run `hatch help` or add `--help` to a command for all flags. `--no-motion` and `--no-color` reduce terminal effects. Use `hatch completion` to choose a shell. Generate a script with `hatch completion bash`, `hatch completion fish`, `hatch completion powershell` or `hatch completion zsh`. See the command’s `--help` for installation instructions.

| Task | Commands | Behavior and limits |
| --- | --- | --- |
| Design | `hatch tui`, `hatch studio`, `hatch init` | Review in a [terminal](CHARM_INTEGRATION.md) or [local browser](STUDIO.md). `init` writes a new directory. Use `--dry-run` to inspect it. `--dev`, `--up` and `--deps` start local processes or containers. |
| Browse | `hatch templates`, `hatch templates list`, `hatch templates show`, `hatch examples`, `hatch scenarios`, `hatch profiles`, `hatch integrations` | Inspect the included catalog. A recipe generates a new service and leaves existing applications in place. |
| Configure locally | `hatch setup`, `hatch config`, `hatch validate`, `hatch secrets` | [Setup](SETUP.md) prepares or edits the private environment. Inspect and validate it without connecting. `hatch secrets list` hides values. `hatch secrets rotate` changes local credentials. A provider password also needs a server-side change. |
| Plan Kubernetes | `hatch cluster` | Show Secret names, keys and default capacity. `--budget N` estimates Helm overrides for running and surge pods. `--init` creates a private input file, `--check` validates it offline. Neither verifies privileges nor installs the chart. |
| Verify a rollout | `hatch cluster preflight` | Check the selected PostgreSQL login and planned values. Use explicit Kubernetes context and namespace or `--database-only`. |
| Plan an upgrade | `hatch cluster migrate`, `hatch cluster grants`, `hatch cluster retention` | [Review steps and grant SQL](POSTGRES.md). Only `migrate --apply DIGEST` changes a schema. Retention counts protected state. |
| Import an API | `hatch api import`, `hatch init --openapi`, `hatch request --operation` | [Inspect, choose and test routes](API_IMPORT.md). Imported preview operations cannot replace your business logic. |
| Start or stop | `hatch dev`, `hatch stack`, `hatch up`, `hatch down` | Rebuild Go on save or manage Compose. Use `hatch dev --deps` for native Go with containers. Stopping the stack retains named volumes. |
| Inspect | `hatch inspect`, `hatch doctor`, `hatch status` | Check the recipe, verify the project and Go tests, or contact local readiness endpoints. A healthy port alone cannot prove business completion. |
| Add behavior | `hatch add`, `hatch handler`, `hatch handler add`, `hatch api` | Write handlers, routes, [stored resources](GETTING_STARTED.md#work-with-stored-records), schemas and indexes. Use `--dry-run` where supported. Generated handlers need your business code. |
| Extend HTTP | `hatch api generate-schema`, `hatch api add-endpoint`, `hatch api add-resource` | Define a reusable schema, connect one operation or create a collection with five routes. Review generated files before updating callers. |
| Inspect HTTP | `hatch api routes`, `hatch api export`, `hatch api regenerate-indexes` | Find operations and topic links or bundle OpenAPI as JSON. Index regeneration edits the local specification. Preview with `--dry-run`. |
| Inspect interfaces | `hatch events`, `hatch contracts` | List, export and check AsyncAPI, OpenAPI and their connections. `events --write` changes files. `contracts --live` checks served documents without sending a business write. |
| Send test work | `hatch try`, `hatch request`, `hatch smoke`, `hatch exercise` | `try` uses an isolated channel but custom side effects can run. Requests, smoke tests and exercises can **write real data**. Use isolated scopes. `exercise --check SCOPE` rechecks a completed run. |
| Follow a result | `hatch receipt`, `hatch trace` | Read the existing receipt or [recent activity](TRACE.md). Activity is bounded, can expire and contains identifying metadata. |
| Check an HTTPS outcome | `hatch deliveries`, `hatch deliveries list`, `hatch deliveries show`, `hatch deliveries confirm`, `hatch deliveries retry` | [Inspect a named recipient](DESTINATIONS.md#review-a-delivery) by topic and ID. A replay operator can record verified acceptance or authorize one additional POST. Use the dashboard with OIDC. |
| Inspect repeated worker loss | `hatch interruptions`, `hatch interruptions hold`, `hatch interruptions release` | Review [recent lost leases](QUEUES.md#when-a-worker-keeps-disappearing), request a hold or release a reviewed revision. A held message stays in PostgreSQL. Only replay operators can act. |
| Recover one failure | `hatch dlq`, `hatch dlq list`, `hatch dlq replay` | [Review SQL dead letters](QUEUES.md) by topic or ID. The CLI previews one replay before a reviewed confirmation. Check external effects before proceeding. |
| Share and upgrade | `hatch bundle`, `hatch bundle verify`, `hatch bundle compare`, `hatch diff` | [Export and compare interfaces](BUNDLES.md) or [compare generated files](UPGRADING.md) against the current generator. Merge handwritten changes deliberately. |
| Publish | `hatch github` | [Preview a new GitHub repository](GITHUB.md). `--publish` or `init --github` creates and pushes a baseline with CI. Private by default. Use your normal Git process for an existing repository. |

## What the tests cover

These are checks you can inspect or run from the source checkout. A listed test describes its scope. Check the [CI run](https://github.com/DrBlury/hatch/actions/workflows/ci.yml) for the revision and jobs you intend to deploy.

| Question | Evidence | Still verify in your environment |
| --- | --- | --- |
| Is the catalog complete? | [Reference checks](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/docs_test.go) compare this guide with the registered options and root commands. | Your particular combination of dependencies, versions and resource limits. |
| Can a client use its own contract? | [Browser onboarding](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/onboarding.js), [OpenAPI selection](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/api-import.js), [Starter ZIP](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/starter.js) and [operation requests](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/operation_test.go) | Run your client against accepted and rejected examples, then keep [regressions in CI](CLIENT_REQUESTS.md). |
| Can I share and regenerate the interface? | [Bundle integrity](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/bundle_test.go) and [compatibility checks](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/compare_test.go) | Consumer behavior and handwritten code beyond the exported contracts. |
| Do local dependencies work? | [Compose](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/compose_test.go) and [storage](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/data_test.go) cover selected generated stacks. See [how to run the full sets](../CONTRIBUTING.md#broker-and-storage-tests). | Broker retention, managed services, TLS, backups and outages in the real topology. |
| Can someone investigate and recover a failure? | [Trace](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/trace_service_test.go), [branch replay](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/dlq_service_test.go), [operator sign-in](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/oidc_stack_test.go) and [HTTPS review](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/deliveries_stack_test.go) | Your identity provider, permissions, external reconciliation and alert routing. |
| Can a client retry after losing a response? | The [returns lab](../examples/returns/README.md) drops a real HTTP 202, stops the API and checks the original submission ID, one additive credit and one independent audit entry after restart. | Your actual client, proxy, retry window and tenant authorization. |
| Does replacement repeat a business effect? | The [kind exercises](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) interrupt transactions and acknowledgements, then check committed totals. Extended options cover additional faults, including standby promotion. | Surviving storage, operator procedures, provider fencing, restore and end-to-end deduplication outside PostgreSQL. All kind nodes share one Docker host. |

The [CI workflow](https://github.com/DrBlury/hatch/blob/v1.0.0/.github/workflows/ci.yml) selects different checks by event. Ordinary pushes exercise a subset of transports and a shorter Kubernetes run. Manual dispatch selects all Compose transports and the extended recovery flags. Use the job log to identify skipped cases.
