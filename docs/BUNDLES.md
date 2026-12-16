# Hand off a service contract

Run `hatch bundle` inside a generated service. It applies the offline checks from `hatch contracts`, including handler wiring, event drift and HTTP publishers. It packages the current checked OpenAPI resources, including local edits. No service process, environment file, Go build, broker, Docker daemon or network connection is needed.

## Create and verify

For a complete example, start in an empty directory with Hatch installed.

```sh
hatch init warehouse --scenario inventory --transport sqlite --operations replay \
  --secret SESSION_KEY --skip-tidy
cd warehouse
hatch add Relay --type json --consume stock.web,stock.shop \
  --publish stock.reserve,audit.orders
hatch bundle ../warehouse.zip --json
cd ..
hatch bundle verify warehouse.zip
unzip -p warehouse.zip manifest.json
```

The JSON summary includes `project`, `path`, `sha256` and counts for `files`, `routes` and `topics`. The example produces five files and five topics. Inspect `topics[].forwards` to see `stock.reserve` before `audit.orders` and `topics[].upstream` to find both inputs. Routes list the method, path, operation ID, authentication and any published topic.

For CI, keep the full archive digest from the producing job in a trusted channel. Set `EXPECTED_SHA256` from that channel in the consuming job, then run

```sh
hatch bundle verify warehouse.zip --sha256 "$EXPECTED_SHA256" --json
```

An empty or mismatched pin fails. Verification runs without a checkout and extracts nothing. It checks the ZIP layout, recomputes payload hashes, rebuilds the inventory and client collection, and checks HTTP-to-event links. A digest stored beside a replaceable ZIP only detects accidental changes. Use a digest from a trusted source to identify the expected artifact.

## Inside the archive

| File | Contents |
| --- | --- |
| `manifest.json` | Format `hatch.bundle.v1`, project, module, transport, HTTP routes, event topics and the byte count and SHA-256 of every other file |
| `hatch.yaml` | Normalized recipe with runtime choices and custom secret names. YAML comments are removed. |
| `asyncapi.json` | AsyncAPI 3 channels, messages and operations |
| `openapi.json` | Checked OpenAPI definition with local references internalized |
| `hatch.postman_collection.json` | Postman v2.1 requests for the documented HTTP operations |

Services without HTTP omit the last two files. The archive excludes source files, application state, logs and `.env`. Generated credentials stay local, including the operator read and replay tokens. Review what you wrote into public contract fields, schema examples and recipe settings before sharing. They travel with the contract.

The recipe can generate another service with fresh credentials. For the example above, after verifying the ZIP in the parent directory, use

```sh
unzip -p warehouse.zip hatch.yaml > recipe.yaml
hatch init consumer --from recipe.yaml --skip-tidy
```

Use a fresh filename for the redirected output. Replay generates starter code from the recipe. Preserve hand-written source and manual contract edits in version control.

## Use the client collection

1. After verification, extract `hatch.postman_collection.json` and import it into Postman. OpenAPI clients can import `openapi.json` directly.
2. Check `base_url`. It uses the native loopback family and API port from the recipe. An IPv6 bind uses `http://[::1]:PORT`. Compose publishes to `127.0.0.1`. For containers, auto-assigned ports or local overrides, set it to the address shown by `hatch config` for the running service. Set `HATCH_API_TOKEN` privately in your Postman environment for protected HTTP requests. Dashboard credentials have a separate purpose.
3. Set `path_scope` to a fresh warehouse such as `sample-01`. Open `POST /warehouses/{scope}/commands/validate` to check the sample without submitting it. Review requests individually before sending writes.
4. For `POST /warehouses/{scope}/commands`, set `idempotency_key` to a new value for each distinct submission. Keep it unchanged when retrying the same body. Copy the returned operation ID into `path_id` to use `GET /operations/{id}`.

The collection uses documented JSON examples when available. Edit incomplete examples, resource IDs, required parameter placeholders and any custom authorization scheme before use. It contains no scripts. Importing the collection does not start a service.

## Reproducibility and bounds

With the same Hatch version and unchanged normalized inputs, repeated exports produce identical ZIP bytes. Use a new `.zip` filename in an existing directory on a filesystem that supports hard links. Hatch publishes the completed file without replacing an existing path. Verification accepts regular files only and expects the original archive layout. Repacking or adding files changes that layout.

The archive uses uncompressed entries. Limits are 16 MiB per archive, 4 MiB per file, 256 KiB for the recipe, 1,024 HTTP routes and 2,048 topics. When contract checks fail, run `hatch contracts`, review the affected files and regenerate only the stale indexes or event document before trying again.
