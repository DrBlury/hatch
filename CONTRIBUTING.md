# Contributing to Hatch

Run these commands from a source checkout. Use Go 1.26 or newer. [Task](https://taskfile.dev) is optional. The generated-service tests download Go modules on their first run. They use local channels, temporary projects and loopback ports.

```sh
go mod download
go build -o bin/hatch ./cmd/hatch
go test -short ./...
go test -count=1 -timeout=15m ./...
```

Check the [roadmap](ROADMAP.md) for proposed changes and the [feature list](docs/FEATURES.md) for current behavior. Work on a feature branch. Include a regression test for behavior changes and update the CLI help, [guide](docs/GETTING_STARTED.md) and generated README where appropriate. Describe the generated behavior and the checks you ran in your pull request.

## Where to make a change

| Area | Source |
| --- | --- |
| Commands, process execution, diagnostics | [internal/commands](internal/commands) |
| Project recipes, filesystem edits, conflict detection | [internal/scaffold](internal/scaffold) |
| Starter code, handler and resource templates | [embedded templates](internal/scaffold/templates) |
| HTTP loading, bundled exports and event links | [shared loader](internal/apicontract), [HTTP contract](internal/scaffold/http_contract.go), [payload checks](internal/scaffold/http_payload.go) |
| Event messages, handler registration and drift | [event generator](internal/scaffold/events.go), [synchronization](internal/scaffold/event_sync.go) |
| Browser explorers and HTTP behavior | [APIWeaver](https://github.com/DrBlury/apiweaver/blob/main/CONTRIBUTING.md) |
| Message delivery, broker adapters and readiness | [Protoflow](https://github.com/DrBlury/protoflow/blob/main/CONTRIBUTING.md) |
| Shared service settings | [internal/serviceconfig](internal/serviceconfig) |
| Interactive setup and development console | [internal/ui](internal/ui) |
| Rebuilds and process management | [internal/dev](internal/dev) |
| Database, key-value and tool catalog | [integrations.go](internal/scaffold/integrations.go) |
| Reusable recipes | [examples](examples) |

Keep the generator independent of the current working tree. Templates ship inside the CLI, including dotfiles. Format Go files with `gofmt` and exercise the rendered code. A template can parse successfully while producing Go that fails at build time. The [starter matrix](internal/scaffold/project_test.go) checks the APIWeaver dependency, the shared Protoflow version and relative links in both generated guides for every transport.

## Test an existing client

Start with a caller and a request that work outside Hatch. Include a request the caller expects to fail. [The browser journey](tests/browser/onboarding.js) opens a contract next to a [small Go application](tests/browser/testdata/caller.go). It checks the new service folder and verifies the parent files stay intact. Include another input shape when changing the importer. Exercise paste, file selection and drag and drop. Check both the blank page and the empty `#request` editor. Paste a full POST in the name field, drop a file on the first screen and verify the service name survives a cancel. Keep the name and primary action in view on a small phone. For browser captures, try ordinary cache headers and a blocked authorization header. Never execute a pasted command or contact the original host. Cover the empty guide before loading a saved project.

- For [multi-operation imports](docs/API_IMPORT.md), compare Studio, the offline builder and `hatch api import`. Run the existing caller against the generated API. Exercise an unsupported operation, a non-default success code and a changed header, query or path under a retained key. Keep synthetic replies local. The [browser contract journey](tests/browser/api-import.js) and [live dispatch](tests/kubernetes/intake.py) cover both sides.
- Check **Use my request** from both entry points. Keep test values, secrets and source documents out of requests to Studio and out of generated files. Verify a cancel and an undo. Try a default form with an empty list. Compare a second body that supplies an item and omits a field. Check the optional flags. On a long import, tab through the collapsed rows and correct a hidden limit error at 320 pixels.
- Compare **Check JSON** with the generated handler using the same body, including a missing field, a boundary value and one value outside the boundary. Match acceptance separately from the response schema. For a sample without a specification, check what the guide cannot infer. [Set the missing limits manually](docs/STUDIO.md#match-a-client-without-an-openapi-file) and repeat the negative cases. For example, a webhook can accept a quote request and return 202 even when the caller expects a 200 response with a price.
- For [client comparisons](docs/STUDIO.md#when-the-preview-disagrees-with-your-app), try both disagreements. Start from a real test case without a recipe, use an unchanged rule, then correct it and retest. Check nested focus, the complete body including whitespace, and that leaving the guide discards the body. Keep it out of preview requests, exports and generated samples.
- In the [dev console](docs/CHARM_INTEGRATION.md#test-a-request), check a cancel, a single send, repeated Enter and a rebuild. Follow a publication as a reader. Verify no new POST is made when refreshing events. Run [the browser tests](tests/browser/browser.test.js) against the offline and local editors.

## Test alongside another service

Leave one disposable project running. Start a second one in its own directory and check that Studio’s links, `hatch config` and the actual listeners agree. Repeat with both projects created before either starts. If they share a port, follow the [busy port instructions](docs/STUDIO.md#work-alongside-a-service-that-is-already-running) in the second project. Confirm that the first project still answers and both sets of keys are unchanged.

Use distinct loopback ports for automated integration tests. A build or image pull can take long enough for an unrelated process to claim a free default. Give each Compose test a separate project name and check the name before cleanup. Never stop a developer’s stack to make room for a test.

## Change a contract

Start with a client request that should work and one that should fail. [Keep those checks](docs/CLIENT_REQUESTS.md) with the generated service. Run `go test -count=1 ./examples` to compile the optional test against a generated webhook and a second module with two POST paths. Exercise the live handler separately for response and delivery changes.

1. Reproduce the problem with a small recipe in a temporary directory. Capture a regression in the layer that owns it. Exercise both the preview and the written project. A dry run must leave the tree untouched.
2. Keep the generated request schema, response status, error body and example consistent. For an event publisher, test the actual bytes emitted and a consumer that decodes them. Check the original request ID, resource ID and message ID separately.
3. Exercise `hatch contracts`, `hatch events --check` and, for APIs, `hatch api export`. Test a malformed file and a stale service. Verify that a failed check cannot create sample data or overwrite work. Preserve manual edits outside managed regions.
4. Include a starter with the feature disabled. Open the smallest supported terminal and test keyboard navigation with motion disabled. Keep tokens out of logs, screenshots, example files and command arguments.
5. Check the generated module in isolation, including its [embedded contract tests](internal/scaffold/templates/project/internal/eventcontract/contract_test.go.tmpl). Document migration steps for services already using the previous release.

## Extend a business case

Read the [case guide](docs/SCENARIOS.md) and start in [templates/scenarios](internal/scaffold/templates/scenarios). Add the command schema, decision rules, tests, independent expected state and readable case description together. Validate state after a JSON round trip and check that a rejected command cannot partially update a projection. Include one boundary where changing an input flips the decision.

- Recheck maximum command sizes and topic reservations. Review the [transport size test](internal/scaffold/scenario_limits_test.go) when adding fields.
- Generate a native service, run `hatch exercise --scope trial` and check the same scope after a restart. Verify a changed rejected command fails history verification.
- The Studio parcel walkthrough downloads [parcel-desk.yaml](examples/parcel-desk.yaml) in the browser tests. If the flow changes, review the downloaded recipe and update the walkthrough, screenshot and fixture together.
- Add a shareable recipe without credentials under [examples](examples). Register it in both the explicit embed list and the metadata in [catalog.go](examples/catalog.go). Review the generated name, stack, individual flags and browser summary. Verify `hatch examples NAME`, `hatch init --from example:NAME`, the terminal review and a Studio ZIP round trip.
- For typed handlers, compare the emitted [Protobuf schema](internal/scaffold/templates/parcel/parcel.proto) to the binding. Exercise the same invalid message through HTTP and directly through a consumer. Check presence, range and repeated fields. Keep transport decoding separate from application validation.
- For visual changes, see [the renderer](tools/banner/README.md). Check a narrow terminal, a wide terminal, both background palettes, `--no-motion` and `--no-color`.

## Test local library changes

Install your Hatch checkout and run these commands from its root. The example assumes neighboring APIWeaver and Protoflow checkouts. Point the first two variables at the exact source revisions you intend to test.

```sh
go install ./cmd/hatch
apiweaver_dir="$(cd ../apiweaver && pwd)"
protoflow_dir="$(cd ../protoflow && pwd)"
scratch="$(mktemp -d)"
cd "$scratch"
hatch init studio --template orders --auth bearer --auto-ports
cd studio
go work init . "$apiweaver_dir" "$protoflow_dir"
hatch doctor
hatch try orders.created --example
hatch dev
```

Only a `go.work` in the project root activates workspace mode. `hatch dev` watches linked APIWeaver and Protoflow sources and embedded explorer assets. Other workspace members are built by Go and can be reloaded with `r`. `hatch try` and `hatch doctor` use the same local workspace. `GOWORK=off hatch doctor` exercises the declared dependencies. Initial generation and container builds remain independent of the development workspace.

In a second terminal in the generated service, run `hatch contracts --live` followed by `hatch smoke --json`. Look for an HTTP request ID on a receipt totaling 3,897 cents. Interrupt the dev process and check that all owned ports close. Use `hatch diff` to review differences. Keep `go.work`, `go.work.sum` and local replacement paths out of commits.

If a change spans repositories, validate the libraries independently before updating [the module template](internal/scaffold/templates/project/go.mod.tmpl). Use concrete versions available from Go's module proxy. Check the [CLI module](go.mod) for a matching Protoflow pin. Run the tests again without the local workspace. Include the tested revisions and any [upgrade steps](docs/UPGRADING.md) in the review.

## Run checks

- `task quick` exercises generator and CLI tests, including the starter, transport and storage matrices, without building the generated modules.
- `task check` checks formatting and modules, runs `go vet` and executes race-enabled tests. A C compiler is required for the race detector.
- `task lint` runs a locally installed `golangci-lint`. The [Linux CI check](.github/actions/run-golangci-lint/action.yml) builds v2.15.0 with Go 1.26.
- `task test-coverage` writes `coverage.out` and `coverage.html`.

The full Go tests build generated modules, run sample payloads through all four message formats, exercise recipes, inspect live HTTP and monitoring results, and check telemetry delivery to a temporary OTLP/HTTP receiver. Tests that require POSIX signals skip that portion on Windows.

### Kubernetes and recovery changes

Keep the [feature guide](docs/FEATURES.md), command help, guided and advanced builders, generated instructions and [operator guide](docs/KUBERNETES.md) consistent. Check a custom service as well as examples. Test single and multiple topics, a disabled API, API-only and worker-only roles, shared settings, fixed and automatic scaling, switching back to local choices and secret-free exports.

Run [the isolated cluster exercise](tests/kubernetes/README.md) for changes to admission, identity, queueing, delivery, transactions, charts, shutdown and probes. A receipt alone is insufficient. Verify additive changes, all outputs, independent replay and replacement pod IDs. Keep credential checks offline and never use a real cluster for fault injection. The push workflow uses a small batch. Run the full workflow on the feature branch for the 10,000-order and KEDA cases. Use the same reviewed Protoflow version in the CLI and all generated modules.

### Broker and storage tests

Docker Compose v2 with BuildKit is required. The tests pull local development images and run isolated disposable stacks. They remove their own services, networks, volumes and locally built images on exit. The AWS test uses Moto.

```sh
task integration TRANSPORTS=sqlite,nats-jetstream
task integration
task stores STORES=sqlite,postgres
task stores
```

The equivalent Go command for the full matrix is `HATCH_TEST_COMPOSE=all go test -count=1 -timeout=30m -run '^Test(ComposeStacks|BackendProfile|ScenarioBackend)$' -v ./internal/commands`. The JetStream selection also queues a complete warehouse exercise during outages, verifies the same receipts after live reconnect and cold restart, and tests concurrent demand for the final unit. The SQLite transport case starts MongoDB, tests concurrent updates and verifies persistence through a service restart. The RabbitMQ test checks the generated health probe while the broker application is running, stopped and started again. Its isolated test node continues to answer a ping during the outage. Run this case alone with `task integration TRANSPORTS=rabbitmq`.

`HATCH_TEST_STORES=all go test -count=1 -timeout=40m -run '^Test(StorageStacks|SharedDeliveryStack|NamedHTTPSStack|ClusterOIDCStack|ClusterRecoveryStack)$' -v ./internal/commands` runs the [storage and tools](docs/INTEGRATIONS.md) tests. Choose a subset with a comma-separated list of `sqlite`, `postgres`, `mysql`, `mariadb`, `cockroachdb`, `mongodb` and `tools`. Each database is paired with a key-value adapter. The tools case exercises local mail, object storage, traces, metrics and web interfaces.

CI runs the full storage suite on branch pushes and manual runs. Pull requests exercise SQLite with bbolt and PostgreSQL with Redis. With PostgreSQL selected the shared-delivery check also verifies message identity conflicts, additive sales, unrelated jobs and paused HTTPS delivery. The other PostgreSQL tests interrupt separate [HTTPS deliveries](docs/DESTINATIONS.md), replace a signed-in [operations console](docs/OIDC.md) and [upgrade and restore](docs/POSTGRES.md) a generated database under separate logins. Keep at least one test with restricted runtime grants whenever you change the emitted SQL. Regular transport checks cover SQLite, Core NATS, JetStream, RabbitMQ and HTTP. Both NATS checks stop and restart a real broker. They check liveness, unavailable readiness, rejected submissions and delivery after reconnect. The backend profile test also verifies CLI diagnostics, rotates credentials, verifies the old token is rejected and reads a saved receipt after restart. See [the recovery walkthrough](docs/WORKFLOW.md#test-a-broker-outage) to repeat this locally. A manual CI run covers all ten transports.

The storage job also runs the [returns lab](examples/returns/README.md). It imports a new OpenAPI operation, drops the HTTP reply and checks the two independent deliveries against PostgreSQL. Run `task returns` from this checkout on Linux or macOS with Bash, Python 3.10+ and Docker Compose v2.

On GitHub-hosted Linux runners the three Docker jobs use a [job-local Docker configuration](tests/ci-images.sh) for public images. The first pull has bounded backoff for transient registry errors. A failed pull still fails CI. The script does not read or change your local Docker login. Keep credentials and registry settings out of test logs.

### Kubernetes recovery

Read [the prerequisites and test boundaries](tests/kubernetes/README.md) first. Run `task recovery` for the branch check. Use `task recovery:interruptions` after changing leases, replay, inbox processing or shutdown. It tests a full reinstall, repeated worker deaths, reversible holds, sign-in, subscriber deadlines, interrupted dead-letter transfers and an imported dispatch API with multiple recipients. `task recovery:full` matches manual CI and includes those cases plus the 10,000-order test, KEDA, frozen-node recovery and synchronous database promotion. All three commands create their own local kind clusters. They do not operate on a configured application cluster. Reconcile receipts, business values and identities when adding a test. Counting successful responses alone can miss partial effects or duplicate updates.

### Browser tests

Node 22 or newer and Playwright are development-only dependencies. Run these commands from the repository root.

```sh
cd tests/browser
npm ci --ignore-scripts
npx playwright install chromium firefox webkit
HATCH_TEST_BROWSER=chromium,firefox,webkit npm test
```

To test local checkouts, set `HATCH_TEST_APIWEAVER_DIR` and `HATCH_TEST_PROTOFLOW_DIR` to their absolute paths for `npm test`. These overrides affect only the temporary service. Repeat without them to check what developers install.

The default engine is Chromium. CI runs all three engines in the official Playwright image. When upgrading Playwright, update the matching image tag and digest in [ci.yml](.github/workflows/ci.yml) with the lockfile. The suite builds Hatch, generates a storefront and a warehouse, creates a fresh browser context for each screen size, runs dashboard and API interactions and rejects external asset requests. Install a C compiler and enable cgo for the SQLite case. Browser checks include real command submissions, key reuse, conflicts and insufficient stock. On macOS keep the normal login home. The suite skips WebKit when the default user keychain is unavailable.

Start browser coverage with a service the user owns. [The onboarding journeys](tests/browser/onboarding.js) cover an empty directory and an existing module, manual inputs, JSON, OpenAPI in JSON and YAML, undo, validation, local-only samples, optional HTTP delivery and the transition to the full builder. The live case calls the generated sibling with [a separate program](tests/browser/testdata/caller.go). Recheck the original files after the run. Keep these paths independent from the bundled examples.

The browser-side YAML parser is embedded in the binary for offline use. To change it, pin the exact version in `tests/browser`, refresh the lockfile and run `npm run update-yaml` there. Review the parser, its license, schema selection and limits. `npm test` checks the embedded bytes against the installed package and the [shape tests](tests/browser/shape.test.js) check supported field types and rejections. Never forward the source to a converter or fetch remote references.

### Build the standalone page

From the repository root, use Go 1.26+, Node 22+ and a fresh destination file.

```sh
cd tests/browser
npm ci --ignore-scripts
npm run starter -- /tmp/hatch-start.html
```

[The builder](tests/browser/build-starter.js) compiles [Studio’s source renderer](internal/studio/source.go) to WebAssembly, bundles the matching Go runtime and browser controls, and includes third-party notices. [The preparation step](tools/starter/prepare.go) resolves five dependency sets. HTTP services can use memory, SQLite or PostgreSQL. Workers without HTTP can use memory or PostgreSQL. It needs the Go module cache or network access. No customer data enters that step. Keep `GOOS=js GOARCH=wasm` builds independent of runtime broker clients, filesystem writes, credential generation and port allocation.

The portable page uses `github.com/drblury/hatch/cmd/hatch@v1.0.0` for Studio fallback, startup, first request and port recovery. For a release, update `starterModule` in [the builder](tests/browser/build-starter.js) together with the [README](README.md#quick-start), [Studio](docs/STUDIO.md#download-a-source-project), [Getting started](docs/GETTING_STARTED.md#install), [backend workflow](docs/WORKFLOW.md#start-the-stack) and generated instructions. Keep the Go template pins in step with the [upgrade guide](docs/UPGRADING.md).

Chromium checks the nested shipping project with the checkout CLI and independently with the published module. Before the new tag exists, CI can set `HATCH_TEST_STARTER_COMMIT` to a published candidate’s full 40-character commit ID for the second check. Keep that override out of the download. After tagging, unset the override and rerun with the literal release pin. Save the tested revision with each result. Prime the Go modules first for offline work. Test the copied commands in a new folder without an existing `.env`.

When adding a profile, resolve its module files and cover the whole ZIP in [the offline browser tests](tests/browser/starter.js). The tests disable browser networking, download the source and compare each byte to a native `hatch init --from` replay, excluding the private `.env`. Include at least one request from a separate app. Keep cURL parsing literal, discard the host and never execute imported text. Check the first command with Go alone and with Hatch installed. Compare [reserved module names](internal/scaffold/reserved-modules.txt) with top-level packages from `go list std` on toolchain changes.

For a new request shape, start with a request from another app before testing recipes. Compare a sample to an [OpenAPI operation](tests/browser/testdata/shipping.yaml). Change the second item and omit one optional field. Check the first useful error in the browser, then send both valid and invalid bodies to the generated handler. Compare `hatch.yaml`, the HTTP and event schemas, the first request and the explorer’s submitted JSON. Use [the shape tests](tests/browser/shape.test.js) and [the Go tests](internal/scaffold/fields_test.go) for limit, recursion and choice boundaries. Verify that only explicit schema choices survive the handoff. Keep private sample values out of the project.

### Interfaces and integration boundaries

- In Studio, test the reviewed plan, cancellation, invalidation after edits, keyboard focus and the 320 px layout. Keep creation separate from changes to the local environment. The browser must never receive key values. The test in [studio.js](tests/browser/studio.js) exports a ZIP, imports it under a checksum, creates a service with two HTTP inputs and verifies both downstream topics against a running binary.
- For explorer links, run the generated API and Protoflow on two non-default ports. Check **Open Live flow** after a publish and a matched receipt. Verify the original ID after a retry, independent read access, a clean lock and a hidden link when operations are disabled. Keep keys out of viewer HTML, links and browser storage.
- For changes to [contract bundles](docs/BUNDLES.md), run `go test -count=1 ./internal/bundle ./internal/studio ./internal/commands -run 'Bundle|Handoff|Import|RoundTrip|Compare|Comparison'`. Exercise a recipe-only job, a checkout with API edits, an event-only consumer and a mismatched pin. Keep the ZIP reader independent of the working directory. Preserve byte compatibility with existing v1 archives or add an explicit format migration.
- When changing [comparison rules](docs/BUNDLES.md#compare-two-releases), include an edited contract, a reversed comparison and a client test for any claimed break. Keep JSON stable across the CLI and Studio. Check the standalone HTML without scripts or network access. Counts and exit status must include omitted findings. Keep payloads and private paths out of reports.
- For routing changes, exercise multiple sources and destinations, interrupted fan-out, contract drift and round trips through `hatch.yaml`. Check the [route guide](docs/EVENTS.md) and [original request ID](docs/TRACE.md) with real generated services.
- Test publication with the [local Git fixture](internal/commands/github_test.go). Avoid granting tests access to a real account. For [bundles](docs/BUNDLES.md), verify archive contents, tampering and byte-for-byte repeatability from a clean checkout.
- Include documentation and reproducible commands with new features. Capture screenshots from a disposable project with synthetic records. Keep private links, credentials, file paths and real customer identifiers out of browser recordings. Use the [brand kit](assets/brand/README.md) for graphics.

### Queue changes

Keep the metadata boundary in [`internal/queues`](internal/queues). The terminal receives a service interface. Only the dashboard client reads credentials. Exercise `go test -count=1 -run 'DLQ|Queue' ./internal/commands ./internal/ui ./internal/queues` for any change to selection, access, replay or metadata projection. The generated parcel test fails stock, checks the preview, requeues one message and verifies that audit ran once.

Check large decimal string IDs, two deliveries on the same request, a stale revision, a dropped POST response and a read-only session. Never auto-retry a replay or replace a missing revision with an unguarded write. Test the [terminal](docs/QUEUES.md) at 36 × 14 and at normal desktop size with `--no-motion`. Use a disposable service for [the restart drill](docs/RECOVERY.md). Keep generated manifests and template dependency pins in sync.

### Packaging

Install GoReleaser v2 and Node 22 or newer. CI uses GoReleaser v2.14.1 and Node 24. Start with an empty `dist/` or a fresh checkout. Run these commands from the repository root.

```sh
(cd tests/browser && npm ci --ignore-scripts)
task snapshot
(cd dist/packages && shasum -a 256 -c checksums.txt)
python3 tests/release.py
```

On Linux you can also use `sha256sum --check checksums.txt` from `dist/packages/`. The snapshot collects archives for macOS, Linux and Windows on amd64 and arm64 alongside Linux packages, the standalone `hatch-start.html` and checksums. The [Python 3 check](tests/release.py) verifies the hashes, archive contents, local guide links and Starter pin. Pass a download directory as the first argument to check a draft release. For a trusted snapshot you built locally on Linux or macOS, run `bash tests/packaged-service.sh`. It checks the CLI version and revision, generates a fresh service, verifies its contracts and runs its tests. Branch CI does this before tagging. The draft workflow repeats the check against the release version.

After the tag is available, set `HATCH_TEST_STARTER_HTML` to the absolute path of the verified `hatch-start.html` and run the [browser suite](#browser-tests) with `HATCH_TEST_STARTER_COMMIT` unset. This exercises the packaged page and the public CLI install together. Only use a trusted file.

The [packaging script](tools/release.mjs) keeps the walkthroughs and pictures local in the archives and links unbundled source to the build commit on GitHub. It collects dependency notices across the six native targets in `NOTICES.txt`. DEB and RPM packages place the notices in `/usr/share/doc/hatch/`. The [release workflow](.github/workflows/release.yml) prepares a draft for version tags. Verify its checksums and test the public Go install command before publishing. Local checks and snapshot builds do not require a tag.

See [Architecture](docs/ARCHITECTURE.md) for generation, transport and storage boundaries.
