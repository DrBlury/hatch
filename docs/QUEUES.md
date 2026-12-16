# Inspect dead letters from Hatch

**For replaceable workers** the [deployment guide](KUBERNETES.md#observe-retry-and-restore) covers loopback dashboard access and separate read and replay credentials. Native PostgreSQL replay preserves the topic and message identity. An already committed input skips its SQL handler while its inbox entry survives. A pending journal command can block one scope until recovery. Reconcile remote effects before requeueing. Never delete that scope's only pending delivery.

Run `hatch dlq` in a generated checkout while the service is running. It reads the dashboard on the local loopback port. It opens no queue database files. Use the same checkout and settings as the service. Check `hatch config` if several services are active.

This command works with **SQLite and PostgreSQL as the message transport**. Application storage is a separate choice. Only subscribed topics on the shared SQL transport are visible. A configured poison topic receives forwarded messages separately. For a known failure on one branch of a two-output route, [run the recovery lab](RECOVERY.md).

| Configuration | Access |
| --- | --- |
| `--operations off` or dashboard disabled | No queue console |
| `--operations read` | List and inspect using `PROTOFLOW_OPERATIONS_READ_TOKEN` |
| `--operations replay` | Inspect and optionally restore one reviewed delivery with `PROTOFLOW_OPERATIONS_TOKEN` |

The application bearer token cannot unlock operations. The two operations credentials must be distinct. Hatch reads the private `.env` and honors environment overrides. In replay mode a missing reader key allows the operator key to read. A rejected reader is never retried with the operator key. To give someone read-only access, provide just the reader key and a checkout without operator credentials. Do not copy the full service environment.

## Find every queue for a request

Start with the correlation ID returned by the API. This search works even if the worker has restarted and its recent trace is empty. The service must still subscribe to the relevant topics and use the same persistent SQL queue database.

```sh
hatch dlq --correlation-id "$REQUEST_ID"
hatch dlq --correlation-id "$REQUEST_ID" --json
hatch dlq -i --correlation-id "$REQUEST_ID"
```

One read returns the number of matching deliveries per registered input, including zeros. In JSON, `filter` confirms the exact identifier, `total` counts all matches and `items` contains the counts by topic. The response excludes queue bodies. With no filter, `hatch dlq` returns all waiting counts.

Use **one** of `--correlation-id`, `--message-id` or `--id`. A request can have failures in several queues. A zero match count only says that no waiting entry matched this lookup. Each selected topic loads separately, so a count can change before you open it. Resolve and review each failure individually.

In this exercise a shop order reached three handlers. Audit finished. Label printing and stock reservation both failed. After a restart, the trace was empty. A lookup found the two waiting branches and zero matches on the other four inputs.

[![One correlation ID matches labels.print and stock.reserve across six subscribed inputs](../assets/terminal-matches.png)](../assets/terminal-matches.png)

To try the same topology, make a copy of the [parcel desk recipe](../examples/parcel-desk.yaml). Add `labels.print` to Dispatch’s `publish` list and register a JSON handler named `Labels` that consumes it. Generate a fresh service and apply the [failure exercise](RECOVERY.md#2-simulate-an-unavailable-stock-service) to both `Stock` and `Labels` using separate readiness files. Use the parcel desk path `POST /parcels/shop`. Check each dependency before replay. A successful move on one topic should leave the other queue row unchanged.

For an older service, check the [Protoflow operations guide](https://github.com/DrBlury/protoflow/blob/main/docs/operations.md#find-one-delivery). Cross-topic search requires `dlq_search: true` in the authenticated events response. With only `dlq_review`, use `hatch dlq list <topic>` with a filter. Upgrading the CLI alone leaves the service’s transport and dashboard unchanged.

## Open the terminal console

Run `hatch dlq -i` or choose **Dead letters** in `hatch`. Use `--no-motion` for a still loading indicator. The console uses the alternate screen. Keep recordings private. Identifiers may identify a customer or a transaction.

![Terminal queue with five waiting stock reservations and the first delivery selected](../assets/terminal-queues.png)

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | Move between topics or rows. In details, scroll long identifiers. |
| `Enter` | Open the selected topic, then freeze one delivery for review. |
| `←` `→` | Page through 20 deliveries at a time, newest failures first. |
| `/` then `Tab` | Search by correlation ID, message ID or decimal queue ID. On **Input topics** search all queues. Inside a topic search its full list. |
| `Ctrl+U` or `x` | Clear the search input or remove the applied filter from the list. |
| `t` | Open recent events for this request if its correlation ID can be traced. |
| `d` | Expand trace details for precise timestamps and full identifiers. |
| `Space` or `g` | Pause or resume automatic reads, or refresh immediately. |
| `r` | Review one eligible replay. Type the displayed queue ID and press `Enter` to submit. |
| `Esc` or `q` | Go back or quit. `Esc` cancels an unsubmitted review. |

A new search on **Input topics** selects the first queue with matches. Press `Enter` to open a matching queue with the same filter. You can change or clear the filter inside that queue. `Esc` returns to the original search. Press `x` on **Input topics** to restore all counts.

Topic counts and queue pages refresh every five seconds. The trace refreshes every second, newest first. Opening an entry freezes the reviewed metadata. A refresh never replaces the row under confirmation. An in-flight replay waits for the bounded response. Hatch makes no automatic second attempt.

![Hatch trace highlighting the stock message that failed, was requeued and completed while the audit branch ran once](../assets/terminal-recovery.png)

The compact trace marks the reviewed message with a diamond. The three IDs answer different questions.

- The **correlation ID** follows a request across handlers and outputs.
- The **message ID** follows a particular delivery through replay.
- The **queue ID** selects a stored dead letter on one topic. Keep it as a decimal string, including in JavaScript.

The retry count describes native SQL redeliveries. A value of zero can still include several handler calls in a single delivery. Check [the retry settings](SETUP.md#choose-how-often-work-can-run).

A trace returns up to 512 observations. Shared targets search a bounded database window. The local process window can be empty after a restart even when durable dead letters are waiting. Use the queue and business records as separate evidence.

## Review a single delivery from a shell

The examples use the stock queue from the lab. Replace `42` with the ID you find. A list includes up to 20 deliveries by default. Choose a limit from 1 through 100 and an offset up to 1,000,000.

```sh
hatch dlq
hatch dlq list stock.reserve --limit 20 --offset 0
hatch dlq list stock.reserve --id 42 --json
hatch dlq replay stock.reserve 42
```

The last command reads one row and prints a preview. It sends no replay request. Use `--json` on any of these commands to obtain metadata for another tool. The preview has `state: "preview"` and a nested `entry.revision`. The filtered list includes `captured_at`, `topic`, `filter`, `offset`, `limit`, `total` and `items`. A missing row on a list returns an empty array. A missing replay target returns a nonzero exit.

Choose **one** filter on each list call. The match is case-sensitive and happens before counting and paging. The following commands assume the two shell variables contain real identifiers from the service.

```sh
hatch dlq list stock.reserve --correlation-id "$REQUEST_ID"
hatch dlq list stock.reserve --message-id "$MESSAGE_ID" --json
```

Check each branch for partial writes. Fix the cause and verify that calling the failed handler again is safe. Only then use the exact revision printed by the reviewed preview. Avoid piping an unreviewed result directly into a replay. Set `REVIEWED_REVISION` to the reviewed value first.

```sh
hatch dlq replay stock.reserve 42 --confirm "$REVIEWED_REVISION" --json
hatch dlq list stock.reserve --id 42
hatch trace "$REQUEST_ID" --follow --timeout 15s
```

A successful reply reports `state: "replayed"`. This confirms a queue move. Check the original message ID for a `processed` event, then check the stored record or external operation. A handler can still fail after returning to the queue.

## If replay cannot be confirmed

The revision covers the topic, queue ID, message ID, correlation ID, failure time and retry count. It detects a changed review inside the SQL transaction. It grants no permissions and carries no guarantee about the payload or external effects. Hatch rejects missing revisions and never falls back to a legacy unguarded replay.

| Result | Next check |
| --- | --- |
| Missing review revision | Inspect the message identifiers and the generated module’s Protoflow version. Update an older service before trying reviewed replay. |
| Queue entry changed | Return to the list and review the current row. A stale conditional move leaves the row alone. |
| Missing row or active message | Check whether another operator or worker already handled this delivery. |
| Access denied | Verify the service and role. Restart after rotating operations keys. |
| Timeout or lost response | The move may already have committed. Inspect the queue, original trace and business effects before deciding whether to act. |

Only metadata reaches Hatch’s queue and trace views. They omit message bodies and raw failure text. Inspect the local service logs for the cause. See [Protoflow’s operations guide](https://github.com/DrBlury/protoflow/blob/main/docs/operations.md) for dashboard requests and compatibility details.
