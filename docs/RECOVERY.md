# Recover one failed delivery

**Testing pod loss?** This lab deliberately exercises a failed downstream branch. For abrupt termination before or after a database commit, run [the isolated cluster exercise](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md). [Shared target guarantees](KUBERNETES.md#what-commits-together) apply only to participating SQL effects and retained identities.

An order reached the audit log, but stock processing failed. Replaying the whole order could write a second audit entry. This lab uses a real Hatch service to recover just the stock delivery and verify its identity with [`hatch trace`](TRACE.md).

```text
POST /orders/web  → orders.web  ─┐            ┌→ stock.reserve → Stock (fails)
                                 ├→ Dispatch ─┤
POST /orders/shop → orders.shop ─┘            └→ audit.orders  → Audit (succeeds)
```

Either input triggers dispatch independently. The branches can finish in either order. The sample handlers log their work. They do not update a real inventory.

## 1. Build the route

Use two terminals in the same empty, disposable directory. You need [Hatch](../README.md), Go 1.26 or newer, CGO, a C compiler and, for the dashboard path, a browser. These shell examples run on macOS and Linux. Everything runs on loopback with SQLite.

Run these commands in **terminal A**.

```sh
hatch init dispatch --template minimal --with-api --with-probes \
  --auth bearer --transport sqlite --operations replay \
  --set retries=0 --auto-ports
cd dispatch
hatch api add-endpoint Web --method post --path /orders/web \
  --request-body --publish orders.web
hatch api add-endpoint Shop --method post --path /orders/shop \
  --request-body --publish orders.shop
hatch add Dispatch --type json --consume orders.web,orders.shop \
  --publish stock.reserve,audit.orders
hatch add Stock --type json --consume stock.reserve
hatch add Audit --type json --consume audit.orders
```

`--transport sqlite` puts the delivery queues in `queue.db`. Application storage is independent. Replay keeps `POISON_QUEUE` empty so failures reach the native dead-letter queue. Setting `retries=0` skips middleware retries for a quick demonstration. SQLite defaults to a single native delivery. For the same behavior on PostgreSQL set `--set retries=0,sql-max-deliver=1`. See [delivery limits](SETUP.md#choose-how-often-work-can-run).

## 2. Simulate an unavailable stock service

In `handlers/stock.go`, add `"os"` to the import block. Insert this check in `handleStock` just before `evt.Logger.Info`. Leave `stock.ready` absent for the first order.

```go
if _, err := os.Stat("stock.ready"); err != nil {
    return nil, err
}
```

<details>
<summary>Apply that edit with Python 3 instead</summary>

Run this once in `dispatch` on the freshly generated file.

```sh
python3 - <<'PY'
from pathlib import Path
src = Path("handlers/stock.go")
text = src.read_text()
anchor = 'evt.Logger.Info("Processed Stock"'
if text.count(anchor) != 1 or '"os"' in text or '"encoding/json"' not in text:
    raise SystemExit("Expected the fresh generated Stock handler")
text = text.replace('"encoding/json"', '"encoding/json"\n"os"', 1)
src.write_text(text.replace(anchor, '''if _, err := os.Stat("stock.ready"); err != nil {
    return nil, err
}
''' + anchor, 1))
PY
```

</details>

Start the worker and keep it running. Disabling file watching lets you change the marker without rebuilding the service or resetting its trace.

```sh
gofmt -w handlers/stock.go
hatch contracts
hatch validate
hatch dev --watch=false
```

## 3. Inspect the failure with read access

In **terminal B**, enter the same service directory. Keep this terminal open for the rest of the lab.

```sh
cd dispatch
hatch status --wait 30s
hatch config
web=$(hatch request POST /orders/web -i -d '{"sku":"demo-web","quantity":2}')
printf '%s\n' "$web"
web_id=$(printf '%s\n' "$web" | awk '/^X-Request-ID:/{print $2; exit}')
hatch trace "$web_id" --follow --timeout 2s
```

The API returns `202 Accepted` and `Hatch-Event: published`. These custom endpoints publish a message and return the input. They have no saved receipt, so omit `--wait` on `hatch request`. Use the response’s `X-Request-ID` to follow the work.

| Topic | What to look for |
| --- | --- |
| `orders.web` | The API `PUBLISHED` the order. Dispatch `PROCESSED` it. |
| `audit.orders` | Dispatch `PUBLISHED` the message. Audit `PROCESSED` it. |
| `stock.reserve` | Dispatch `PUBLISHED` the message. Stock `FAILED`. |

If processing is still pending, repeat the trace command. Keep the original request ID. Submitting again creates another order.

1. Open the **Dashboard** address from `hatch config` and select **Dead letters**. Open the private `.env` in a local editor. Keep the credentials out of terminal output, URLs and shared logs.
2. Enter the value of `PROTOFLOW_OPERATIONS_READ_TOKEN` and choose **Unlock**. Expect **Read only**. The application token is separate.
3. Look for **1 waiting for review** on `stock.reserve`. Use **Refresh queue** if needed. The count covers exhausted deliveries, so it can be zero while a handler is still running. Check terminal A for the missing `stock.ready` error.
4. Record the row’s message ID. Select the correlation ID to inspect all three topics in **Live flow**. The request ID groups the workflow. The stock message ID singles out the failed delivery.

### Inspect from the terminal

The [terminal queue tools](QUEUES.md) work without a browser. In terminal B run the following commands while stock is still unavailable.

```sh
hatch dlq
hatch dlq --correlation-id "$web_id"
hatch dlq list stock.reserve --correlation-id "$web_id" --json
hatch dlq -i
```

Open `stock.reserve`, then select the waiting row and press `t` to see its trace. Record the stock message ID. Press `q` to return to the shell.

## 4. Recover just the stock branch

In terminal B, restore the simulated dependency.

```sh
touch stock.ready
```

Use **one** of the following options.

**Terminal** — Run `hatch dlq -i`, select `stock.reserve` and inspect the row. Press `r`, type its displayed queue ID and press `Enter`. Press `t` to follow the request. Press `q` to return to your shell. For a scriptable preview and the separate confirmation command, see [review from a shell](QUEUES.md#review-a-single-delivery-from-a-shell).

**Browser** — Return to **Dead letters**, choose **Lock console**, then unlock with the value of `PROTOFLOW_OPERATIONS_TOKEN`. Check that the role is **Operator**. Select `stock.reserve`, choose **Review** and verify the topic, queue ID, message ID and correlation ID. Choose **Replay message** once.

**All queues clear** means the row has left the dead-letter queue. The worker may still be processing it. Check the original trace before declaring success.

```sh
hatch trace "$web_id" --follow --timeout 2s
```

Look for `REPLAYED` and `PROCESSED` on `stock.reserve` with the original stock message ID. The earlier `FAILED` stays visible. Expect exactly one `PROCESSED` on `audit.orders`. Lock the console when finished.

A replay moves one row back to its original queue. If the confirmation is lost, inspect the queue and trace before acting again. A repeated replay of the removed row can return HTTP 404. A handler that fails again can create a new dead letter. In a real service, make [each branch safe to retry](EVENTS.md) and check for partial writes before replaying.

## Restart with a delivery waiting (optional)

In terminal B, remove the ready marker from the worker’s path and submit through the other input.

```sh
mv stock.ready stock.paused
shop=$(hatch request POST /orders/shop -i -d '{"sku":"demo-shop","quantity":1}')
shop_id=$(printf '%s\n' "$shop" | awk '/^X-Request-ID:/{print $2; exit}')
hatch trace "$shop_id" --follow --timeout 2s
```

Wait for the failed stock delivery to appear in **Dead letters**. Record its message ID and save the current trace in terminal B.

```sh
hatch trace "$shop_id" --json > ../before-restart.json
```

In terminal A, press Ctrl+C. Restart from the same `dispatch` directory with `hatch dev --watch=false`. Leave `queue.db` in place.

```sh
# Terminal B
hatch status --wait 30s
hatch trace "$shop_id" --json
```

Expect an empty `items` array and a nonzero exit from the trace command. Each process keeps its last 512 observations in memory. Run `hatch dlq --correlation-id "$shop_id"` to find the waiting branch. Inspect it with `hatch dlq list stock.reserve --correlation-id "$shop_id"` or search across topics in the dashboard. SQLite still holds the failed row, including its original message and correlation IDs.

```sh
mv stock.paused stock.ready
```

Repeat the operator review and replay for the shop order. Run `hatch trace "$shop_id" --follow --timeout 2s`. The new trace should contain only the stock replay and its successful processing. Compare with `../before-restart.json` to see the earlier dispatch and audit work.

Lock the console and stop the service with Ctrl+C. Remove the disposable lab directory when finished. Keep `.env`, `queue.db` and its sidecar files private. Review trace identifiers before sharing any export.
