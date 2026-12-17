# Build a service in Hatch Studio

## Choose what survives a restart

In the current local Studio, select **Where will the service run?** after describing your data. Use **This computer** for a disposable queue. Keeping records in SQLite preserves records only. Use **Shared server** when two processes must share the same unfinished work. **Kubernetes** also generates a Helm chart. The latter two choices use PostgreSQL for application writes and messages, add a protected API when HTTP is selected, and require Docker for the local Compose database. Start them with `hatch dev --deps`.

- **How often does work arrive?** Keep three workers for a first deployment. Choose bursts or long quiet periods only with KEDA, a read-only database login and enough capacity. Expand **Database capacity** to estimate peak and rollout connections. Enter the PostgreSQL connections left for your running and surge pods. The builder suggests a Helm override if needed, or explains when your budget is too small. The number stays in the page and the recipe stays unchanged. Run `hatch cluster --budget 64` in the generated folder to [repeat the estimate](KUBERNETES.md#sizing-and-shutdown). Scale-to-zero adds cold-start latency.
- **Do you need a worker at all?** In the full builder, removing the last consumer from a minimal or catalog service clears worker scaling when there are no example handlers. The API can run by itself. Any messages it publishes stay queued until some service consumes them. With neither an API nor a consumer, add a handler before deploying.
- **Who handles the forwarded messages?** Type an output topic first. This service can handle it, leave it queued for another consumer on the same PostgreSQL queue, or POST one JSON object per message to an HTTPS API. Confirm the recipient saves `Idempotency-Key` with its changes. Review every field. The generated default sends the full object. Enter credentials later in your private worker environment. For different payloads, keys or failure policies by recipient, use [named HTTPS destinations](DESTINATIONS.md).
- **Let operators retry failed messages** creates a separate replay role. Keep read-only access for ordinary diagnostics. Attempts can repeat external work. Investigate before replaying.
- **Can the same message keep crashing workers?** Open **Timers and crash recovery**. Keep tracking on. Choose a hold threshold only if operators can [review and release a hold](QUEUES.md#when-a-worker-keeps-disappearing). With read-only access the builder leaves automatic holds off.
- **Wait for multiple replies or a deadline?** Enable timers and joins on a shared target to add the durable clock and Go API. Define the actual schedule or decision in a handler. Under the full builder, use **Independent copy** for handlers that each need the same publication. [See the complete example](WORKFLOWS.md).
- **Review service** shows which parts share a transaction and what still needs to be configured. In a Kubernetes project run `hatch cluster` to list the required keys without exposing values. See [the deployment guide](KUBERNETES.md) for private setup, sizing, rollout and verification.

The [v1.0.0 release](https://github.com/DrBlury/hatch/releases/tag/v1.0.0) includes a standalone `hatch-start.html`. The [hosted Starter](https://csr.sh/hatch) is built separately and can differ. Downloaded source and Helm templates never apply changes to a cluster.

[Hatch Starter](https://github.com/DrBlury/hatch/releases/download/v1.0.0/hatch-start.html) builds a downloadable project in your browser. [Try it without installing Hatch](#download-a-source-project). Use local Studio to design a Go service, inspect its files and share the recipe. In an existing project, Studio can also configure that checkout’s private environment.

```sh
go install github.com/drblury/hatch/cmd/hatch@v1.0.0
hatch studio
```

Run this from the directory where you want the new folder. Use **Hatch Studio** in the [terminal menu](CHARM_INTEGRATION.md) for the same workflow. Open the private link printed in the terminal if the browser stays closed. Keep that terminal running.

## Download a source project

[Follow one request](https://csr.sh/hatch/guide) from a client to its handler. In Starter, open **How to run** for the same walkthrough. In Studio, open **Guide**. It opens in a separate tab and leaves your draft in place. The online guide receives a fixed chapter link. The standalone release file `hatch-start.html` links to the online guide. If you have the separate developer kit, keep `start.html` and `first-request.html` together to use the guide offline.

1. Open `hatch-start.html` in a browser. Choose **Save and edit records**, give the service a name and leave the suggested `title` field in place. Or [use a request from your app](#use-a-request-from-your-app). Choose **Review service** and check the route and storage.
2. **Download ZIP** gives you a new folder containing Go source, tests, `go.mod`, `go.sum`, a GitHub Actions workflow and a README. Extract it and open the directory that contains `go.mod`. You need Go 1.26+ to run the service. Keeping records on disk requires CGO and a C compiler. Uncheck **Keep records after restart** in step two for an in-memory service.
3. Copy **Start the service** from the download window. It uses a specific version of Hatch that understands this project, even when your Go proxy has cached an earlier build. If you have a compatible CLI, **Use my installed Hatch** switches the commands to `hatch dev` and related shortcuts.

```sh
go run github.com/drblury/hatch/cmd/hatch@v1.0.0 dev
```

4. When you see **running**, press `o` to [edit your own request in the API explorer](CHARM_INTEGRATION.md#use-your-own-request). For a quick test in the terminal instead, press `t` to review a sample. Press `Enter` to send it once or `Esc` to cancel. A successful record creation returns HTTP 201. For a webhook expect HTTP 202. Use `f` to [follow a publication](CHARM_INTEGRATION.md#test-a-request), `Tab` for addresses and `q` to stop. If the shortcut is missing, expand **Use a second terminal instead** after download. If you disabled HTTP, the suggested `try` command runs in isolation.

For a shared or Kubernetes service the first command adds `--deps`. PostgreSQL keeps running after you press `q`. Open **Stop the local database** for the matching shutdown command. Docker retains your data volume. For Kubernetes, **Plan a Kubernetes deployment** lists the required credentials and connection budget offline. Use the generated `deploy/README.md` for the cluster steps.

Always extract into a fresh directory to protect local edits. File dates in a download are deterministic hints derived from the contents, so build tools can notice same-size changes. They do not indicate when the project was created. To compare two versions, use a diff or compare checksums.

If an installed CLI reports an unknown field in `hatch.yaml`, leave the file intact. Clear **Use my installed Hatch** and copy the Go command again. Use the same version for the test request and port setup.

The editor loads first. On a slow connection you can already choose fields and topics while the generator downloads. If you request a review early, wait for the preview or choose **Keep editing**. Your input stays in the current tab.

The generator runs in a local WebAssembly worker. It uses no remote API. The browser can generate a project from a saved copy of the page while offline. Go may need the network for modules and the CLI at startup. The generated project has a blank `.env.example`. The first `dev` run picks ports and creates private credentials on this machine.

**Starting another project?** In the download dialog open **Port already in use?** and copy the command into the new service folder. It works with Go alone or with Hatch installed. [Check available ports in Studio](#work-alongside-a-service-that-is-already-running) if you need to review individual changes.

**Already using a broker or database?** Choose **Save hatch.yaml for Studio**. Run `hatch studio` in a parent folder and open the YAML file. [Choose your infrastructure](#add-a-database-a-queue-and-a-cache-later), review and generate a new folder. A source project ZIP is meant to be extracted. Use its `hatch.yaml` for Studio, or a [contract bundle](BUNDLES.md) to share interfaces separately.

## Start with your own service

Use the three-step guide in an empty folder or inside an application you already maintain. Studio recognizes a regular `go.mod` in the current folder and shows where it will put the new module. It checks for the file without reading its contents. It does not scan your source tree, modify a parent `go.mod` or add the new module to a workspace. In a Hatch project, Studio opens [local settings](#configure-an-existing-checkout) first. Use **New project** to get to the guide.

![A new webhook service next to an existing Go module](../assets/studio-start.png)

1. **Start your own service.** Choose what needs to work first. Type a short name such as `Repair Desk`. The folder becomes `repair-desk/`. Check the destination under the name. Use a new name if the directory exists. A name such as `Log` keeps the folder `log/` and gets the import path `example.com/log-service` to avoid a standard library conflict.
2. **Choose fields** for HTTP data or **Choose topics** for a worker. Leave the suggested values in place for a first run. Open the extra settings only to change topics, the Go module path or dependency downloads.
3. **Review service.** Check the path, fields, handlers, storage and first command. You can go back without losing edits. **Create service** writes the new folder and a private `.env` with fresh keys. The guide asks Hatch to find available ports.

**Want to keep the suggested fields?** On the second step, choose **Review service** at the bottom. Using a keyboard, press Tab from the heading and Enter on **Skip to review**. Use Option-Tab if the browser skips buttons on a Mac. While editing a field, you can also press Ctrl+Enter or Command+Enter. Hatch still checks the fields before previewing. Creating the service or downloading the ZIP takes a separate action.

**Full builder** takes your current choices into the detailed editor. If you open it before naming a service, it begins with the minimal template. **Guided setup** restores the last guided choices. It asks before dropping changes made in the full builder.

### Save records with one input

Choose **Save and edit records**. Enter a name, such as `Notes`. Leave the path and `title` field alone and keep **Keep records after restart** checked for SQLite. You need Go 1.26+, CGO and a C compiler. Uncheck the box for a memory-only test. After creation, run `cd notes` and `hatch dev`. Open another terminal in the same project folder.

```sh
hatch request POST /notes -i --data '{"title":"Repair the press"}'
hatch request /notes
```

Look for `201 Created`, an ID and a revision. The list includes the record and its data. Updating a record with its quoted ETag protects you from overwriting a newer version. A stale conditional update returns `412`. [Collections and revision checks](GETTING_STARTED.md#work-with-stored-records) also work in your own client.

### Keep API routes from an existing service

Have a client that expects particular paths, headers or responses? Open one combined OpenAPI 3 JSON or YAML file under **Use my request**. Choose **Keep API routes** when a fixed POST is also available. The picker shows which methods it can import and why others are unavailable. Review path, query and header parameters, choose a success status for each local preview and expand **See public rules** to inspect body and response contracts. **Change selection** reopens the reviewed choices.

A preview returns synthetic data to a local loopback client and HTTP 501 elsewhere until you implement it. Choose a queue only when a compatible HTTP 202 means the service should really publish a message. The queue route includes declared business parameters and the JSON body in a single event. The new service uses its own bearer key. Check tenant permissions and bring over your business logic separately.

See [Import an API](API_IMPORT.md) for a versioned inventory client, a list of supported rules and a terminal workflow using `hatch api import`, `hatch init --openapi` and `hatch request --operation`.

### Use a request from your app

[Open the request editor](https://csr.sh/hatch#request) or choose **Use my request** on the first screen. You can drop a file on the start screen or the fields step. On the first screen you can even paste a test request in **Service name**. Hatch recognizes JSON objects, POST requests, literal cURL and OpenAPI YAML and opens the request editor. It keeps the original name while you review the fields. Closing the dialog leaves your draft in place. If you already picked records or a webhook, Hatch keeps your choice. Otherwise **What should this service do?** suggests **Receive a webhook** for background processing. Choose **Save and edit records** to store submissions and add read, update and delete routes. The preview shows the HTTP response for each option. Hatch suggests a name from a short route segment such as `repairs-intake` for `/v2/repairs`. With a JSON body alone it suggests `incoming-events` or `saved-records`. You can rename the service and change the route. To start from a specific name and goal, choose **Use my request** on the fields screen instead.

On an extracted copy of Starter, `start.html#request` opens the same empty editor. Only the exact fragment `#request` selects it. Keep request data out of links. Use **Open recipe or ZIP** in local Studio for a Hatch project.

- Paste **one sample JSON object** from a test, with no confidential data. Use a representative value for each field. A JSON whole number becomes an integer. A decimal becomes a number. The guide marks example fields required at first. Uncheck optional ones. Enter the POST path you want, for example `/v2/repairs`.
- Paste a **literal cURL POST** from a test. Strip credentials, custom headers and query parameters first. The importer takes the fixed path and the shape of one inline JSON body. It does not execute the command, expand variables, open referenced files or connect to its host. For example, `curl https://example.org/v2/repairs --json '{"machine":"Press 7","urgent":false}'` gives you `/v2/repairs`, a text field and a checkbox. If a command uses shell features, paste the JSON body instead.
- Open an **OpenAPI 3 file** in JSON or YAML. To start from fields only, select one fixed POST path with an `application/json` request body. Studio brings across the path, field names, supported types, required flags and supported bounds. Unavailable operations have an explanation. You can paste an example body instead.

- Open or drop **one HTTP request** in a `.http` or `.rest` file. A fixed path or a full HTTP address works. Put a blank line before the inline JSON body. When you select a file, Hatch reviews it immediately. With pasted text, choose **Review fields**.

```http
POST /v2/repairs HTTP/1.1
Content-Type: application/json

{"machine":"Press 7","urgent":false}
```

**Finding the request.** Under **Where do I find a request?**, select [See what to paste](https://csr.sh/hatch/guide#paste). Run the app with test data. In your browser’s developer tools, open **Network** and submit a test form. Pick the POST and copy its JSON payload, or use **Copy as cURL** to keep the route. Remove query parameters, credentials, cookies and custom headers. Browser headers such as `Cache-Control`, `Priority` and `Connection` are discarded. The host, headers and sample values are never used as project settings. Check the path for private identifiers. For form-encoded data, design a JSON object and adapt the caller before trying the new service.

#### Bring a request from APIWeaver

- **Keep the rules.** In your service’s API explorer, open **OpenAPI JSON** in the header. Save that file. In [Use my request](https://csr.sh/hatch#request), open it and [keep API routes](#keep-api-routes-from-an-existing-service) or select a POST for a new service. This can preserve limits and optional fields that one request can’t show. Review the proposed response before switching a client.
- **Keep a single request.** Pick a POST with a fixed path and a JSON object. Use synthetic values and remove identifying information. Open **Copy a client example**, choose **curl**, then select **Include request data** for one export. Use **Copy curl** and paste the text, or drop the saved `request.sh` on Hatch. The default template contains `<JSON_BODY>`. It has no field names to import.
- **Working from the source?** A generated `api/api.yml` points to other files. In the service folder, run `hatch api export` and paste its JSON output. For another split OpenAPI project, use a combined document from your service or paste one test POST. Hatch never fetches other files from a pasted reference.

The request importer reads text only. It ignores APIWeaver’s trailing bearer placeholder for `$API_TOKEN` or `$HATCH_API_TOKEN`. Keep real credentials out of the input. For a client with business headers, query parameters or dynamic paths, open a combined OpenAPI file and choose **Keep API routes**. To start with fields alone, copy just the JSON body.

![Field review for a POST operation from an existing OpenAPI file](../assets/studio-request.png)

Choose **Use these fields**. Review the types and bounds and add or remove fields. **Undo** restores your previous list and path. In **Topics · HTTP limit · Go settings**, optionally enter a message topic and destinations such as `audit.write, schedule.check`. Each destination receives its own copy.

**Check the imported requests.** On **Review your service**, Hatch automatically checks the one or two example bodies you supplied against the current fields and HTTP size limit. If **Example 2 conflicts with a rule** appears, choose **Edit rule**. Hatch opens the field and selects the numeric limit when there is one. Enter the correct limit and review again. A conflict is a warning. A request you intend to reject can still help you design the service.

The examples stay in this tab. Choose **Forget example** or **Forget examples** to clear them while keeping the fields. Undoing or replacing an import also drops the earlier examples. An OpenAPI file supplies rules instead of test bodies.

**Try your input.** On **Review your service**, open **Check a JSON body**. Edit the synthetic body or paste one test record. **Check JSON** explains missing and extra fields, types and bounds. **Go to field** selects a value without reformatting the rest of the text. If a field is missing, the cursor moves just inside the closing brace. **Restore sample** puts back the generated values. The test stays in the browser. Downloading, creating a service or sending a sample from the console uses the reviewed configuration, with fresh synthetic values.

A large synthetic POST can exceed a terminal’s paste limit. In that case the copyable command uses `--sample` to rebuild the body from `hatch.yaml`. The console still shows the entire body before submission. Run the command from the matching service folder.

The checker accepts one JSON object up to 512 KiB. It checks the reviewed fields, including nested values and list items, and the configured byte limit. An object without named fields stays open. For an HTTP worker the check covers the JSON object and size. Test authentication, handler behavior and large requests against a running service.

**Match your client.** The review shows the response the new service will send. For example, an OpenAPI operation that returns HTTP 200 with a price can supply the request for a webhook. The webhook returns HTTP 202 after publishing. Keep the calculator in place for clients that need a price. Add the generated handler’s business logic under `internal/usecase`.

**Match the input rules.** Compare a known good input with one your app rejects before and after a review. A sample cannot describe all constraints. For an order such as `{"id":"A-1042"}`, keep **Required** checked and open **Add limits** under the text field. Check **Reject empty or whitespace-only text** to reject `" "` as well as `""`. Surrounding whitespace in other values stays intact. For a service-wide body cap, expand **HTTP limit** and enter `16` for 16 KiB. It maps to `body-limit=16384`. A larger body returns HTTP 413, which some existing clients may handle differently from HTTP 400. The full builder and `hatch setup` use bytes.

**Review the scope.** Studio reads the source in this tab. The reviewed shape and chosen path enter the plan. Example values, unrelated operations and the source file stay out of the service and its recipe. Keep private values out of the samples. Hatch generates new routes and handlers. Review application behavior, formats, headers, authentication, responses and compatibility independently before connecting live traffic.

<details>
<summary>Supported shapes and limits for Use these fields</summary>

- A JSON object or a literal HTTP or cURL POST with an optional second JSON body, or one OpenAPI 3 document in JSON or YAML. The total input limit is 512 KiB. Choose from up to 100 POST operations. Use a top-level `openapi:` key in YAML. YAML aliases and external references are unsupported. Local JSON pointers such as `#/components/schemas/Repair` work.
- Start field names with a letter. Use letters, digits and underscores. Use strings for long identifiers. Put credentials in the service environment. A name check alone cannot detect sensitive data.
- Use text, integers, decimal numbers, booleans, objects, lists of text and lists of objects. Name 1–32 fields per object, up to 64 fields across five levels. The service rejects extra keys on objects with named fields. Check this difference if your existing API allows additional properties. Use representative values for `null`. For empty lists, confirm text items or supply another example containing an item.
- Supported bounds include inclusive numeric limits, string lengths and list sizes. Studio recognizes Hatch’s fixed `:nonblank` pattern and string enums with 1–32 distinct short choices. Choices become part of the service and its examples. Check **Review** for notes about formats and extra keys. Review other patterns, header requirements, response bodies and authentication separately. Composed schemas and unsupported field rules can make a POST unavailable.

</details>

### When the preview disagrees with your app

A sample can show the type of a field. It cannot tell Hatch the smallest order you accept. Before downloading, try one body your app accepts and another it rejects. Use test data without credentials.

1. Open **Check a JSON body** on the review screen. Paste just the body from the request you want to test, then choose **Check JSON**.
2. Suppose your app refuses a quantity of zero, but the preview accepts it. Choose **My app rejects this**. Pick `items[].quantity` or the field in your request and choose **Edit rule**. Hatch opens that field, even when it is nested inside a list.
3. Enter `1` under **Minimum value** if that is the actual rule. Choose **Review and retest**. Hatch checks the same body again. Look at the reason for the rejection. Try a quantity of one as well.
4. If Hatch rejects a body your app accepts, use **My app accepts this**. For a required field, review the **Required** check box. For a limit, review the highlighted bound. Choose **Maximum request size** for a limit on the complete body.

**Finish comparison** restores a generated sample. **Forget test** drops the pending check while you edit the service. Typing a different body starts a fresh check. The test stays in this tab. The rules you enter become part of the service.

A successful manual check can still conflict with one of your imported requests. Look below the verdict for a link to the conflicting rule. For example, suppose a quote API accepts quantities up to 10,000. Import one order for two units and a second for 10,000. Check a third order for 10,001 units. If you enter `9999` as the maximum, the third order fails as expected, but so does the second. Follow the link and change the limit to `10000`. **Review and retest** checks all three without another paste.

<p>
  <img src="../assets/studio-conflict.png" width="270" alt="The second example conflicts with a quantity limit of 9999">
  <img src="../assets/studio-retest.png" width="270" alt="The test for 10001 is rejected and the warning for the second example remains in view">
</p>

[Keep your own requests as Go tests](CLIENT_REQUESTS.md) to catch changes to the accepted JSON and the body limit in CI. The optional test runs in the extracted service before you set up credentials or start the server.

A matching preview only covers the supported JSON checks. Confirm the status code, response body, authentication and side effects with a running service. [See how the shipping rules work](#match-a-client-without-an-openapi-file).

### Save data from a form

Suppose an estimate form can submit a plan with or without extra work. Keep the existing calculation in the app. Use a new service to save each selection.

1. Enter `Estimate Plans` and choose **Use my request** on the first screen. Paste the test object your form sends when nobody has selected an extra.

```json
{"service":"service-2","scope":"release","start":"new","ai":true,"integrations":0,"extras":[]}
```

2. Choose **Review fields**. An empty list gives no information about its items. If it holds strings, choose **Use a list of text**. To let Hatch infer the type, choose **Add a second example**, paste a second body for the same operation and select **Review fields** again.

```json
{"service":"service-2","scope":"release","start":"new","ai":true,"integrations":0,"extras":["accounts","queue"]}
```

3. Choose **Save and edit records** under **What should this service do?** Check for HTTP 201 and a list of text named `extras`. Choose **Use these fields**. For five or more imported fields, open just the row you want to edit. Leave the suggested collection path and storage in place.
4. Choose **Review service → Check a JSON body**. Paste and check each object. An empty list is valid. Deleting `extras` entirely fails because both examples included it. If callers can omit it, go **Back**, open `extras` and clear **Required**.
5. Download or create the project. Run `hatch dev` in the new folder. From that folder in a second terminal, save one plan and read it back.

```sh
hatch request POST /estimate-plans -i --data '{"service":"service-2","scope":"release","start":"new","ai":true,"integrations":0,"extras":[]}'
hatch request /estimate-plans
```

![A six-field record import with the collection path and SQLite storage defaults](../assets/record-fields.png)

Look for HTTP 201 and a record with the submitted values under `data`. With **Keep records after restart** enabled, restart the service and run the second command again. The record should still be there.

**How examples combine.** Start with a JSON object or a literal HTTP or cURL POST. The second sample must be a JSON body for the same operation. The path comes from the first request. A field missing from a request or list item starts as optional. Whole numbers and decimal numbers widen to a decimal when both occur. Incompatible values need review. A field with `null` is different from an omitted field. Use the actual wire format your client can send. Open **Add limits** to set allowed values and maximum counts by hand or supply an explicit schema.

### Add a database, a queue and a cache later

Start with the form above. Keep SQLite if you just want to try your client. For a local test with separate services, install [Hatch](https://github.com/DrBlury/hatch/tree/v1.0.0#quick-start) and Docker Compose v2.

1. On the review screen in Starter, choose **Save hatch.yaml for Studio**. Run `hatch studio` in a folder where `estimate-plans/` does not exist. Choose **Open recipe or ZIP**, select the file, then choose **Check service → Use recipe → Continue**. If you started in local Studio, **Full builder** takes your draft straight to the stack.
2. In **Stack**, set **Message transport** to **RabbitMQ**, **Application storage** to **PostgreSQL** and **Key-value store** to **Redis**. Enable **Key-value API** if you want to test expiring keys. Leave **Dashboard access** on **Read only**.
3. In **Routes**, check for `estimate-plans.changed`. In **Settings**, keep automatic ports and bearer authentication. If your application needs a separate key, enter `SESSION_KEY` under **Additional secret names**. Hatch writes fresh values into the new service’s `.env`. Your application decides how to use the extra key.
4. Choose **Review → Create service**. Run the following in a terminal in the folder where you started Studio.

```sh
cd estimate-plans
hatch dev --deps
```

5. When the console says **running**, press `t`. Check for `POST /estimate-plans`. Press `Enter` once and look for HTTP 201. Press `f` to check delivery of `estimate-plans.changed`. In a second terminal in the service folder, run `hatch request /estimate-plans` to read the saved data. When finished, return to the logs with `Esc`, press `q` and run `hatch down`.

This creates a separate local project. Existing databases, records and application code stay where they are. Redis holds only keys written to the key-value API. Adding it does not cache requests to the collection.

### Review a nested request

Open the [shipping contract](../tests/browser/testdata/shipping.yaml) using **Use my request → Open file**. The client sends a service level, an address and one or more line items. The generated intake accepts shipments for background processing. Keep the existing HTTP 201 booking handler for callers that need a tracking number.

![Review the allowed shipping methods and the fields inside each line item](../assets/shipping-import.png)

1. Review the three allowed values for `service` and choose **Use these fields**. Unlike an example value, a list of allowed choices is part of the contract and will be included in the project.
2. Keep `shipments-intake` and `/v1/shipments`. Under `items`, expand **3 nested fields**. `sku` and `quantity` are required. `fragile` can be absent. You can change required flags and limits here. Reopen the original file to change the structure or the list of choices.
3. In the topic settings, enter `packing.new, shipping.audit` under **Forward a copy to**. Choose **Review service → Check a JSON body**. Paste this request.

```json
{
  "service": "priority",
  "destination": { "postalCode": "50667", "city": "Köln" },
  "items": [
    { "sku": "BIN-18", "quantity": 2, "fragile": true },
    { "sku": "LBL-76", "quantity": 1 }
  ]
}
```

4. Change the second quantity to `0`. **Check JSON** identifies `items[1].quantity`. Choose **Go to item 2** to select the incorrect number. Type `1` and check again. The generated project uses synthetic values in its own examples.
5. Download and run the project. Press `o` to open the **API explorer**. Check the service name and paste the value of `HATCH_API_TOKEN` from the local `.env` into **Bearer token**. Edit the shipping method, address and SKU directly. Select **Add item** for a second line. Uncheck **Include** to omit `fragile` on that line. Send once and check for HTTP 202. Choose **Open Live flow**. [Unlock the selected request](TRACE.md#follow-from-the-browser) with the separate read key. Check the input and both destinations for `processed` events.

You can also paste the JSON above on the first screen. Hatch learns field types from the items and marks `fragile` optional because only the first item has it. A sample alone cannot establish that `quantity` must be positive, which service levels are allowed or how many items the handler accepts. Supply those rules in an OpenAPI file to retain them.


### Match a client without an OpenAPI file

Start from one request a real client sends. In **Use my request**, paste your own test POST or try this one. Hatch reads it locally. Remove credentials, query strings and identifying data first.

```http
POST /v1/shipments HTTP/1.1
Host: shipping.invalid
Content-Type: application/json

{"service":"priority","destination":{"postalCode":"50667","city":"Köln"},"items":[{"sku":"BIN-18","quantity":2,"fragile":true},{"sku":"LBL-76","quantity":1}]}
```

1. Choose **Review fields → Use these fields**. Leave **Receive a webhook** selected. Check the path `/v1/shipments`. The two line items tell Hatch that `fragile` can be absent.
2. Open **Add limits** under `service`. Enter `ground, priority, overnight` in **Allowed values**. Commas separate choices. The first is used in the test request. Leave the field blank for free text. These choices appear in the shared schema. Keep sensitive data out.
3. For each row below, open the relevant nested fields and choose **Add limits**. Enter the minimum and maximum. The values come from the shipping service’s rules. A sample alone cannot supply them.

| Field | Minimum | Maximum |
| --- | ---: | ---: |
| `destination.postalCode` | 4 | 10 |
| `destination.city` | 1 | 80 |
| `items` | 1 | 12 |
| `items[].sku` | 1 | 24 |
| `items[].quantity` | 1 | 999 |

4. Under **Topics · HTTP limit · Go module**, enter `packing.new, shipping.audit` in **Forward a copy to**. Keep the suggested input topic. Choose **Review service → Check a JSON body**. Paste just the JSON portion of the request. Change `priority` to `courier` and check again. Correct it and try a quantity of `0` in the second item. Both changes should be rejected.
5. The generated intake accepts a valid request with HTTP 202 and routes the message to two destinations. The booking API returns HTTP 201 with a tracking number. Keep the booking call for clients that depend on that response.

![Allowed values for service, with the three delivery methods entered by hand](../assets/text-choices.png)

### Connect multiple topics

Choose **Process messages**. Put the topics your handler should receive in **Listen to**. Each input triggers independent work. Add the destinations that should each receive a copy in **Forward a copy to**. A destination cannot also be an input. Use up to 31 outputs.

![Two sensor inputs with separate history and maintenance destinations](../assets/studio-topics.png)

**Let other apps send JSON over HTTP** adds one bearer-protected POST route per input, up to 32. For `sensors.east, sensors.west`, either of these requests will start work after `hatch dev`.

```sh
hatch request POST /events/sensors.east -i --data '{"reading":3.2}'
hatch request POST /events/sensors.west -i --data '{"reading":4.8}'
```

Each path accepts an arbitrary JSON object. The sender cannot use these routes to choose a different topic. For a fixed schema, choose **Receive a webhook** or configure shared schemas in the full builder.

Turn the HTTP switch off for an isolated worker with up to 64 inputs. Try `hatch try sensors.east --data '{"reading":3.2}'`. That command starts a separate process, so its messages do not appear in the running dashboard. To receive messages from an existing broker, configure a shared transport in **Full builder** and check the connection settings before running the service.

### Run and connect

The last screen shows the exact command to start in the parent directory. Send a sample in the same terminal with `t` and `Enter`, or expand the second-terminal instructions for the CLI command. Each submission can change data. For a worker without HTTP, Studio puts the isolated test first. If you deferred Go downloads, the first block includes `go mod tidy`.

1. For a webhook, check for `202 Accepted` and an `X-Request-ID`. Acceptance precedes background processing. Follow the request to check its outcome.
2. Choose **Open Live flow** in the API explorer’s response or open **Live flow** from Studio. Verify the service name. In the new service’s private `.env`, copy just the value after `PROTOFLOW_OPERATIONS_READ_TOKEN=`. Paste it into the dashboard and unlock it. The explorer selects the original request for you. From Studio, click a recent request to see the individual topics. Payloads stay out of the timeline.
3. Open **API explorer** and use `HATCH_API_TOKEN` from the same file for protected routes. The field editor starts with synthetic values. Send a request, then open **Copy a client example**. Choose Go, curl, Node.js or Python to save a caller for an existing app. Request data requires an explicit choice on each export. Review the file, supply its bearer credential through the environment and run it outside the generated module. A write sends another request.
4. Replace the logging handlers with your business logic in `internal/usecase`. Check `hatch contracts` and `go test ./...` in the generated module. In an enclosing Go workspace set `GOWORK=off` for a standalone test, or register the module yourself.

The links use the assigned local ports. If shell overrides change them, run `hatch config`. **Run and test this service** also appears in local settings when you reopen Studio from the generated project. [The browser test](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/onboarding.js) creates a service beside [a separate Go client](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/testdata/caller.go). [The running-service check](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/studio.js) sends requests from both programs and opens the delivery timeline.

## Browse the included recipes

Choose **Browse examples** on the first screen or in **Service**. Search by use case, name or technology, for instance `SQLite proto`. Press `Enter` to review the first result or use the arrow keys to reach another recipe. **Back** returns to the filtered list. **Use recipe** loads the service into your draft. **Undo import** restores the previous draft.

[![Searchable Hatch example library with Protobuf parcel scans, parcel dispatch, warehouse reservations, reconciliation and canary releases](../assets/studio-examples.png)](PROTOBUF.md)

Try **Protobuf parcel scans** for a [typed, two-input service](PROTOBUF.md) or **Parcel dispatch** for the warehouse example below. The same recipes are available from the terminal with `hatch examples`. You can review a local recipe before downloading dependencies.

## Follow a parcel from two storefronts

To run the example immediately, open [parcel-desk.yaml](../examples/parcel-desk.yaml) with **Open recipe or ZIP** and skip to **Review**. To build it yourself, open **Full builder** before entering a name and follow the five steps below.

An online shop and a physical store send different requests. Both should trigger a stock check and an audit log. Add the example to the warehouse service to see the routing alongside a stateful order workflow.

1. In **Service**, name the project `parcel-desk`. Choose **Business cases** and select **Warehouse reservations**. Set a Go module path if you already know where the code will live.
2. In **Stack**, keep the local profile. Change **Message transport** to **SQLite** and **Dashboard access** to **Read + SQL replay**. The records database and the message queue are separate choices. Native SQLite needs Go, CGO and a C compiler.
3. In **Routes**, choose **Add parcel example**. Inspect the two POST routes, the dispatch handler and both consumers. Change the topics to adapt it to another service. The generator checks the wiring before you can create the project.
4. In **Settings**, keep bearer authentication. Optionally add `SESSION_KEY` as an application secret name. Hatch generates the value on disk. Check the port selections. Expand **Logging, retries & network** to compare [handler retries and SQL deliveries](SETUP.md#choose-how-often-work-can-run). Leaving them at their defaults matches the example.
5. In **Review**, inspect the file list and secret names. Download `hatch.yaml` to share the plan or choose **Create service** to write the module. The default creation step resolves Go dependencies. If you skip that step, run `go mod tidy` once you have network or module cache access.

![Two source topics feed Dispatch, which publishes to stock.reserve and audit.orders](../assets/studio-route-map.png)

The parcel example demonstrates delivery. The generated stock and audit consumers log each message. Run [the warehouse exercise](SCENARIOS.md) to test the separate inventory rules, including a real stock shortage and duplicate commands.

<details>
<summary>Preview the generated files and portable recipe</summary>

![Studio review with the service settings and downloadable hatch.yaml](../assets/studio-review.png)

The recipe includes settings, names and topic choices. Review these before sharing. The private credentials and Compose installation ID live in `.env`. Recreate the plan with `hatch init another --from hatch.yaml`. Keep hand-written source changes in Git.

</details>

## Send the two requests

Close Studio with `Ctrl+C`. From the parent directory, start the module.

```sh
cd parcel-desk
hatch dev
```

In another terminal inside `parcel-desk`, send one request from each storefront. Each should return `202` with a different `X-Request-ID`.

```sh
hatch config
hatch contracts --live
hatch request POST /parcels/web -i -d '{"sku":"glaze-web","quantity":3}'
hatch request POST /parcels/shop -i -d '{"sku":"glaze-shop","quantity":3}'
```

Open the dashboard address from `hatch config`. Select **Live flow** and unlock it with `PROTOFLOW_OPERATIONS_READ_TOKEN` from the local `.env`. Follow the first request ID. Look for `orders.web`, `stock.reserve` and `audit.orders`. Change the ID to the second request to see `orders.shop` instead. Each output gets its own message ID. A single correlation ID connects the three messages.

![A real parcel submission with six observations across the incoming message and two outputs](../assets/studio-fanout.png)

From the terminal you can [query the same timeline](TRACE.md) with `hatch trace <request-id>`. Use [the operations guide](SETUP.md#follow-messages-and-handle-dead-letters) to inspect a failed delivery. For a deliberate stock failure, follow [the recovery lab](RECOVERY.md) in a separate project. An accepted POST from these parcel endpoints reports that the publisher accepted the message. Check both consumers before counting the work as complete.

## Open a shared service

In Studio, choose **Open recipe or ZIP**. Keep `.env` files and credentials out of the form.

| What you have | What to open |
| --- | --- |
| A project from Starter’s **Download ZIP** | Extract your project and select `hatch.yaml` beside `go.mod`. Keep your source files for any hand edits. |
| A [contract bundle](BUNDLES.md) from `hatch bundle` or Studio’s **Contract ZIP** | Select the original ZIP. Keep the sender’s digest if provided. |
| A saved recipe | Open the `.yaml` or `.yml` file, or choose **Paste YAML**. |

1. For a ZIP, paste the expected SHA-256 if the sender gave you one separately. **Check service** sends the selected bytes to the local Hatch process. No checkout or Go module download is needed.
2. Check the service name and stack. Expand the routes and topics, then search for a path, handler, access level or destination. In the example below, `audit` matches the audit consumer and both inputs to Dispatch.
3. **Use recipe** replaces your draft. **Undo import** on the Service step restores the preceding draft. A directory with the original name can stay in place. Choose a new name before creating the copy.
4. In **Review**, check the changes. Choose **Contract ZIP** to hand the design to someone else without creating it. The download includes the recipe, events and a manifest. HTTP services also include OpenAPI and a Postman collection. A ParcelScan service includes its Protobuf schema. Studio displays the SHA-256 after checking the download. Send it through a separate trusted channel.

![A verified parcel service with 15 HTTP routes and five topics, filtered to show the three connections to audit](../assets/studio-handoff.png)

The service starts from the recipe. A ZIP can contain edits to the API documentation that a new render would lose. Studio identifies changed contract files during review. Keep the original checkout for edited source or contracts. A local plan contains the names of keys, while a new installation generates its own values. The **Generate offline** switch applies only to that creation.

Studio accepts a single recipe up to 256 KiB or a Hatch archive up to 16 MiB. The editable JSON plan fits in 96 KiB. Allow up to 32 handlers, 64 inputs and 64 outputs per handler, 16 collections, 16 simple POST inputs, 32 shared schemas and 32 custom endpoints. Use `hatch init --from` for larger plans and external Go message types.

## Review a contract change

Use **Compare** in the top bar to open two local ZIPs. On small screens look for the two opposing arrows. To check a draft before creating a service, go to **Review** and choose **Compare with ZIP**. Studio builds the current candidate in memory.

1. Choose the last released baseline and the proposed candidate. For each file, enter its SHA-256 from a trusted source if available. **Swap files** switches both files and their digests.
2. Select **Compare contracts**. Expand either version to see its complete digest and counts. Check the direction carefully when both services have the same name.
3. Filter by level or search by topic, route, field or code. In the [parcel example](BUNDLES.md#compare-two-releases), try `scans.pickup labels`.
4. Save **HTML** to read or print offline, or **JSON** for tools. Filters never change either file. Both contain the same first 256 findings and all counts as the CLI. Keep identifying details private when needed.

![Review of the affected HTTP schema and both events](../assets/studio-comparison.png)

Each ZIP is limited to 16 MiB. The comparison runs in the local Hatch process. **Inputs** returns to the selected files. Closing the dialog discards the selection and leaves the draft and service directory alone. A passing check still requires client and behavior tests.

## Find and edit routes

In **Routes**, choose **Find a route** or press `/` when focus is outside a field. Search by a path, topic, schema, field name or operation ID. The results include your unsaved changes. Use the arrow keys to select a result and press Enter to edit it. The finder opens collapsed panels for you.

![Searching for audit finds the Dispatch and AuditLog handlers in the parcel service](../assets/studio-route-finder.png)

The **Product catalog** template starts with a Product collection and an Inventory handler. Edit or remove either entry directly. When writing YAML, put `handlers: []` or `resources: []` in the recipe to remove the corresponding sample. Omitting either key restores its default.

## Reuse a schema across routes

Open [the fulfillment recipe](../examples/fulfillment.yaml) in Studio. In **Routes**, open **Shared schemas and HTTP endpoints**. The `Shipment` request is used by `POST /shipments`. The handler forwards `shipments.in` to `shipments.dispatched`.

1. Add a schema named `ShipmentStatus` in **Responses**. Set **Fields** to `status:string:required`.
2. Add an HTTP endpoint named `LookUp`. Set its method to `GET`, path to `/shipments/{id}`, operation ID to `trackShipment` and response schema to `ShipmentStatus`. Leave its request and topic blank.
3. In **Review**, search the routes for `trackShipment GET`. Download the bundle to try the request in your client or create the service to run it.

The custom endpoint validates the contract and serves an example response until you implement a shipment lookup. Use **Collection** when you need generated record storage and revision checks. Use **POST input** for a new event that needs its own request schema.

## Configure an existing checkout

Run `hatch studio` in a generated module and select **Local settings**. Open **Logging, retries & network** to change the log level to `debug`. Review **Changes to .env** and choose **Apply changes**. Restart the service if your runner does not reload it. Shell overrides can still take precedence. Check the final addresses with `hatch config` after automatic port selection.

![Local settings review showing only LOGGER_LEVEL changing](../assets/studio-local.png)

- Studio edits the supported local settings in `.env`. On a fresh clone it can provision a new local installation. Restore a missing environment from backup before trying to reconnect existing volumes.
- Use [`hatch secrets`](SETUP.md#manage-private-values) for key rotation and [`hatch diff`](UPGRADING.md) for source changes. The editor keeps the shared recipe and source untouched.
- For a team handoff, [export a contract bundle](BUNDLES.md) or [preview a new GitHub repository](GITHUB.md). Creating the service in Studio leaves publishing and container startup to you.

### Work alongside a service that is already running

If your port is busy, leave the other project open. In the new service folder, stop this project's dev console with `q`. Run `hatch down` here if this project uses containers.

1. Run `hatch studio` in the new service folder. In **Local settings** leave the busy field blank. The gray number is its current port.
2. Select **Find available ports**. Review the rows marked **Free port on save** and the affected keys. Enter a number only if you need to keep that specific port. If you see a different group of busy ports when saving, check the project and review the plan again.
3. Choose **Apply changes**. The saved rows show the new numbers. Open **Run and test this service**, start the project and use the updated links. Reopen any tabs still pointing at the old ports.

A port can become busy again after setup. Run [`hatch config`](SETUP.md) to check active addresses, especially if you override ports in your shell.

## Local access

Studio listens on `127.0.0.1` and chooses a free port by default. Use `hatch studio --no-open --port 8430` to pick one. Each start creates a private link. Anyone with that link and access to the listener can make changes in this workspace. Keep it out of recordings and issue reports. Avoid forwarding the port.

The page removes the invitation from the address bar. Reopen the link printed by the same running process if the session is lost. Studio serves its assets locally. The Go tool can contact your module proxy during creation. Stop Studio with `Ctrl+C` when finished.
