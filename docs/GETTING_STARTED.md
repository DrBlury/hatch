# Getting Started with Hatch

Install Go 1.26 or newer before starting.

## Installation

### From Source

```bash
git clone https://github.com/drblury/hatch.git
cd hatch
go install ./cmd/hatch
```

### Via Go Install

```bash
go install github.com/drblury/hatch/cmd/hatch@latest
```

## Quick Start

### 1. Initialize a New Project

```bash
hatch init my-service --transport channel --with-simulator
```

This creates:
- Project directory structure
- `main.go` with service setup
- `.env` and `.env.example` with transport configuration
- `go.mod` with dependencies
- Example handlers (if `--with-examples` is set)

### 2. Navigate to Your Project

```bash
cd my-service
go mod tidy
```

### 3. Configure Your Transport

Edit `.env` to match your environment:

```bash
PUB_SUB_SYSTEM=channel
WEBUI_ENABLED=true
WEBUI_PORT=8081
```

### 4. Add a Handler

```bash
hatch add OrderCreated \
  --type proto \
  --consume orders.created \
  --publish orders.processed
```

### 5. Validate Configuration

```bash
hatch validate .env
```

### 6. Run Your Service

```bash
go run .
```

Open [the handler list](http://localhost:8081/api/handlers) to check simulator traffic. The simulator and the order handler use different queues. Press Ctrl+C to stop.

## Next Steps

- Read the [Architecture Guide](ARCHITECTURE.md)
- Learn about [Charm Integration](CHARM_INTEGRATION.md)
- Check out [Contributing Guidelines](../CONTRIBUTING.md)

## Common Workflows

### Creating a Kafka Service

```bash
hatch init order-service --transport kafka
cd order-service
hatch add OrderCreated --type proto --consume orders.created
hatch validate .env
go mod tidy
go run main.go
```

### Creating a PostgreSQL Queue Service

```bash
hatch init job-processor --transport postgres
cd job-processor
hatch add ProcessJob --type json --consume jobs.process
hatch validate .env
go mod tidy
go run main.go
```

## Troubleshooting

### "not in a Protoflow project"

Make sure you're in a directory with `go.mod` or `.env`, or run commands from the project root.

### "config file not found"

Ensure `.env` exists, or specify the path with `--config`.

### Build Errors

Make sure you have the Protoflow library available. If using a local path, update the `replace` directive in `go.mod`.

## Getting Help

- Open an issue on GitHub
- Check the documentation
- Review examples in the Protoflow repository
