# Send one message to independent HTTPS recipients

A warehouse needs a shipping label and a paper record. The label provider can look up an order by idempotency key. The print service cannot deduplicate a request. One lost reply should never trigger an automatic second print.

Use a shared or Kubernetes service. Each recipient consumes its own PostgreSQL queue. Hatch records the delivery intent before the worker calls the provider. Operators can review an uncertain result even if the original worker no longer exists.

## Start with your own contract

This example starts with an empty project and a typed POST. It needs no recipient credentials for generation or the local routing preview.

```sh
hatch init dispatch --template minimal --with-api --target kubernetes \
  --module example.test/dispatch --operations replay
cd dispatch
hatch api generate-schema Shipment --type requests \
  --properties order_id:string:required:nonblank,sku:string:required:nonblank,tracking_number:string:required:nonblank
hatch api add-endpoint SubmitShipment --method post --path /shipments \
  --request Shipment --publish shipments.ready

hatch add BuyLabel --consume shipments.ready --subscription carrier \
  --recipient carrier-api --delivery-action create-label-v1 \
  --delivery-fields order=order_id,sku=sku \
  --delivery-policy idempotent --delivery-attempts 3 \
  --delivery-timeout 3s --delivery-lookup
hatch add Papers --consume shipments.ready --subscription documents \
  --recipient paperwork --delivery-fields order=order_id,number=tracking_number

hatch contracts
hatch try shipments.ready \
  --data '{"order_id":"A7","sku":"station-9","tracking_number":"T1"}'
```

`hatch try` exercises routing in an isolated process. The generated HTTPS handlers show each projected JSON object without making a network call. A missing field fails the preview. Custom handler code may have its own effects. For a live run use a disposable PostgreSQL instance and test endpoints.

| Input to the worker | Outgoing JSON | Lost reply |
| --- | --- | --- |
| `shipments.ready.pfsub.carrier` | `{"order":"A7","sku":"station-9"}` | Check the original key and digest. Retry only after verified absence, up to three total sends. |
| `shipments.ready.pfsub.documents` | `{"number":"T1","order":"A7"}` | Stop after the first attempt. Verify the print independently. |

Publish to `shipments.ready`. Grant access, inspect and replay by the **physical** topic in the table. Give every independent consumer of that input a distinct subscription. Declare all subscriptions before traffic. Keep their names stable. For already separate topics omit `--subscription`. Each named HTTPS handler takes one JSON input and no outgoing topic.

In Studio, select **Shared server** or **Kubernetes**. In guided setup, enter the topics under **Forward a copy to** and select **Named HTTPS APIs**. In the full builder, use **Independent copy** for separate subscriptions on one input. Enable **Send JSON to an HTTPS API** on each terminal handler. The terminal wizard asks for the recipient, action, fields and recovery policy. Supply provider credentials separately on the worker.

## Choose a recovery policy

| Route setting | Default | When to change it |
| --- | --- | --- |
| `--recipient` | Required for a named route | Use 1–32 lowercase letters, digits and interior hyphens, starting with a letter. Reuse a name only for the same endpoint and credential. Up to 32 names per service. |
| `--delivery-action` | `post` | Choose a stable operation ID, e.g. `create-label-v1`. This scopes the provider key. |
| `--delivery-fields` | Full JSON object | Restrict outgoing data using `output=input.path` pairs. A missing path stops delivery. |
| `--delivery-policy` | `review` | Choose `idempotent` only if the recipient records the key atomically with the effect and returns success on identical repeats. |
| `--delivery-attempts` | 1 for review, 4 for idempotent | Limit idempotent delivery to 1–16 POST attempts, including the first. Queue limits or status checks can stop it earlier. |
| `--delivery-timeout` | `5s` | Use a per-request timeout from `100ms` through `5s`. A status check also has a two-second ceiling. |
| `--delivery-lookup` | Off | Enable only for a compatible, authoritative status endpoint described below. |

The approved output is a flat JSON object, up to 1 MiB. A selected value can be an object, array, number, boolean, string or null. Selecting a parent object includes all its children. The mapper supports up to 64 distinct output names, 16 object levels and 4,096 bytes of rules. It does not evaluate expressions, index arrays or fetch URLs. For a generated collection’s change event, use paths such as `id=record.id,sku=record.data.sku`. Check each published action against the selected paths.

