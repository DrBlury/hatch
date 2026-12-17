# Follow a request through a running service

## Traces after a pod disappears

The [shared and Kubernetes targets](KUBERNETES.md) use a rolling PostgreSQL window of approximately 65,536 activity rows when operations are enabled. Correlation filters apply before the 512-result limit. The pod appears as `instance` when available. Any replica can read retained activity after a restart. A failed attempt can disappear mid-flight without a completion entry. Confirm the actual outcome against the stored receipt or business state.

For a Kubernetes release named `shop` with static tokens, use the context and namespace from installation. Run `kubectl --context "$CONTEXT" -n "$NS" port-forward deployment/shop-api 8081:8081` and open the dashboard with the private read token. For a service without an API, forward `deployment/shop-worker` while a worker is running. With [individual operator accounts](OIDC.md), sign in at the registered HTTPS origin. The Hatch CLI uses the local checkout's configured credentials and addresses. Keep production credentials out of your development `.env`. Search by `Hatch-Submission-ID` after a replayed HTTP request. The latest request's `X-Request-ID` can differ.

`hatch trace` shows what happened to a request after it published a message. It reads recent events from the local Protoflow dashboard. The command never submits work or replays a delivery.

## Follow from the browser

1. Open the **API explorer** at the local address shown by `hatch dev`. If a route requires a bearer key, open the service’s private `.env` and paste just the value after `HATCH_API_TOKEN=`.
2. Send a request that publishes a message. Choose **Open Live flow** in the response. A matched receipt and a confirmed retry keep the original request selected.
3. Check that the dashboard shows the service you just ran. In its **Operations token** box paste the value after `PROTOFLOW_OPERATIONS_READ_TOKEN=` from the same file and choose **Unlock**. The first timeline is already filtered. Check each topic for a processed or failed event. **Clear** returns to the recent list. **Lock console** forgets the key and request.

**No link?** Use **Copy trace command** and run it in the service directory. The link needs read access enabled on a newly generated service and direct HTTP on `127.0.0.1`, `localhost` or `[::1]` at the configured API port. Both ports must belong to this service. With remote access or port forwarding, use your deployment’s own dashboard address and select the request there.

The link uses a short, public request ID in a URL fragment. Treat it as visible to anyone with the link. Protoflow removes the ID from the address bar and waits for dashboard access before looking up events. The API key stays in the explorer. No key belongs in a URL.

## Try an order with two destinations

Create a small service with a read-only dashboard. Orders from either input go to stock and audit.

```sh
hatch init flow --template minimal --with-api --with-probes --operations read
cd flow
hatch api add-endpoint Checkout --method post --path /orders \
  --request-body --publish orders.web
hatch add Route --type json --consume orders.web,orders.shop \
  --publish stock.reserve,audit.orders
hatch add Observe --type json --consume stock.reserve,audit.orders
hatch dev
```

From another terminal inside `flow`, submit an order and note the `X-Request-ID` header.

```sh
hatch request POST /orders --include --data '{"id":"order-1042"}'
```

Replace `req-123` with that request ID. The order ID in the body identifies the order. The request ID links this particular submission to its deliveries.

```sh
hatch trace req-123
hatch trace req-123 --follow --timeout 15s
hatch trace req-123 --json > trace.json
```

Expect a publication and a handler result on each of `orders.web`, `stock.reserve` and `audit.orders`. Compare the message IDs to distinguish the two branches. The trace lists completions oldest first in UTC. On a synchronous transport a consumer can finish before the publisher returns.

For a retried enterprise command, use `Hatch-Submission-ID` from the POST response or `correlation_id` on the saved receipt. A replay has its own HTTP request ID while the worker keeps the original submission ID.

## Read the timeline

| Event | Meaning |
| --- | --- |
| `published` | The transport accepted a publication. |
| `processed` | The handler chain returned successfully. Downstream publication can still fail. |
| `failed` | A handler chain or publication returned an error. Check later attempts. |
| `poisoned` | The worker forwarded the message to a poison or dead-letter topic. |
| `replayed` | An operator moved a native SQL dead letter back onto its queue. |

Use [`hatch receipt`](WORKFLOW.md) to check a saved business outcome. A rejected business command can still produce a `processed` event. Use [`hatch events`](EVENTS.md) for the routes a service declares, including paths this request never took.

## Follow and export

`--follow` or `-f` polls every half second for 10 seconds by default. The terminal prints each new event once. Set a positive `--timeout` of at most `5m`. Each dashboard call is also limited to four seconds. Pausing updates in a browser affects only that tab.

`--json` writes one snapshot in the same format as a filtered dashboard export. With `--follow` it writes the last complete snapshot when the window ends. This example extracts the destination, handler and message ID for each failed attempt.

```sh
hatch trace req-123 -f --timeout 10s --json > trace.json &&
  jq -r '.items[] | select(.kind == "failed") | [.topic, .handler, .message_id] | @tsv' trace.json
```

The export contains `captured_at` and `items`. Each item has `id`, `at`, `kind`, `handler`, `topic`, `message_id`, `correlation_id` and `duration_ms`. The numeric event sequence `id` is encoded as a string. It is process-local for the normal in-memory window and shared for PostgreSQL activity. If present, `instance` identifies the emitting replica. Payloads, application headers and error text are excluded. Review identifiers before sharing a trace.

The command exits successfully when it finds matching events, including failed attempts. A successful read with no matches produces an empty `items` array in JSON mode and a nonzero exit. Access errors, invalid responses and interrupted history also return nonzero. Diagnostics go to standard error.

Use [the recovery lab](RECOVERY.md) to compare a trace with the same delivery after a process restart and operator replay.

## Find a failed delivery

If the service uses SQLite or PostgreSQL as its message transport, run [`hatch dlq --correlation-id "$REQUEST_ID"`](QUEUES.md#find-every-queue-for-a-request) even after a restart. In `hatch dlq -i` press `/` on the topic list and enter the correlation ID. In the dashboard choose **Check all queues** from the request timeline or **Find in dead letters** from an eligible failed event. A failure can still be retrying or may have gone to a poison topic. Check the queue before attempting recovery.

## When a trace is missing

- Outside the shared targets, each Protoflow process keeps its last 512 completions across all requests. A restart clears the window. A busy service can displace an older trace. If follow mode loses the last event it saw, it stops so that two histories cannot be combined. Run a fresh query.
- Use a non-secret request ID of 1–256 ASCII letters, digits, dots, underscores, colons or hyphens, starting with a letter or digit. Try `--follow` when the worker is still receiving the first message.
- Run `hatch status` to check the local service. A dashboard with operations disabled exposes counters only. New services can opt in with `--operations read`. For an older service see [Upgrading](UPGRADING.md).
- The CLI uses the project's dashboard port on loopback, ignoring HTTP proxies and redirects. It prefers the configured reader credential. Only replay-enabled projects can use the operator credential when the reader is absent. A rejected reader credential stops the request. After rotating credentials, restart the service.
- A separate reader checkout needs the generated project, a local `.env` with the dashboard settings, and `PROTOFLOW_OPERATIONS_READ_TOKEN`. Shell variables override values in `.env`. You can leave out the API token, database credentials and replay key.
