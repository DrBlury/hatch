# Contributing to Hatch

Use Go 1.26 or newer. [Task](https://taskfile.dev) is optional. The generated-service tests download Go modules on their first run. They use local channels, temporary projects and loopback ports.

```sh
go mod download
go build -o bin/hatch ./cmd/hatch
go test -short ./...
go test -count=1 -timeout=15m ./...
```

Work on a feature branch. Include a regression test for behavior changes and update the CLI help, [guide](docs/GETTING_STARTED.md) and generated README where appropriate. Describe the generated behavior and the checks you ran in your pull request.

## Where to make a change

| Area | Source |
| --- | --- |
| Commands, process execution, diagnostics | [internal/commands](internal/commands) |
| Project recipes, filesystem edits, conflict detection | [internal/scaffold](internal/scaffold) |
| Starters, handlers, resource storage and browser pages | [embedded templates](internal/scaffold/templates) |
| Shared service settings | [internal/serviceconfig](internal/serviceconfig) |
| Interactive setup and development console | [internal/ui](internal/ui) |
| Rebuilds and process management | [internal/dev](internal/dev) |
| Database, key-value and tool catalog | [integrations.go](internal/scaffold/integrations.go) |
| Reusable recipes | [examples](examples) |

Keep the generator independent of the current working tree. Templates ship inside the CLI, including dotfiles. Format Go files with `gofmt` and exercise the rendered code. A template can parse successfully while producing Go that fails at build time.

## Run checks

- `task quick` exercises generator and CLI tests, including the starter, transport and storage matrices, without building the generated modules.
- `task check` checks formatting and modules, runs `go vet` and executes race-enabled tests. A C compiler is required for the race detector.
- `task lint` runs a locally installed `golangci-lint`.
- `task test-coverage` writes `coverage.out` and `coverage.html`.

The full Go tests build generated modules, run sample payloads through all four message formats, exercise recipes, inspect live HTTP and monitoring results, and check telemetry delivery to a temporary OTLP/HTTP receiver. Tests that require POSIX signals skip that portion on Windows.

### Broker and storage tests

Docker Compose v2 with BuildKit is required. The tests pull local development images and run isolated disposable stacks. They remove their own services, networks, volumes and locally built images on exit. The AWS test uses Moto.

```sh
task integration TRANSPORTS=sqlite,nats-jetstream
task integration
task stores STORES=sqlite,postgres
task stores
```

The equivalent Go command for the full matrix is `HATCH_TEST_COMPOSE=all go test -count=1 -timeout=30m -run '^Test(ComposeStacks|BackendProfile)$' -v ./internal/commands`. The SQLite transport case starts MongoDB, tests concurrent updates and verifies persistence through a service restart.

`HATCH_TEST_STORES=all go test -count=1 -timeout=40m -run '^TestStorageStacks$' -v ./internal/commands` runs the [storage and tools](docs/INTEGRATIONS.md) tests. Choose a subset with a comma-separated list of `sqlite`, `postgres`, `mysql`, `mariadb`, `cockroachdb`, `mongodb` and `tools`. Each database is paired with a key-value adapter. The tools case exercises local mail, object storage, traces, metrics and web interfaces.

CI runs the full storage suite on branch pushes and manual runs. Pull requests exercise SQLite with bbolt and PostgreSQL with Redis. Regular transport checks cover SQLite, Core NATS, JetStream and HTTP. The backend profile test launches a complete protected service, rotates credentials, verifies the old token is rejected and reads a saved receipt after restart. A manual CI run covers all ten transports.

### Browser tests

Node 22 or newer and Playwright are development-only dependencies. Run these commands from the repository root.

```sh
cd tests/browser
npm ci --ignore-scripts
npx playwright install chromium firefox webkit
HATCH_TEST_BROWSER=chromium,firefox,webkit npm test
```

The default engine is Chromium. CI runs all three engines in the official Playwright image. When upgrading Playwright, update the matching image tag and digest in [ci.yml](.github/workflows/ci.yml) with the lockfile. The suite builds Hatch, generates a service, creates a fresh browser context for each screen size, runs dashboard and API interactions and rejects external asset requests. On macOS keep the normal login home. The suite skips WebKit when the default user keychain is unavailable.

### Packaging

`task snapshot` requires GoReleaser v2. It builds archives for macOS, Linux and Windows on amd64 and arm64 plus Linux packages and checksums. Use an empty `dist` directory. The [release workflow](.github/workflows/release.yml) creates a draft only for version tags. Local checks and snapshot builds do not require a tag.

See [Architecture](docs/ARCHITECTURE.md) for generation, transport and storage boundaries.