**The database cannot roll back a remote effect.** Workers commit the reservation separately, hold a ledger row lock during the bounded HTTP exchange, then record the outcome. A worker killed before the POST can leave the same durable reservation as one killed after the provider committed. Treat either case as uncertain. An accepted record lets the original queue message settle without a second POST.

The provider key derives from the physical input, message UUID, service name, recipient and action. Retries and replays of the original delivery preserve it. Credential rotation preserves it. Republishing as a new message can create another effect. Changes to the endpoint, recipient, action, policy, lookup setting, key or projected bytes block delivery of an existing intent. Drain old contracts before deploying incompatible changes. Preserve the ledger, queue, inbox, message IDs and provider deduplication records together across backup and recovery.

There is no automatic expiry for the ledger or its history. Plan storage for both tables. **Pause outbound workers after a database restore.** An older snapshot can contain the message without its reservation even though the provider already accepted it. Reconcile such deliveries independently before resuming.

## Connect each recipient

Give the worker a fixed HTTPS URL without user information, query or fragment and a raw bearer token. Use the process environment or a secret manager. A worker sends a POST with `Content-Type: application/json`, `Idempotency-Key` and `Hatch-Body-SHA256`. Responses in the 2xx range confirm acceptance. A 202 can leave work running at the recipient. Redirects are refused. The generated client uses HTTP/1.1 and TLS 1.2 or newer. It does not follow system proxy settings.

| Name | Default Secret | Required keys | Optional CA path on a native worker |
| --- | --- | --- | --- |
| `carrier-api` | `hatch-recipient-carrier-api` | `HATCH_DELIVERY_CARRIER_API_URL`, `HATCH_DELIVERY_CARRIER_API_TOKEN` | `HATCH_DELIVERY_CARRIER_API_CA_FILE` |
| `paperwork` | `hatch-recipient-paperwork` | `HATCH_DELIVERY_PAPERWORK_URL`, `HATCH_DELIVERY_PAPERWORK_TOKEN` | `HATCH_DELIVERY_PAPERWORK_CA_FILE` |

The optional CA file is a PEM trust bundle for that recipient. Setting it replaces system roots for that client. Without any recipient configuration, local development leaves the relevant queues pending. Partial settings fail startup. In a cluster every worker must have every configured destination. API pods receive no recipient credentials. Use separate worker deployments for different trust boundaries.

For [Kubernetes](KUBERNETES.md), choose a private directory outside the checkout. The commands below prepare and check the files locally. They do not contact recipients or install Secrets.

```sh
hatch cluster --recipient carrier-api --init "$PRIVATE_DIR/carrier-api.env"
hatch cluster --recipient paperwork --init "$PRIVATE_DIR/paperwork.env"
# Fill in each provider's URL and raw bearer value in a private editor.
hatch cluster --recipient carrier-api --check "$PRIVATE_DIR/carrier-api.env"
hatch cluster --recipient paperwork --check "$PRIVATE_DIR/paperwork.env"
```

Follow the generated `deploy/README.md` to create the Secrets and restrict worker egress. To override Secret names or trust an internal issuer, set only references in your Helm values. Each CA ConfigMap must contain `ca.crt`.

```yaml
worker:
  recipients:
    carrier-api:
      ca: carrier-roots
    paperwork:
      secret: paperwork-alerts
```

To rotate the print token, update only the paperwork Secret. Roll the workers while both old and new credentials still work. Wait for old workers to exit and test the new credential before revoking the old one. Environment variables and loaded trust stores do not refresh in running processes.

Existing `--deliver-http` routes continue to share `HATCH_DELIVERY_URL`, `HATCH_DELIVERY_TOKEN` and `hatch-recipient`. They require idempotent receivers and use their existing queue retry path without the named ledger. Both styles can coexist. For an older generated service, regenerate in a separate directory and [review the upgrade](UPGRADING.md) before adding named recipients.

## Status lookup contract

With `--delivery-lookup`, a retry of an uncertain handoff first issues a GET to the **same fixed URL**, using the same authorization, provider key and exact body digest in the headers. The recipient must return HTTP 200, `Content-Type: application/json` and exactly three string fields in at most 4 KiB.

```json
{"status":"accepted","key":"<exact Idempotency-Key>","body_sha256":"<exact Hatch-Body-SHA256>"}
```

