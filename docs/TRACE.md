# Follow a request through a running service

`hatch trace` shows what happened to a request after it published a message. It reads recent events from the local Protoflow dashboard. The command never submits work or replays a delivery.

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

The export contains `captured_at` and `items`. Each item has `id`, `at`, `kind`, `handler`, `topic`, `message_id`, `correlation_id` and `duration_ms`. The numeric event sequence `id` is encoded as a string and is local to one process. Payloads, application headers and error text are excluded. Review identifiers before sharing a trace.

The command exits successfully when it finds matching events, including failed attempts. A successful read with no matches produces an empty `items` array in JSON mode and a nonzero exit. Access errors, invalid responses and interrupted history also return nonzero. Diagnostics go to standard error.

Use [the recovery lab](RECOVERY.md) to compare a trace with the same delivery after a process restart and operator replay.

## Find a failed delivery

If the service uses SQLite or PostgreSQL as its message transport, run [`hatch dlq --correlation-id "$REQUEST_ID"`](QUEUES.md#find-every-queue-for-a-request) even after a restart. In `hatch dlq -i` press `/` on the topic list and enter the correlation ID. In the dashboard choose **Check all queues** from the request timeline or **Find in dead letters** from an eligible failed event. A failure can still be retrying or may have gone to a poison topic. Check the queue before attempting recovery.

## When a trace is missing

- Each Protoflow process keeps its last 512 completions across all requests. A restart clears the window. A busy service can displace an older trace. If follow mode loses the last event it saw, it stops so that two histories cannot be combined. Run a fresh query.
- Use a non-secret request ID of 1–256 ASCII letters, digits, dots, underscores, colons or hyphens, starting with a letter or digit. Try `--follow` when the worker is still receiving the first message.
- Run `hatch status` to check the local service. A dashboard with operations disabled exposes counters only. New services can opt in with `--operations read`. For an older service see [Upgrading](UPGRADING.md).
- The CLI uses the project's dashboard port on loopback, ignoring HTTP proxies and redirects. It prefers the configured reader credential. Only replay-enabled projects can use the operator credential when the reader is absent. A rejected reader credential stops the request. After rotating credentials, restart the service.
- A separate reader checkout needs the generated project, a local `.env` with the dashboard settings, and `PROTOFLOW_OPERATIONS_READ_TOKEN`. Shell variables override values in `.env`. You can leave out the API token, database credentials and replay key.
