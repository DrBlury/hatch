# Updating an existing Hatch service

## Match the v1.0.0 tools

Run `go install github.com/drblury/hatch/cmd/hatch@v1.0.0` to reproduce these templates. Updating Hatch leaves existing projects, dependencies, secrets and data untouched. Commit your changes on a separate branch before merging generated code. [Compare first](#compare-first).

Once the matching source changes are in place, run these commands **inside the application**. Omit the APIWeaver command for a worker without HTTP.

```sh
go get github.com/drblury/protoflow@v1.0.0
go get github.com/drblury/apiweaver@v1.0.0
go mod tidy
go list -m all
```

Review `go.mod` and `go.sum` for incidental upgrades or downgrades. Resolve version conflicts and test all callers before rollout. The [deployment checks](#validate-before-switching) cover only the features present in the generated service.

## Upgrade a shared PostgreSQL service

1. Preserve the running binary, original service name, schema history and a full restorable backup. Generate into a separate directory and review the [source changes](#compare-first) alongside your handwritten business logic. A recipe cannot reproduce those edits.
2. Keep the same durable database and exact service identity across versions. Compare generated `internal/dbplan`, app startup, service configuration, handler registry, chart inputs and the Protoflow dependency **together**. Enabling workflows adds a `flow` argument to generated handlers. Keep the queue scope and delivery IDs stable.
3. [Plan the database change](POSTGRES.md) on a restored copy before rollout. Recheck all jobs and [subscription names](WORKFLOWS.md). An old publisher can leave a plain message on a topic whose new handlers wait for named copies. Pause writers and drain before cutover.
4. Apply the reviewed plan, update the role grants, require the migrated schema and run preflight. Recheck readiness, old request keys, pending business totals, deadlines and external outcomes. Keep old writers stopped until the combination is verified. For an incompatible rollback restore the complete state and reconcile anything accepted since the backup.

## Move a service to replaceable workers

Preview a separate baseline with `hatch init staging --from ../shop/hatch.yaml --target kubernetes --dry-run` from a sibling directory. A target change replaces the transport and data backend with PostgreSQL, removes retired broker-only settings and selects a shared KV backend if necessary. Disable synthetic traffic explicitly with `--with-simulator=false`. Review the resulting recipe, Helm values, output consumers, credentials and database privileges. This command never migrates application data, offsets or live traffic.

Compare the generated service to your current code. Move writes to the supplied transaction. Test concurrent retries with stable keys, contracts, rejection paths, worker death and the business totals. Introduce `Idempotency-Key` to callers before cutover. Drain old publishers, command relays, consumers and outstanding deliveries. Preserve identities, receipts and prior deduplication decisions during an explicit data migration. Never run two different admission or relay protocols against one backlog. Rehearse rollback and restore together before switching production traffic. See [deployment and retention](KUBERNETES.md).

## Adopt the new dashboard and routes

Generated Go code stays at the versions you installed. To compare a project with a clean render, use `hatch diff` first. In a separate directory, run `hatch init preview --from ../service/hatch.yaml --operations read`, adjusting the path to your existing recipe. Review the dependency pins and your changes to the runtime configuration, service environment, Compose files, dashboard registration, HTTP explorer and tests together.

- The shared environment parser and configuration types now live in [rules.go](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/serviceconfig/rules.go). If you bring the latest [config.go](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/serviceconfig/config.go) into an older project, review and move both files together.
- Older generated projects can have a local dashboard HTML file and embed directive. The current service uses `dashboard.WithGuide` from the pinned Protoflow module to explain how to open the dashboard and send a first message. Adding a publisher can update those hints and the generated README. Hatch leaves customized versions of those files alone. Remove a stale file only after checking for local customizations.
- Keep existing data credentials. Generate independent random reader and operator keys for the selected mode and provision them outside version control. Neither the old dashboard nor a change to the CLI alone enables protected routes. [Check access and transport requirements](SETUP.md#follow-messages-and-handle-dead-letters) before rollout.
- For native SQL queues, drain and upgrade every worker on that queue. Mixing worker versions prevents reliable lease ownership checks on long deliveries. Review [Protoflow’s recovery notes](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/operations.md#slow-workers-and-restarts).
- Before adding a [multi-topic route](EVENTS.md), make sure the dependency supports `Register*Routes`. Test every source, partial delivery and duplicate processing in each destination. Compare embedded contracts with `hatch contracts --live` after a restart.

## Adopt typed publishing

New HTTP endpoints that publish messages check the local receiver types through `protoflow.CheckedJSONProducer`. Keep the generated `internal/usecase` code, HTTP handlers, tests and Protoflow module pin together. A publisher that implements only `JSONProducer` continues to publish without that local check. Earlier generated services keep their existing behavior.

For [ParcelScan](PROTOBUF.md), check the Go import, the message selected in the registration, the schema and the Go binding. The CLI verifies the built-in pair before exporting it. Custom bindings belong in source control and use a fully qualified `proto_type`. Rebuild the HTTP and event documents if you narrow a field range. Verify both old and new clients against boundary values.

The minimal template now keeps the OpenAPI description stable as routes are added. Older projects can show a description change in `hatch diff`. Keep a custom description if it better explains your API.

## Upgrading a scenario

Identify the case with `hatch inspect --json` or the `scenario` field in `hatch.yaml`. Keep the API, worker, domain rules, command validation route and command history schema in the same change. The new exercise checks command digests, including old rows, and expects the matching APIWeaver and Protoflow versions. Preserve the journal and the original fixtures when reviewing a change.

Test on a copy of the database. Submit a command, retain its key, restart with the new service and verify the original operation and correlation ID on retry. For a previously completed exercise, compare with `hatch exercise --check <scope>`. Check the [case guide](SCENARIOS.md) before changing an identifier, a state transition or the contents of `expected.json`.

## Compare first

```sh
hatch diff
hatch diff --json
hatch diff --file handlers/registry.go
```

The comparison replays `hatch.yaml` in memory. It lists changed, missing and skipped generated paths and compares the APIWeaver and Protoflow pins in `go.mod`. A replacement is flagged without printing its target. The report ignores line-ending changes, `go.sum`, the input recipe and local `.env`. It cannot tell which differences are intentional. Files outside the generated plan, such as a removed template or your own packages, require a separate review.

`--file` prints the pristine version only. To compare it with your own source in a shell, redirect to a new temporary file. Redirecting to the original path would truncate your file.

```sh
preview="$(mktemp)"
hatch diff --file handlers/registry.go > "$preview"
git diff --no-index -- handlers/registry.go "$preview"
```

A difference produces exit code 1 from `git diff --no-index`. The Hatch report itself treats ordinary project changes as information. Review any skipped paths manually.

## Add event documentation on its own

Review the orders contract before adding a handler or publisher to an older service. The current schema documents quantity, identifier, SKU and amount bounds. Compare those rules with your existing validators and data first. If Hatch flags a stale AsyncAPI file, preview and review the change below, align the running code and regenerate the contract on a branch. Creating a new contract alone does not enforce limits in older handlers.

```sh
hatch doctor --skip-tests
hatch events --write --dry-run
hatch events --write
hatch events --check
```

The explicit write regenerates `internal/eventcontract/asyncapi.json` and adds the embed wrapper if needed. Preserve any intentional custom documentation before writing. A worker can use this file immediately. An older HTTP service still needs server integration to serve the new document.

## Integrate the current service templates

For a larger change, generate a clean sibling without touching the application. This example starts at the application root and keeps the original module path, project name and recipe.

```sh
source_dir="$(pwd)"
preview_dir="$(mktemp -d)"
(cd "$preview_dir" && hatch init --from "$source_dir/hatch.yaml")
```

This creates a separate project and **new** local credentials. Leave its environment and data where they are. Compare individual source directories with a merge tool. Keep your application’s `.env`, Compose project name, custom handlers, migrations, storage volumes, secrets and deployment settings.

| Area | Merge and verify |
| --- | --- |
| Go modules | Review `hatch diff --file go.mod` for the [applicable library versions](#match-the-v100-tools). Retain unrelated dependencies. |
| RabbitMQ | Check `hatch diff --file docker-compose.yml`. For the standard container, use `["CMD", "rabbitmq-diagnostics", "-q", "check_port_listener", "5672"]` as the broker health test, keeping `service_healthy` on its dependent service. Match a custom AMQP listener’s internal port. A node can answer a ping before it accepts AMQP. See the [RabbitMQ diagnostics guide](https://www.rabbitmq.com/docs/4.1/man/rabbitmq-diagnostics.8). |
| Worker lifecycle | Review `internal/app`, `internal/events` and `main.go` together. The host owns process signals. The worker reports readiness and remains available to requests already admitted during HTTP draining. |
| HTTP | Compare `internal/server`, `api/spec.go` and `internal/apicontract`. Preserve custom routes and allowed origins. Migrate authentication to the router options and register both explorers when using probes. |
| Event links | Compare `api/resources` and `api/schemas`. Merge the two AsyncAPI documentation routes, `x-hatch-publish` and receipt metadata. Check all custom producers and retain your own operation IDs where they are declared in the recipe. |
| Correlation | Review `internal/usecase`, the HTTP correlation middleware, receipt types and storage expectations. Keep reading older persisted records that lack a correlation ID. |
| Tests | Bring over the applicable service tests, especially `internal/eventcontract/contract_test.go`, after the corresponding implementation is present. |

For a worker without HTTP, omit the API changes. Older APIs may pass `hatch doctor` but fail `hatch contracts` because the current recipe expects the documentation endpoints or publisher metadata. Rebuilding indexes alone cannot create a missing handler.

## Validate before switching

```sh
hatch api regenerate-indexes --dry-run
hatch contracts
GOWORK=off hatch doctor
```

Omit the API command for workers. Inspect any index differences and rerun without `--dry-run` if appropriate. Test changes with disposable data and separate ports. For a rebuilt API with probes, run `hatch contracts --live`. Use `hatch smoke` only where a sample write is acceptable.

Keep the prior binary and a compatible backup when changing persisted data. An application rollback cannot reverse a schema migration or restore a discarded volume. Check [local setup](SETUP.md) before rotating credentials and [the event guide](EVENTS.md) before changing payloads.
