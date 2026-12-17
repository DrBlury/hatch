# Bring an existing HTTP client to Hatch

Use **Keep API routes** in Studio or Starter when your client already knows the methods, paths, parameters and response shapes. For a new webhook based on one JSON object, [use the fields of a POST](STUDIO.md#use-a-request-from-your-app).

**Decide what each route should do.** A preview lets you test a local client with synthetic replies. A queue route publishes a real event and returns HTTP 202 after acceptance. Neither mode calls the original service. Your application still owns permissions, database changes, calculations and business errors.

## Start with your own API

1. Save **OpenAPI JSON** in APIWeaver’s explorer. In a Hatch service you can also run `hatch api export > ../openapi.json`. Use a single combined JSON or YAML document. Inspect paths, names and enumerated choices for private data first.
2. Run `hatch api import openapi.json` in any folder. This displays an inventory and writes nothing. Check each method, required input, declared status and unavailable operation. Add `--json` to inspect the public rules.
3. Choose the IDs your client needs. Repeat `--operation` for more routes. A quoted method and path such as `--operation 'GET /v2/{tenant}/inventory'` also works. Omitting selectors requires every operation to be supported. Choose application operations explicitly when the export includes probes or explorer pages.
4. Run `hatch init my-api --openapi openapi.json --operation findInventory --dry-run` with your own operation ID. Remove `--dry-run` to create the module. Enter the new folder, run `go test ./...` and start `hatch dev`.

In **Use my request**, open the same document. Choose **Keep API routes** if a simple POST import is also available. Check the selected operations, expand **See public rules** and choose a success status or queue for each eligible write. Select **Use operations** with the displayed count. **Change selection** lets you adjust the same choices without opening the file again. Review the service and its deployment target before creating or downloading anything.

The new API uses a generated bearer credential. Give the original test client the local address from `hatch config` and the `HATCH_API_TOKEN` value from the new private `.env`. Keep credentials out of source, logs and the imported document. The original host, path prefix from `servers`, authentication system and authorization decisions do not transfer. A tenant path or header supplies data. It grants no permissions.

## Try a versioned client

From a Hatch checkout or extracted native archive use [the inventory contract](../tests/browser/testdata/versioned-inventory.yaml). It has a tenant path, a required `X-Site` header, repeated query values, optional nested fields and several response codes.

```sh
file=tests/browser/testdata/versioned-inventory.yaml
hatch api import "$file"
hatch init inventory-api --openapi "$file" \
  --reply recordInventory=201 --accept acceptScan=inventory.scans
cd inventory-api
hatch contracts
go test ./...
hatch dev
```

In a second terminal in the generated folder run these one at a time.

```sh
hatch request --operation findInventory -i
hatch request --operation recordInventory -i --data '{"sku":"AA-8","units":7}'
hatch request --operation acceptScan -i --data '{"sku":"AA-8","units":7}'
```

- **Find** sends synthetic values in their declared locations, including `X-Site`. A local preview returns HTTP 200, `X-Page` and a JSON object with the tenant.
- **Record** returns HTTP 201 and `Hatch-Contract: preview`. It writes no inventory. The original 202, 409 and default response contracts remain available to a real handler.
- **Scan** returns HTTP 202 and `Hatch-Event: published` after enqueue. The event carries `path`, `query`, `headers` and `body`. Each map contains just the declared parameters. Header spelling follows Go’s canonical form. The body follows the imported schema, including its extra-property policy. The generated JSON consumer logs delivery. Check processing separately.

The CLI sends real HTTP requests, including writes. Use a disposable service. `--data -` reads a replacement JSON body from standard input. The API explorer, your client and `--param` all accept your own values. For example, this uses a real tenant path, repeats a query list and omits the optional page limit.

```sh
hatch request --operation findInventory -i \
  --param path.tenant=berlin --param header.X-Site=BER-2 \
  --param query.tags=glass --param query.tags=green --omit query.limit
```

Only declared business parameters are accepted. Use `--omit body` for an optional request body. Keep private values out of command history. Hatch checks that the chosen values reach the requested operation. For example, an ID of `all` on `DELETE /lots/{id}` might otherwise invoke `DELETE /lots/all`.

The [Postman collection](BUNDLES.md) in `hatch bundle ../inventory.zip` includes synthetic parameters. Set a private `HATCH_API_TOKEN` variable in the client.

For the automated client test run `go test -count=1 -run '^TestImportedInventoryClient$' ./internal/commands` from the Hatch checkout. It starts a generated service and calls the original paths independently of Hatch’s example generator. It checks read, create, update and delete requests, missing headers, repeated values, invalid fields, an empty reply and actual queue acceptance.

## Implement a route

Find the operation in `internal/server/handler/apihandler/route_*_endpoint.go`. The generated callback receives `RouteInput` with typed maps, a decoded JSON `Body` and `BodyPresent` to distinguish an omitted body from an explicit null. Numeric JSON values use `json.Number`. Route validation runs before the callback. Return a `RouteReply` with a declared status, body and public headers. For example, inside `HandleFindInventory` the application can report a missing inventory with this return value.

```go
return RouteReply{
    Status: http.StatusNotFound,
    Body: map[string]any{
        "status": http.StatusNotFound,
        "title":  "Inventory not found",
    },
}, nil
```

Replace the entire `input.preview(...)` return with your use-case call and result. Use `r.Context()` for shared writes. Check access to the tenant and resource before returning their data. The runtime validates replies before sending them. An undeclared success status, missing required response header or incompatible body fails with HTTP 500. The default response can cover unlisted errors. Authentication, validation, size limits and infrastructure failures may still return the middleware’s own status and body. Test those paths with your client.

While a projection remains, local loopback previews use the lowest declared 2xx unless you chose `--reply ID=STATUS`. They fill matching top-level properties from path, query, business headers and JSON body, in that order. Unmatched required fields use synthetic values. A preview needs a local connection and a loopback host name or address. Forwarding headers, remote callers and shared or Kubernetes projects receive HTTP 501. Keep the local service away from reverse proxies. No preview performs an application write. Remove preview behavior before exposing any route and align its OpenAPI documentation with your implementation.

Run `hatch contracts` after changes. It compares parameters, request and response schemas, declared headers and route links with `hatch.yaml`. It cannot verify the meaning of your application code. Keep the original client’s tests in CI. A recipe replay regenerates the reviewed contract and generated behavior. Use version control for hand-written changes.

## Queue and deployment choices

- **Accept a message** with `--accept ID=TOPIC` only for POST, PUT or PATCH with a required, non-null JSON object and a declared 202. That reply must be empty or echo the same body schema, with no custom response headers. Hatch verifies the acknowledgment before publishing. A 202 says nothing about completion. Choose one of `--reply` and `--accept` for a given ID.
- **This computer** uses a disposable channel by default. A new service includes one JSON consumer per selected topic. Pending channel work disappears when the process exits.
- **Shared server and Kubernetes** use PostgreSQL. Writes require `Idempotency-Key`. A source that already requires this key needs one of these targets. Send a unique key for each write and retry with the same method, URL including query, content type, preconditions, declared request headers and body bytes. Using a committed key for a different valid write returns 409 while the entry is retained. This is a single-principal service. Scope the journal and authenticate callers before sharing it across tenants. See [Kubernetes](KUBERNETES.md) and [delivery destinations](DESTINATIONS.md).

To extend an existing Hatch API, run `hatch api import ../openapi.json --operation findInventory --dry-run` in its folder. Replace `--dry-run` with `--apply` after reviewing the diff. This requires a bearer-protected Hatch project. The edit checks route conflicts and refuses to replace modified support files it would need to update. With `--accept` an in-process channel gets a JSON consumer if missing. For an existing broker or database queue, arrange a matching consumer. Review `hatch events` and `hatch contracts` before starting.

### Give two teams the same submission

For shared or Kubernetes services, name the first consumer during `hatch init`. From a checkout or extracted archive, try the inventory contract with the stock team and a separate audit trail.

```sh
hatch init receiving --openapi tests/browser/testdata/versioned-inventory.yaml \
  --operation acceptScan --accept acceptScan=inventory.scans \
  --target shared --subscription stock
cd receiving
hatch add Audit --type json --consume inventory.scans --subscription audit
hatch contracts
hatch try inventory.scans --example
```

The isolated run shows `inventory.scans.pfsub.stock` and `inventory.scans.pfsub.audit`. Each has its own delivery identity, retries and dead letters when running against PostgreSQL. Implement the actual work in `handlers/receive1.go` and `handlers/audit.go`. The generated handlers log the field count. Use `hatch dev --deps` to start the service with a development database.

`--subscription` on `init` names one JSON consumer per distinct `--accept` topic. If you omit it, Hatch creates a plain consumer. Plain and named consumers cannot share an input. For different names by topic, start with `--template minimal --with-api --target shared`, add the named handlers, then use `hatch api import` with `--accept` and `--apply`. [Plan a cutover](WORKFLOWS.md#give-each-handler-its-own-copy) for existing traffic. Adding a name does not copy earlier deliveries.

For a complete example with a nested return request and both SQL handlers implemented, [run the returns lab](../examples/returns/README.md). It checks what survives when a client loses its first response.

## What carries over

| Area | Support | Review separately |
| --- | --- | --- |
| Source | OpenAPI 3.0 and 3.1 JSON or YAML with local references | External files and URLs, YAML aliases, reference cycles and overrides |
| Routes | GET, POST, PUT, PATCH, DELETE, whole-segment path parameters with Go identifier names and method overrides of inherited parameters | HEAD, OPTIONS, callbacks, webhooks, mixed path segments and infrastructure routes |
| Inputs | Scalar path and business headers, form query parameters, repeated query values, optional or required `application/json` bodies | Cookie and credential parameters, custom serialization, forms, multipart and multiple media types |
| Fields | Objects, lists, strings, numbers, integers, booleans, nullable values, explicit extra-property rules, inclusive limits, Hatch’s nonblank pattern and short public string enums | Arbitrary regular expressions, composition, read/write projections, custom formats, defaults and uniqueness rules |
| Formats | int32, int64, float, double, date, date-time, UUID, email, URI and URI reference | Extended calendars, nonstandard mail syntax and custom encodings |
| Headers | Public `X-` headers, `If-Match`, `If-None-Match`, `Prefer` and `Accept-Language` on requests. Replies can include public `X-` headers, `ETag`, `Location` and `Retry-After` | Credentials, cookies, forwarding and transport controls. Hatch manages correlation and replay headers. Implement conditional write semantics in your application. |
| Replies | Distinct 2xx, 4xx, 5xx and default responses with JSON, problem JSON or empty bodies | Redirects, ranges, links, automatic business decisions and original error handling |

The browser parses the source locally. Only reviewed rules enter the Studio plan. Source examples, server addresses, security definitions, defaults and extension payloads are excluded. Public names, paths, validation rules and enum values are retained. Check these before sharing an archive.

Send `int32` and `int64` as signed decimal integers without a decimal point or exponent. The generated handler keeps the exact digits of 64-bit identifiers. Clients that use JavaScript numbers may round large values before sending them. Use a client with exact integer support for those IDs.

Operation IDs start with a letter and may use ASCII letters, digits, underscores, dots or hyphens. Hatch keeps each ID on the wire and uses a Go name for its handler. Avoid colliding names, reserved handler names and identifiers longer than 100 characters. Missing IDs are derived from the method and path.

Use at most 512 KiB per source, 100 operations in the inventory, 2 MiB of expanded operation rules and 32 imported operations per service. Allow 24 parameters and 16 responses per operation. Schemas allow eight levels, 256 nodes per operation and 64 fields per object. Synthetic examples are bounded to 56 KiB per value and URLs to 8192 bytes. Keep Studio requests under 96 KiB and saved recipes under 256 KiB. Reduce the selection or split the service when a limit is reached.