Use `"status":"absent"` only after authoritative verification that the original request had no effect. A matching acceptance settles the message. Verified absence permits a resend under the configured policy. The review policy still needs explicit approval. A 404, timeout, malformed reply, extra fields or a mismatched key or digest blocks another POST. Lookup runs during queue processing. If the message is already dead-lettered, inspect the outcome before replaying.

## Review a delivery

Open **Deliveries** from the protected Protoflow dashboard. With single sign-on, sign in through Protoflow first. The page lists only permitted physical topics. Use **Find a request** with the original `Hatch-Submission-ID` to filter by a correlation digest, including accepted deliveries. The server enforces each grant for every read and decision. Replacing a login in another tab invalidates an earlier review. **Lock** clears this page. Use Protoflow to sign out of the browser session.

With token access, unlock the delivery page separately or run these commands inside the generated service. Use a private loopback port forward to access a remote dashboard. Set `WEBUI_PORT` and the matching `PROTOFLOW_OPERATIONS_READ_TOKEN` or `PROTOFLOW_OPERATIONS_TOKEN` in your private environment. The CLI uses bearer credentials. Use the browser for OIDC.

```sh
hatch deliveries list shipments.ready.pfsub.documents --waiting
hatch deliveries list shipments.ready.pfsub.documents --correlation-id REQUEST_ID
hatch deliveries show shipments.ready.pfsub.documents DELIVERY_ID
```

`--json` exports operational metadata. The CLI hashes the correlation ID for lookup. The record includes the provider key, SHA-256 digest of the body, attempt count and revision. The history shows up to 100 recent events, including ticket references. The ledger excludes request and response bodies, destination URLs and bearer credentials. The separate queue can contain business data. Protect both stores.

| State | Operator action |
| --- | --- |
| `sending` | The send is reserved. Wait for any active request to finish. A crash can also leave this state. |
| `uncertain` | No verifiable outcome. Check whether automatic work is still in progress. |
| `held` | No automatic POST. Check the recipient and preserve the original queue entry. |
| `approved` | One additional POST is authorized. Further uncertain sends require another review. |
| `accepted` | Acceptance is recorded. Replaying the same original message can settle the queue without another POST. |

Use `--operations replay` and a replay grant for this exact queue to make a decision. A read grant only inspects. The cluster plan warns when built-in decisions are unavailable. For OIDC, check `hatch cluster --for oidc --check ../oidc.env --json` and review any entries in `topics_without_replay_grant`. Check the provider key and digest independently. Record an external ticket ID without customer details. The current revision guards against a concurrent change.

- After **verified acceptance**, confirm that no additional POST is needed.

  ```sh
  hatch deliveries confirm shipments.ready.pfsub.documents DELIVERY_ID \
    --confirm REVISION --ticket OPS-47
  ```

- Only after **verified absence**, stop all earlier senders and ensure no in-flight request can still take effect. Then authorize one additional attempt.

  ```sh
  hatch deliveries retry shipments.ready.pfsub.documents DELIVERY_ID \
    --confirm REVISION --ticket OPS-48
  ```

A decision never moves a dead letter. An active queue may process an authorized retry immediately. If the message is dead-lettered, [review and replay that exact entry](QUEUES.md) separately, with its own ID and revision. Keep a delivery unresolved if neither outcome can be proven. An interrupted review may have committed. Refresh the record and history before taking another action.

## Reproduce the worker-loss test

In the Hatch repository, with Docker running, execute the PostgreSQL integration test.

```sh
HATCH_TEST_STORES=postgres go test -count=1 -run '^TestNamedHTTPSStack$' ./internal/commands
```

The test generates a service from an empty starter, fans work out to four independent TLS recipients, kills the worker during a blocked reply and rotates one credential before restart. It checks matching and mismatched status receipts, protected operator decisions and individual dead-letter replays. The final assertions require one effect per recipient, four distinct keys and empty pending and dead-letter queues.

To also exercise the browser, install the Playwright dependencies in `tests/browser` first and set `HATCH_TEST_DELIVERY_BROWSER=chromium`, `firefox` or `webkit` for the same test. A temporary signed identity provider grants access to one subscription. The test rejects a stale browser decision after a second-tab sign-in and verifies the actor and ticket on the successful review.
