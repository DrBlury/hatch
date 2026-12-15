# ![Hatch](assets/banner.jpg)

[![Go Version](https://img.shields.io/github/go-mod/go-version/drblury/hatch?filename=go.mod)](https://go.dev/)
[![License](https://img.shields.io/github/license/drblury/hatch)](LICENSE)

**Create an event-driven Go service from your terminal.** Hatch guides you through transport selection and generates a [Protoflow](https://github.com/DrBlury/protoflow) project with configuration, telemetry and a place for your handlers.

[Quick start](#quick-start) · [Commands](#commands) · [Generated files](#what-gets-generated) · [Development](#development)

## From a directory to a handler

| Command | Result |
| --- | --- |
| `hatch init orders` | Create a service using an in-memory channel. Run `hatch init` without a name for the interactive setup. |
| `hatch add OrderCreated --type json --consume orders.created` | Generate a handler from inside the project directory. |
| `hatch validate .env` | Check the configuration before starting the service. |

## Installation

Use Go 1.26 or newer. Make sure your Go binary directory is on your `PATH`.

```bash
go install github.com/drblury/hatch/cmd/hatch@latest
hatch --help
```

### From source

```bash
git clone https://github.com/drblury/hatch.git
cd hatch
go install ./cmd/hatch
```

## Quick Start

Start with the in-memory transport so you can explore the project without a broker.

```bash
hatch init orders --transport channel --with-simulator
cd orders
hatch add OrderCreated --type json --consume orders.created
hatch validate .env
go run .
```

The simulator publishes to `simulator.input` every five seconds. Open [the handler list](http://localhost:8081/api/handlers) and watch `messages_processed` increase for `simulator`. The separate `orders.created` handler will stay idle until you send it an order. Press Ctrl+C to stop the service.

Edit `handlers/ordercreated.go` to define your JSON fields. For Protobuf, use `--type proto` and replace `*structpb.Struct` with your generated message type. The service reads `.env` at startup and gives process environment variables priority. Set `MONGO_URL` to enable the optional MongoDB connection and outgoing message store.

## Commands

### `hatch init [name]`

Scaffold a new Protoflow service project.

**Options:**
- `--transport <name>` - Select transport (kafka, rabbitmq, nats, aws, http, io, sqlite, postgres, channel)
- `--with-examples` - Include example handlers
- `--with-simulator` - Include event simulator
- `--interactive` - Use interactive mode (default when no args provided)

**Example:**
```bash
hatch init my-service --transport kafka
```

### `hatch add <name>`

Generate boilerplate for a new handler.

**Options:**
- `--type <proto|json|cloudevents>` - Handler type (default: proto)
- `--consume <queue>` - Consume queue/topic (required)
- `--publish <queue>` - Publish queue/topic (optional)
- `--interactive` - Use interactive mode (default)

**Example:**
```bash
hatch add ProcessPayment \
  --type json \
  --consume payments.process \
  --publish payments.completed
```

### `hatch validate [config-file]`

Validate Protoflow configuration without running the service.

**Options:**
- `--config <file>` - Configuration file path (default: .env)
- `--verbose` - Show detailed validation results

**Example:**
```bash
hatch validate .env
hatch validate --config .env --verbose
```

## What Gets Generated

The generated project includes these components.

- **App Orchestration** (`internal/app`) - Lifecycle management, graceful shutdown, initialization
- **Use Case Layer** (`internal/usecase`) - Business logic separation from handlers
- **Event Handling** (`internal/events`) - Event service setup with middleware, validation, retries
- **Database Support** (`internal/database`) - MongoDB integration with health checks
- **Observability** (`pkg/logging`) - Structured logging, OTEL tracing & metrics (stubs ready for implementation)
- **Configuration** - Viper-based config with environment variable support
- **Development Tools** - Pre-commit hooks, Taskfile, comprehensive `.env.example`

## Architecture

[Bubble Tea](https://github.com/charmbracelet/bubbletea) manages the interactive setup. [Bubbles](https://github.com/charmbracelet/bubbles) provides terminal components and [Lip Gloss](https://github.com/charmbracelet/lipgloss) styles them. The generator lives in [internal/scaffold](internal/scaffold), separate from the [CLI commands](internal/commands).

## Development

### Prerequisites

- Go 1.26 or newer
- Protoflow library (for validation)

### Building

```bash
go build -o hatch ./cmd/hatch
```

### Running Tests

```bash
# Run all tests
go test ./...

# Run tests with coverage
go test -v -race -coverprofile=coverage.out -covermode=atomic ./...
go tool cover -func=coverage.out
go tool cover -html=coverage.out -o coverage.html

# Run tests with verbose output
go test -v ./...
```

### Generated Project Structure

When you run `hatch init`, Hatch creates the following project structure.

```
my-service/
├── main.go                  # Entry point with build metadata
├── go.mod                   # Dependencies
├── .env.example             # Environment configuration template
├── .pre-commit-config.yaml  # Pre-commit hooks
├── taskfile.yml             # Task automation
├── handlers/
│   ├── registry.go         # Handler registration
│   └── *.go                # Your event handlers
├── internal/
│   ├── app/                # Application orchestration
│   │   ├── app.go          # Main app lifecycle
│   │   ├── bootstrap.go    # Initialization
│   │   ├── config.go       # Viper-based config
│   │   └── http_server.go  # HTTP server setup
│   ├── usecase/            # Business logic layer
│   │   └── usecase.go      # Use case implementation
│   ├── events/             # Event handling
│   │   ├── events_setup.go # Event service setup
│   │   ├── validator.go    # Event validation
│   │   └── config.go       # Events config
│   └── database/           # Database support
│       ├── db.go           # MongoDB connection
│       └── config.go       # Database config
└── pkg/
    └── logging/            # Logging & observability
        ├── logging.go      # Structured logging
        ├── tracing/        # OTEL tracing
        └── metrics/        # OTEL metrics
```

### CLI Project Structure

```
hatch/
├── cmd/hatch/          # CLI entry point
├── internal/
│   ├── commands/           # Command implementations
│   ├── ui/                 # Charm UI components
│   └── scaffold/           # Code generation & templates
├── docs/                   # Documentation
└── README.md
```

## Testing

The project maintains high test coverage with comprehensive unit tests:

```bash
# Run all tests with coverage
go test -v -race -coverprofile=coverage.out -covermode=atomic ./...
go tool cover -func=coverage.out
go tool cover -html=coverage.out -o coverage.html
```

## Releases

The [GoReleaser configuration](.goreleaser.yml) targets Linux, macOS and Windows on amd64 and arm64. To try the current code, use the [source installation](#from-source).

## Contributing

Contributions are welcome! Please see [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

### Development Setup

1. Clone the repository
2. Install dependencies: `go mod download`
3. Run tests: `go test ./...`
4. Build: `go build ./cmd/hatch`

## License

MIT License - see [LICENSE](LICENSE) file.

## Related Projects

- [Protoflow](https://github.com/drblury/protoflow) - The main library
- [Charm](https://charm.sh) - Beautiful CLI tools
- [Event-Driven-Service-Example](https://github.com/drblury/Event-Driven-Service-Example) - Reference implementation
