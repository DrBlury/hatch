# Hatch Architecture

## Overview

Hatch is built with a focus on developer experience, using [Charm](https://charm.sh) components to create a beautiful, interactive terminal interface.

## Technology Stack

### Core Libraries

- **[Cobra](https://github.com/spf13/cobra)**: CLI framework for command structure
- **[Bubble Tea](https://github.com/charmbracelet/bubbletea)**: TUI framework for interactive components
- **[Lip Gloss](https://github.com/charmbracelet/lipgloss)**: Styling and layout
- **[Spinner](https://github.com/charmbracelet/spinner)**: Loading indicators

### Dependencies

- **Protoflow Library**: For configuration validation and type definitions
- **YAML Parser**: For configuration file parsing

## Architecture Principles

1. **Separation of Concerns**: Commands, UI, and scaffolding are separate
2. **Composability**: UI components can be reused across commands
3. **Extensibility**: Easy to add new commands and features
4. **User Experience**: Beautiful, responsive, and helpful

## Component Structure

### Commands (`internal/commands/`)

Each command is a self-contained Cobra command:

- `init.go`: Project scaffolding
- `handler.go`: Handler generation
- `validate.go`: Configuration validation

Commands use UI components for consistent experience.

### UI Components (`internal/ui/`)

Reusable UI components built with Charm:

- `spinner.go`: Loading indicators
- `table.go`: Tabular data display (future)
- `progress.go`: Progress bars (future)

### Scaffolding (`internal/scaffold/`)

Code generation logic:

- `project.go`: Project structure generation
- `handler.go`: Handler boilerplate generation

Uses Go templates for code generation.

### Configuration (`internal/config/`)

Configuration file handling:

- `loader.go`: YAML/JSON config loading
- Validation integration with Protoflow library

## Command Flow

### Init Command

```
User Input → Validate → Show Spinner → Generate Files → Success Message
```

### Handler Add Command

```
User Input → Validate → Find Project → Generate Handler → Update main.go → Success
```

### Validate Command

```
Load Config → Parse → Validate → Show Results
```

## UI Patterns

### Spinners

Used for async operations:

```go
spinner := ui.NewSpinner("Creating project...")
spinner.Start()
defer spinner.Stop()
```

### Styling

Consistent color scheme:

- **Primary**: `205` (magenta/pink)
- **Success**: `42` (green)
- **Error**: `196` (red)
- **Faint**: Gray for secondary text

### Interactive Mode

Future enhancement using Bubble Tea for:

- Project name input
- Transport selection
- Handler configuration

## Error Handling

- Clear error messages
- Actionable suggestions
- Graceful degradation
- Exit codes: 0 (success), 1 (error)

## Future Enhancements

1. **Interactive Mode**: Full Bubble Tea TUI for all commands
2. **Progress Bars**: For long-running operations
3. **Tables**: For displaying lists (handlers, configs)
4. **Themes**: Customizable color schemes
5. **Plugins**: Extensible command system

## Integration with Protoflow

The CLI integrates with the Protoflow library for:

- Configuration validation
- Type definitions
- Best practices

This ensures consistency between CLI-generated code and library usage.
