# Terminal setup

Run `hatch init` to create a service or `hatch add` inside a project to register another handler. Use `-i` with a name to prefill a wizard.

| Key | Action |
| --- | --- |
| ↑ / ↓ or `k` / `j` | Move through a list |
| Space | Toggle a feature |
| Enter | Accept a field, advance or confirm the final review |
| Shift+Tab or Ctrl+B | Go back one step |
| Escape or Ctrl+C | Cancel before generation |

A blank module field uses the service name. A blank publish topic creates a terminal consumer. The wizard keeps the current choice visible in a short terminal. Selecting another starter replaces the feature and starter defaults, including any sample routes and handlers.

## Scripts

Supply explicit values in a non-interactive terminal. Use `--interactive=false` to suppress automatic prompts, `--no-color` or `NO_COLOR=1` to disable color, and `--dry-run` to preview file changes. Results go to stdout. The interactive UI, progress and errors go to stderr.

```sh
hatch templates --json
hatch init events --template minimal --module example.com/events --interactive=false
cd events
hatch add Relay --type json --consume events.in --publish events.out
hatch inspect --json
```

## Implementation

[The wizard](../internal/ui/init.go) is a Bubble Tea model. Bubbles supplies the text input and Lip Gloss handles wrapping and styles. The model stores a `scaffold.Project` or `scaffold.Handler`. Navigation and review are separate from writes. Only the command layer starts generation after confirmation.

The [spinner](../internal/ui/spinner.go) runs on an interactive stderr while the Go toolchain resolves modules. Redirected output contains no progress frames.

Run `go test ./internal/ui` for keyboard, validation, resizing and cancellation tests. For manual checks, shrink the terminal, navigate back from review and switch between the catalog and minimal starters before confirming.
