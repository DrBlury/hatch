# Charm Integration Guide

Hatch uses [Charm](https://charm.sh) libraries to create a beautiful, interactive terminal experience. This document explains how we use Charm components.

## Why Charm?

Charm provides:
- **Beautiful UIs**: Professional-looking terminal interfaces
- **Cross-platform**: Works on macOS, Linux, and Windows
- **Well-maintained**: Active development and community
- **Composable**: Mix and match components

## Components We Use

### 1. Bubble Tea (`github.com/charmbracelet/bubbletea`)

**Purpose**: TUI framework for interactive components

**Usage**: For interactive prompts and complex UIs

**Example** (Future):
```go
type model struct {
    choices []string
    cursor  int
}

func (m model) Init() tea.Cmd {
    return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.KeyMsg:
        switch msg.String() {
        case "up", "k":
            if m.cursor > 0 {
                m.cursor--
            }
        case "down", "j":
            if m.cursor < len(m.choices)-1 {
                m.cursor++
            }
        case "enter":
            return m, tea.Quit
        }
    }
    return m, nil
}

func (m model) View() string {
    s := "Select transport:\n\n"
    for i, choice := range m.choices {
        cursor := " "
        if m.cursor == i {
            cursor = ">"
        }
        s += fmt.Sprintf("%s %s\n", cursor, choice)
    }
    return s
}
```

### 2. Lip Gloss (`github.com/charmbracelet/lipgloss`)

**Purpose**: Styling and layout

**Usage**: Colors, borders, padding, alignment

**Current Usage**:
```go
var (
    initStyle = lipgloss.NewStyle().
        Foreground(lipgloss.Color("205")).
        Bold(true)

    successStyle = lipgloss.NewStyle().
        Foreground(lipgloss.Color("42")).
        Bold(true)

    errorStyle = lipgloss.NewStyle().
        Foreground(lipgloss.Color("196")).
        Bold(true)
)
```

**Future Enhancements**:
```go
// Boxed content
box := lipgloss.NewStyle().
    Border(lipgloss.RoundedBorder()).
    BorderForeground(lipgloss.Color("205")).
    Padding(1, 2)

// Centered text
centered := lipgloss.NewStyle().
    Width(50).
    Align(lipgloss.Center)
```

### 3. Spinner (`github.com/charmbracelet/spinner`)

**Purpose**: Loading indicators

**Usage**: Show progress during async operations

**Current Implementation**:
```go
spinner := ui.NewSpinner("Creating project...")
spinner.Start()
defer spinner.Stop()
```

**Future Enhancement** (using Charm's spinner):
```go
import "github.com/charmbracelet/spinner"

s := spinner.New()
s.Spinner = spinner.Dot
s.Style = spinner.Style{
    Foreground: "205",
    Bold:       true,
}
s.Suffix = " Creating project..."
```

### 4. Table (`github.com/charmbracelet/table`)

**Purpose**: Beautiful tables

**Usage**: Display lists (handlers, configs, etc.)

**Future Example**:
```go
import "github.com/charmbracelet/table"

t := table.New().
    Border(lipgloss.RoundedBorder()).
    BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("205"))).
    StyleFunc(func(row, col int) lipgloss.Style {
        return lipgloss.NewStyle().Padding(0, 1)
    }).
    Headers("Handler", "Type", "Consume", "Publish").
    Rows(
        []string{"OrderCreated", "proto", "orders.created", ""},
        []string{"ProcessPayment", "json", "payments.process", "payments.completed"},
    )

fmt.Println(t)
```

### 5. Progress (`github.com/charmbracelet/progress`)

**Purpose**: Progress bars

**Usage**: Long-running operations

**Future Example**:
```go
import "github.com/charmbracelet/progress"

prog := progress.New(progress.WithScaledGradient("#FF7CCB", "#FDFF8C"))
prog.Width = 50
prog.ShowPercentage = true

for i := 0; i <= 100; i++ {
    fmt.Printf("\r%s", prog.ViewAs(float64(i)/100))
    time.Sleep(50 * time.Millisecond)
}
```

## Color Palette

We use a consistent color scheme:

- **Primary/Magenta**: `205` - Main brand color
- **Success/Green**: `42` - Success messages
- **Error/Red**: `196` - Error messages
- **Warning/Yellow**: `220` - Warnings (future)
- **Info/Blue**: `39` - Information (future)
- **Faint/Gray**: For secondary text

## Best Practices

1. **Consistent Styling**: Use predefined styles
2. **Responsive**: Handle terminal size changes
3. **Accessible**: Ensure colors work in different terminals
4. **Graceful Degradation**: Fall back if terminal doesn't support features
5. **Performance**: Don't block on UI updates

## Future Interactive Features

### Transport Selection

```go
// Interactive transport picker
transports := []string{"kafka", "rabbitmq", "nats", "aws", "http", "io", "sqlite", "postgres", "channel"}
selected := picker.Run(transports)
```

### Handler Configuration

```go
// Multi-step form for handler creation
form := NewForm().
    Input("Handler Name", "OrderCreated").
    Select("Type", []string{"proto", "json", "cloudevents"}).
    Input("Consume Queue", "orders.created").
    Input("Publish Queue", "").
    Run()
```

### Configuration Viewer

```go
// Pretty config display
config := loadConfig(".env")
display := NewConfigViewer(config).
    WithColors().
    WithSections().
    Render()
```

## Resources

- [Charm Documentation](https://charm.sh)
- [Bubble Tea Examples](https://github.com/charmbracelet/bubbletea/tree/master/examples)
- [Lip Gloss Examples](https://github.com/charmbracelet/lipgloss/tree/master/examples)
- [Charm Community](https://charm.sh/community)
