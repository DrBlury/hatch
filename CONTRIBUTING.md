# Contributing to Hatch

Thank you for your interest in contributing to Hatch! This document provides guidelines and instructions for contributing.

## Development Setup

1. **Clone the repository**
   ```bash
   git clone https://github.com/drblury/hatch.git
   cd hatch
   ```

2. **Install dependencies**
   ```bash
   go mod download
   ```

3. **Build the CLI**
   ```bash
   make build
   ```

4. **Run tests**
   ```bash
   make test
   ```

## Project Structure

```
hatch/
├── cmd/hatch/        # CLI entry point
├── internal/
│   ├── commands/        # Command implementations
│   ├── ui/              # Charm UI components
│   ├── scaffold/        # Code generation
│   └── config/         # Configuration handling
├── templates/           # Code templates (if needed)
└── docs/                # Documentation
```

## Code Style

- Follow Go conventions and idioms
- Use `gofmt` for formatting
- Run `golangci-lint` before committing
- Write tests for new features
- Document exported functions and types

## Adding a New Command

1. Create a new file in `internal/commands/`
2. Implement the command using Cobra
3. Use Charm components for UI (spinner, table, etc.)
4. Add tests
5. Update documentation

Example:

```go
func NewMyCommand() *cobra.Command {
    cmd := &cobra.Command{
        Use:   "mycommand",
        Short: "Description",
        RunE: func(cmd *cobra.Command, args []string) error {
            // Implementation
        },
    }
    return cmd
}
```

## Using Charm Components

Hatch uses [Charm](https://charm.sh) libraries for beautiful terminal UIs:

- **Bubble Tea**: For interactive TUI components
- **Lip Gloss**: For styling and colors
- **Spinner**: For loading indicators
- **Table**: For tabular data display

See the existing commands for examples.

## Testing

- Write unit tests for all new features
- Test error cases
- Test edge cases
- Run `make test-coverage` to check coverage

## Submitting Changes

1. Create a feature branch
2. Make your changes
3. Write/update tests
4. Update documentation
5. Run `make lint` and `make test`
6. Submit a pull request

## Commit Messages

Use clear, descriptive commit messages:

```
Add protoflow validate command

- Implement configuration validation
- Add YAML config loading
- Add verbose output option
```

## Questions?

Open an issue or start a discussion!
