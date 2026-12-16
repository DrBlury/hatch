# Hand off a service contract

Shared and Kubernetes services export the application contract with required `Idempotency-Key` headers on participating writes. A replayed recipe can regenerate deployment files. Review them independently. A contract ZIP cannot convey cluster Secrets, custom Helm edits or production data. See [deployment preparation](KUBERNETES.md#install-the-chart).

Run `hatch bundle` inside a generated service. It applies the offline checks from `hatch contracts`, including handler wiring, event drift and HTTP publishers. It packages the current checked OpenAPI resources, including local edits. No service process, environment file, Go build, broker, Docker daemon or network connection is needed.

**Downloaded a project from Hatch Starter?** Extract the project and open `hatch.yaml` in Studio to edit the plan. To make a contract ZIP, run `hatch bundle` from the extracted folder or choose **Contract ZIP** in Studio. Keep your project ZIP for the source code.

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

## Compare two releases

A ZIP can pass every integrity check and still describe an API that rejects an existing client. Use the deployed release as the **baseline** and the proposed version as the **candidate**. The comparison reads both verified contracts without installing or starting either service.

Try the [parcel service](PROTOBUF.md) in an empty directory. This change lowers the label limit from eight to two.

```sh
hatch bundle released.zip --from example:parcel-scans
hatch examples parcel-scans | sed 's/labels:array:max=8/labels:array:max=2/' > proposed.yaml
hatch bundle proposed.zip --from proposed.yaml
hatch bundle compare released.zip proposed.zip
hatch bundle compare released.zip proposed.zip --html > review.html
```

Open `review.html` locally or print it. Expect **three risks** with code `limit.maxItems`. The OpenAPI schema and the `scans.drop` and `scans.pickup` event payloads all use this field. The fourth finding records a recipe change. To see the impact, send the same authenticated `POST /scans/drop` request with three labels to both running services. The original accepts it with `202`. The candidate rejects it with `400`. A response of `202` means the request was accepted for processing.

[![Comparing two parcel service bundles in Studio](../assets/studio-comparison.png)](STUDIO.md#review-a-contract-change)

### Stop a change in CI

Use the same Hatch version in both jobs. Obtain each expected digest from its trusted producer. The following command intentionally exits nonzero for the parcel change above.

```sh
hatch bundle compare released.zip proposed.zip \
  --base-sha256 "$RELEASE_SHA256" \
  --candidate-sha256 "$PROPOSED_SHA256" \
  --json --check > review.json
```

- A valid comparison writes its report before `--check` returns. Keep that file as a job artifact even when the check fails. For human review, use `--html` in place of `--json`. Without `--check` a valid comparison always succeeds.
- Invalid input or a wrong digest fails before any report. Check the process status and require a complete report. Shell redirection can still create an empty file.
- `needs_review` is true when the report has any `risk` or `review` findings. `added` and `info` alone pass. `identical` means both ZIPs have the same digest.
- The counts include every finding. The report lists up to 256, highest priority first. `omitted` counts the rest. Review the original definitions for the full diff.

| Level | Examples |
| --- | --- |
| At risk | Removed route, response, channel or forwarding destination. New required field or parameter. Tighter bound, changed credentials policy, wire format or message transport. |
| Review | Changed schema reference, runtime settings, source list, forwarding order, new field on an existing model or a rule the checker cannot interpret. |
| Added | New HTTP operation, event channel or shared schema. |
| Note | Changed description, example or recipe. |

The checker compares declarations, including local OpenAPI edits. It compares shared definitions once and leaves references unexpanded. It flags unfamiliar rules and nested schema edits beyond its traversal limit for inspection. It does not evaluate arbitrary Protobuf wire compatibility, generated client behavior, broker permissions, data migrations or business logic. Run client and service tests before a release. Review contract identifiers and numeric limits before sharing reports. They can identify your systems.

## Inside the archive

| File | Contents |
| --- | --- |
| `manifest.json` | Format `hatch.bundle.v1`, project, module, transport, HTTP routes, event topics and the byte count and SHA-256 of every other file |
| `hatch.yaml` | Normalized recipe with runtime choices and custom secret names. YAML comments are removed. |
| `asyncapi.json` | AsyncAPI 3 channels, messages and operations |
| `contracts/shipping/v1/parcel.proto` | Included only when a handler uses the [built-in ParcelScan type](PROTOBUF.md) |
| `openapi.json` | Checked OpenAPI definition with local references internalized |
| `hatch.postman_collection.json` | Postman v2.1 requests for the documented HTTP operations |

Services without HTTP omit the last two files. The ParcelScan schema comes from the generator. Hatch checks that the local schema and Go binding still match it before exporting. Other Protobuf schemas stay in their own repositories. The archive excludes Go code, application state, logs and `.env`. Generated credentials stay local, including the operator read and replay tokens. Review what you wrote into public contract fields, schema examples and recipe settings before sharing. They travel with the contract.

## Use a bundle without extracting it

In the same directory as `warehouse.zip`, inspect the published interfaces and compare them with a fresh render. These commands do not execute the service, start containers or write a checkout.

```sh
hatch api routes --from warehouse.zip
hatch api export --from warehouse.zip > warehouse-openapi.json
hatch events --from warehouse.zip
hatch contracts --from warehouse.zip --json
hatch init consumer --from warehouse.zip --dry-run
```

| Check | What a passing result means |
| --- | --- |
| `hatch bundle verify` | The archive passes the layout, payload and inventory checks. An optional digest also matches the entire file. |
| `hatch contracts --from warehouse.zip` | The bundled recipe regenerates the same OpenAPI and AsyncAPI bytes with this Hatch version. |
| `hatch api routes`, `hatch api export` and `hatch events` with `--from warehouse.zip` | These readers use the published contracts, including checked API edits made after generation. |
| `hatch init consumer --from warehouse.zip --dry-run` | The recipe renders with the requested new name and overrides. The command warns if a pristine render differs from a published contract. |

All five readers accept `--sha256 "$EXPECTED_SHA256"` for ZIP inputs. Use it on **each** command that reads from a location others can change. Hatch checks the same bytes it uses. An earlier check of a filename cannot protect a later read of a replacement file.

To create the copy, run `hatch init consumer --from warehouse.zip --sha256 "$EXPECTED_SHA256"` with the digest you received. Use `--skip-tidy` if the dependencies should be resolved later. You can also use [Open recipe or ZIP in Studio](STUDIO.md#open-a-shared-service) to rename the service, change the stack and inspect every handler before creating it.

Replay uses the recipe and this version of the templates. It generates independent local credentials. It does not import a teammate’s source edits, database, private keys or manual contract changes. Use Git to preserve those changes to code and contracts. A successful comparison does not establish that the business logic or a running deployment is identical.

## Build in CI from a recipe

A producer with only a reviewed YAML file can render the contracts in memory. From the Hatch checkout, try

```sh
hatch bundle fulfillment.zip --from example:fulfillment --json
hatch contracts --from fulfillment.zip
hatch api routes shipments.in --from fulfillment.zip
hatch events --from fulfillment.zip --json > fulfillment-asyncapi.json
```

This creates a fresh design. Choose a name from `hatch examples` with `--from example:NAME` or give `--from` a regular YAML file up to 256 KiB. Hatch reads it once. Use `hatch bundle` inside the actual service when you need to include its edited API descriptions or check its Go registrations. Keep the Hatch version fixed across jobs and publish the archive hash through a trusted channel. Review the first-party examples and settings in a recipe before distributing the resulting file.

## Use the client collection

1. After verification, extract `hatch.postman_collection.json` and import it into Postman. OpenAPI clients can import `openapi.json` directly.
2. Check `base_url`. It uses the native loopback family and API port from the recipe. An IPv6 bind uses `http://[::1]:PORT`. Compose publishes to `127.0.0.1`. For containers, auto-assigned ports or local overrides, set it to the address shown by `hatch config` for the running service. Set `HATCH_API_TOKEN` privately in your Postman environment for protected HTTP requests. Dashboard credentials have a separate purpose.
3. Set `path_scope` to a fresh warehouse such as `sample-01`. Open `POST /warehouses/{scope}/commands/validate` to check the sample without submitting it. Review requests individually before sending writes.
4. For `POST /warehouses/{scope}/commands`, set `idempotency_key` to a new value for each distinct submission. Keep it unchanged when retrying the same body. Copy the returned operation ID into `path_id` to use `GET /operations/{id}`.

For shared and Kubernetes services the collection assigns a separate `idempotency_key_<operation>` variable to each transactional write. Creating, updating and deleting an item each need their own key. Replace each sample value before sending a new logical write, even on the same route. A retry must reuse the key, body, path and preconditions. For example, retain the original `If-Match` on a retried update. The command journal continues to use `idempotency_key` within the command scope.

The collection uses documented JSON examples when available. Edit incomplete examples, resource IDs, required parameter placeholders and any custom authorization scheme before use. It contains no scripts. Importing the collection does not start a service.

## Reproducibility and bounds

With the same Hatch version and unchanged normalized inputs, repeated exports produce identical ZIP bytes. Use a new `.zip` filename in an existing directory on a filesystem that supports hard links. Hatch publishes the completed file without replacing an existing path. Verification accepts regular files only and expects the original archive layout. Repacking or adding files changes that layout.

The archive uses uncompressed entries. Limits are 16 MiB per archive, 4 MiB per file, 256 KiB for the recipe, 1,024 HTTP routes and 2,048 topics. When contract checks fail, run `hatch contracts`, review the affected files and regenerate only the stale indexes or event document before trying again.
