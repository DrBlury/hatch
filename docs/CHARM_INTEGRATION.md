# Hatch in the terminal

**Choosing replicas.** In Quick start, Business scenarios or New service, choose a shared server or Kubernetes for work that needs to survive a restart. The terminal explains traffic patterns and shows the database connection budget. Fixed workers need no autoscaler. Automatic scaling needs KEDA. Inside a generated shared service choose **Add a handler**, JSON, one input and no output topics. The final choice offers an idempotent HTTPS recipient. Keep **Finish here** unless the recipient persists a deduplication key. Run `hatch cluster` in a Kubernetes service to review the next steps. [Check requirements and limits](KUBERNETES.md).

**Try a different target from Review.** Open **Where will this run?** from an example, a quick start or a scenario. Switch to Kubernetes to preview the chart. Return to local development with the same starter to recover your transport, database, KV, ports and local settings. The service name, module and secret names stay with the service. In a project with an HTTPS delivery handler keep a shared target until the handler is removed. Projects with the simulator enabled must stay local.

Run `hatch` in an empty directory to create a Go service. Inside a generated module, the same command opens project actions. Start development, inspect the recipe, send a sample event, add a handler or collection, check the project or manage its Compose stack.

![Hatch launcher with an animated capsule and a choice of creating a service or exploring templates and integrations](../assets/terminal.png)

## Quick start

Select **Quick start**, choose [local, backend or full](SETUP.md) and enter a project name. Review the service, then press `Enter` to confirm. Local defaults to creating files. Backend and full offer to start the stack with Docker Compose. Change **After creation** under **Setup** for live Go development, dependencies only, or files only.

## Browse examples

Choose **Browse examples** and press `/` to filter by name, technology or description. Choose **Protobuf parcel scans** for the [typed flow](PROTOBUF.md). Accept the proposed name or type a new one. Review includes the complete configured service. Choosing an example leaves the launch action at files only until you change it.

For a script, list the same recipes with `hatch examples --json`. Run `hatch examples parcel-scans` to print the original YAML or `hatch examples parcel-scans --json` to see the resolved configuration.

## Business scenarios

Choose **Business scenarios** on the home screen. Select the workflow, select the infrastructure and name the service. In review, press `f` to see the file list. Change the scenario or profile from the review screen before committing. The inventory, reconciliation and rollout cases come with a command API and a test sequence.

![Review of the inventory service with its case files, database, broker and private environment](../assets/warehouse.png)

Inside the running module, use `hatch exercise`. Keep the scope from the summary to run `hatch exercise --check <scope>` after a restart. The [case guide](SCENARIOS.md) walks through the API and recovery behavior.

## From a template to a project

1. Choose **Create a service** and enter a directory name. You can also start with **Explore templates** or **Browse integrations**. Selecting a tool in the browser preselects compatible storage.
2. Select a starter. Check the event flow under the list. Leave the Go module field blank to use the suggested import path.
3. Choose the [event transport, application database and key-value store](INTEGRATIONS.md) separately. For a service with no external servers, use `channel`, `memory` and `none`.
4. Toggle tools and service features. Hatch explains unavailable selections. For example, Grafana adds Prometheus and enables the service metrics endpoint.
5. In **Local setup**, use `←` or `→` to cycle choices. Press `Enter` to edit ports, intervals and app secret names. Use `Ctrl+U` to clear a field or `Esc` to discard the edit.
6. Review the project. Open any numbered row to change it, then return to review. Press `f` to see the file list. Hatch checks for conflicts before it writes anything.

![Review of a storefront project showing its directory tree, local dependencies and nine editable options](../assets/review.png)

Changing a starter resets its sample handlers, routes and feature defaults. Use `hatch init -i --from existing/hatch.yaml` to start with a saved recipe. A verified [contract bundle](BUNDLES.md) also works with `hatch init -i --from service.zip --sha256 "$EXPECTED_SHA256"`. Supply another directory name before confirming. Custom Go edits stay in the original directory.

### Keyboard

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | Move through choices |
| `1`–`9` | Highlight a numbered choice |
| `Home` `End` `PgUp` `PgDn` | Navigate a long list or the file preview |
| `/` or `Ctrl+F` | Search names, descriptions and event flows |
| `Space` | Toggle the selected tool or feature |
| `Enter` | Accept a choice, apply a filter result or confirm review |
| `Shift+Tab` or `Ctrl+B` | Go back one step |
| `Ctrl+U` | Clear the input before the cursor or clear a search |
| `Ctrl+R` | Review a new service using remaining defaults |
| `f` | Inspect planned files or environment keys at review |
| `?` or `F1` | Show help. Use `F1` in a text field. |
| `Esc` | Dismiss a filter or overlay, return home or cancel a direct wizard |
| `Ctrl+C` | Quit setup without writing |

Prefill a wizard from flags. In a service with an HTTP API, the collection wizard builds a validated schema and five HTTP operations. Leave the path and fields empty for the suggested defaults.

```sh
hatch init -i storefront --template orders --database sqlite --kv bbolt
cd storefront
hatch add -i Dispatch --type json
hatch api add-resource -i Ticket
```

## Design a service in a browser

Choose **Hatch Studio** from the menu or run `hatch studio`. [Follow the parcel tutorial](STUDIO.md) to connect two inputs and two outputs. In the terminal handler wizard, enter comma-separated topic names for both **Consume** and **Publish**. Review the entire list before saving. For the [live timeline and dead-letter queue](SETUP.md#follow-messages-and-handle-dead-letters), select read or replay access in setup. Replay needs a SQLite or PostgreSQL message transport.

## Edit an existing service

Select **Configure environment** inside a project or run `hatch setup -i`. Use `/` to find a setting, choose ports or mark application keys for rotation. Press `Ctrl+R` to review and `f` to see the affected names. Confirm to update just `.env`. Use `Ctrl+C` to leave the file untouched. Run `hatch setup -i --dry-run` to rehearse.

![Review of a session key rotation, a local port change and a log level change](../assets/environment.png)

## Follow a request

Open **HTTP routes** in a generated API. Type `/post /orders` to filter by method and path. Press Enter to open the route, then choose **Follow event**. The topic view shows producers, the consumer, any next topic and an example when available.

![Event browser for an orders service](../assets/terminal-events.png)

**Try locally** opens an editable message. Confirm the review to run the handlers with isolated transport and storage. **Compare live** reads both documents from a running service. **Live smoke test** shows exactly what it will write and waits for confirmation. `Ctrl+B` goes back a step. `Esc` clears an active search or returns to the project menu.

### Check an existing receipt

Open `hatch` inside an orders or example API project and type `/receipt`. Paste the record ID or the local `Location`. The next field accepts the original POST's `X-Request-ID`. Leave it empty to check the record ID alone. Review the GET and press Enter to read the receipt from the running service. Changing the record clears the previous request ID. The lookup never repeats a POST.

![Receipt lookup in a compact terminal showing both full identifiers before the read](../assets/terminal-receipt.png)

Use `/diff` in any project to compare generated files and the Protoflow and APIWeaver versions against the current templates. The comparison keeps your files intact. See [updating a service](UPGRADING.md) to review a single file or try a fresh render.

## Review failed deliveries

In a generated service with a SQLite or PostgreSQL message transport and dashboard operations enabled, choose **Dead letters**. You can also run `hatch dlq -i`. Press `/` on the input list to find a request across subscribed queues. Press `Enter` to open one matching topic, then `Enter` to review a delivery. Use `/` inside a topic to search that queue only. Press `t` to follow the request. The **Reader** role can inspect events and queues. An operator can press `r` and confirm one reviewed delivery by typing its queue ID.

[See all queue controls and replay outcomes](QUEUES.md). The [recovery lab](RECOVERY.md) creates a partial failure you can try safely in a disposable directory.

## Develop with live logs

Run `hatch dev --deps` to start dependencies and the service together. If dependencies are running already, use `hatch dev`. It compiles the service, runs it in the module root, and watches Go source, API contracts, browser assets, module files and `.env`. It ignores build output, database files and Go test files. A [project-local Go workspace](../CONTRIBUTING.md#test-local-library-changes) also enables rebuilds after APIWeaver and Protoflow edits.

![Development console with live prices and simulator events from a running service](../assets/dev.png)

| Key | Action |
| --- | --- |
| `t` | Review a local test request when available |
| `o` | Open the running project’s API explorer when enabled |
| `Tab` or `?` | Show configured local addresses and shortcuts |
| `/` then `Enter` | Filter by log level, message or displayed fields |
| `e` | Toggle warnings and errors |
| `p` or `Space` | Freeze or resume the view while the service keeps running |
| `↑` `↓` `PgUp` `PgDn` | Scroll through the last 500 lines |
| `Esc` | Clear filters and resume live output |
| `c` | Clear the display buffer |
| `r` | Request another build |
| `q` or `Ctrl+C` | Stop the child process and leave the console |

The small activity graph counts incoming log lines. The dashboard linked in `hatch config` measures actual handler throughput. The address list reflects the latest build's configuration. Use `/readyz` on services with probes to check dependencies.

Hatch builds a replacement binary before stopping the previous one. Failed compilation or configuration checks leave the last good process running. A startup failure after replacement appears in the log. Correct the problem and save, or press `r` to retry. In-memory data resets on a successful restart. On Windows the development runner terminates the child directly. Compose dependencies stay up until `hatch stack down`.

### Use your own request

Start `hatch dev` and wait for **running**. Press `o` to open the generated API explorer on the current port. Hatch checks the name of the local documentation page without sending a key or application data. When the contract identifies your first sample route, the explorer selects that operation. Opening the page sends no business request.

Check the project name and the method and path. On a protected route, copy only the value after `HATCH_API_TOKEN=` in this service’s private `.env`. Use **Fields** to change one value or **JSON** to paste your own body. Select **Send request** once and read **Response**. HTTP 202 signals acceptance. Use **Open receipt** or **Open Live flow** when offered to check what happened next.

If the page does not open, press `Tab` to see [your running service’s addresses](../assets/dev-addresses.png). The **API explorer** address is available for services with the API and documentation enabled. A saved port can belong to another project. Check the service name before pasting a key. [Move to a free port](STUDIO.md#work-alongside-a-service-that-is-already-running) if needed.

### Test a request

In an interactive `hatch dev` session, wait for **running**. Press `t` to review the address and a synthetic sample. Nothing is sent on opening. Use the arrow keys to finish reviewing a long body. Press `Esc` to cancel or `Enter` to send once. A POST or PUT can change real data and trigger application code. Each new submission requires a new review.

![The development console shows a local POST and its JSON before asking whether to send](../assets/dev-request.png)

Check the HTTP result. **201** means the service created a record. **202** means a submission was accepted. A write can succeed even if the caller times out, so check the service before sending again.

**Follow the handlers.** If the response confirms publication and includes a request ID, a service with dashboard read access can offer `f`. Press it to watch recent activity for that ID for up to 15 seconds. Use `↑` and `↓` for a long list. When paused, `f` reads again without another submission. `Esc` returns to the HTTP result. Press it again for logs or use `Tab` for local addresses.

![The sensor receiver publishes to reporting and archival handlers](../assets/dev-flow.png)

The console contacts the local API and reads events with the separate reader credential. It displays the HTTP status, a recognized request ID and event metadata. Event history covers up to 512 observations across the running process and clears on restart. Check the actual record or receipt for the outcome. Use [Live flow or the trace command](TRACE.md) for a longer investigation.

**Missing shortcut?** Look for `t` on the live screen, outside log search. Plain logs, a one-shot run, a build in progress, an occupied API address and services without a safe sample can leave it unavailable. Use the command in the generated README. A business scenario uses `hatch exercise`. A worker without HTTP uses `hatch try` in an isolated process.

## Scripts and accessibility

- `hatch --no-motion` or `HATCH_NO_MOTION=1` disables the moving illustration, animated progress, cursor blink and spinner. `--no-color` and `NO_COLOR=1` turn off color.
- `hatch tui` explicitly opens the builder. Redirecting plain `hatch` prints help. For automation, pass flags, use `--interactive=false` and add `--dry-run` to preview generator changes.
- `hatch dev --plain` prints the configured local addresses on startup and streams the service's original output. Add `--watch=false` to run once. Redirected development sessions automatically use plain output.
- `hatch scenarios --json`, `hatch templates --json`, `hatch integrations --json` and `hatch inspect --json` are suitable for scripts. Use `hatch completion --help` for shell integration.

## Implementation

[Bubble Tea](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/ui/init.go) manages the terminal state. Bubbles supplies text inputs, Lip Gloss styles the light and dark palettes, and Harmonica drives progress. The [illustration](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/ui/art.go) samples a [3D capsule](https://github.com/DrBlury/hatch/tree/v1.0.0/internal/brand) using half-block characters. In monochrome it switches to printable ASCII. The [banner renderer](https://github.com/DrBlury/hatch/blob/v1.0.0/tools/banner/README.md) shares its geometry. The [runner](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/dev/runner.go) owns the subprocess separately from the [log viewer](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/ui/dev.go). Both guided setup and the command-line flags use the same generator and validation rules.
