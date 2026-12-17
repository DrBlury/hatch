# Test a service against a business case

## Run with replaceable workers

`hatch init warehouse --scenario inventory --target kubernetes --operations replay` generates a journal backed by the same PostgreSQL database as the durable queue. Start locally with `hatch dev --deps`. Run `hatch exercise --scope loading-bay` and later `hatch exercise --check loading-bay`. See the [installation and recovery guide](KUBERNETES.md) before deployment.

In this mode API replicas relay only the oldest undecided command for each scope. Marking it dispatched and inserting the queue row commit together. With zero workers that row waits without being republished. The worker commits the state, decision, inbox entry and outputs together. A rejection completes a command. A technical fault can lead to a dead letter. Fix and replay the **original identity** to unblock that scope. Other scopes can continue. Switching relay modes on a live backlog needs a drain or a versioned migration. See [the PostgreSQL command protocol](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/command-journal.md#run-replaceable-workers).

An order competes for the last unit. A refund arrives after the receipt was reversed. Telemetry for a canary arrives out of sequence. A useful test needs to show which commands took effect and what survived a restart.

Hatch generates complete Go modules for three bounded examples. Each uses [APIWeaver](https://github.com/DrBlury/apiweaver) to validate HTTP requests and [Protoflow](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/command-journal.md) to deliver commands through a SQL journal. Start with `hatch scenarios` or choose **Business scenarios** in the terminal.

![Three cases in the Hatch launcher](../assets/scenarios.png)

## Start with a warehouse

With Go 1.26+, a C compiler and Hatch installed, run in an empty directory.

```sh
hatch scenarios inventory
hatch init warehouse --scenario inventory --dev
```

Leave the dev console running. In a second terminal, enter the new module and drive the live service.

```sh
cd warehouse
hatch contracts --live
hatch exercise --scope night-shift
hatch request /warehouses/night-shift
hatch request '/warehouses/night-shift/history?limit=5&after=0'
```

The inventory exercise accepts 16 commands. Twelve succeed and four are rejected by the business rules. A failed multi-item hold must not consume any stock. The resulting balances are independently specified in [expected.json](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/scenarios/inventory/expected.json.tmpl).

| SKU | Received | Available | On hold | Committed |
| --- | ---: | ---: | ---: | ---: |
| HUB-4 | 20 | 15 | 3 | 2 |
| USB-C-2M | 20 | 14 | 2 | 4 |

Press `r` in the dev console to restart. After the service becomes ready, run `hatch exercise --check night-shift --json`. It uses GET requests to compare the saved commands, decisions, receipts and projection. An edited command fails the check even if it would leave identical stock. Press `q` to stop development.

For Docker Compose v2 with PostgreSQL, JetStream and Redis, run `hatch init depot --scenario inventory --profile backend --up` in another directory. Change into `depot` and use the same commands. Run `hatch down` to stop the stack. Volumes persist.

## Choose a case

The recipes fix the infrastructure for repeatable testing. Use `--scenario` with any of `--profile local`, `--profile backend` or `--profile full` to change it. The SQL journal requires SQLite or PostgreSQL. Profiles generate private credentials and choose available local ports.

| Generated recipe | Expected result | Rules and limitations |
| --- | --- | --- |
| [Warehouse on SQLite](../examples/inventory.yaml) | 12 applied, 4 rejected. A canceled order cannot claim a late hold. | [Inventory](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/scenarios/inventory/CASE.md.tmpl) |
| [Settlement on PostgreSQL](../examples/reconciliation.yaml) | 11 applied, 4 rejected. Of 16,800 EUR cents invoiced, 13,800 have been applied. The remaining balance is 3,000, with 500 pending an invoice. | [Reconciliation](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/scenarios/reconciliation/CASE.md.tmpl) |
| [Canary with monitoring tools](../examples/rollout.yaml) | 9 applied, 5 rejected. Two failures in 200 requests pass the 5% stage. Six in 500 at 25% trigger rollback and zero simulated traffic. | [Rollout](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/scenarios/rollout/CASE.md.tmpl) |

Start another case with `hatch init settlement --scenario reconciliation --profile backend --up` or `hatch init canary --scenario rollout --profile local --dev`. From inside the corresponding module use `hatch exercise` to create a fresh scope. The collection is `/accounts` for payments and `/deployments` for releases. Each generated `CASE.md` lists the supported actions and limits.

## Send one command

A service must be running. Use a fresh warehouse named `desk` for this example. The local CLI reads the application credential from `.env`.

```sh
body='{"action":"receive","receipt_id":"IN-51","items":[{"sku":"HUB-4","quantity":20}]}'
hatch request POST /warehouses/desk/commands/validate -d "$body"
hatch request POST /warehouses/desk/commands --key demo-1 --wait -i -d "$body"
hatch request POST /warehouses/desk/commands --key demo-1 --wait -i -d "$body"
hatch request /warehouses/desk
```

- **Validation** checks the schema and the same field combinations used by the submission handler. It returns a command digest without creating a scope or reserving a key. Availability and balances are decided later in acceptance order.
- **202 Accepted** means the command is in SQL. Follow `Location` to `/operations/{id}`, or let `--wait` do it. A pending operation returns 202. A final receipt returns 200 with `applied` or `rejected`. A business rejection is a completed decision.
- **200 on replay** returns the existing operation. `Hatch-Submission-ID` identifies the first request. The receipt keeps that correlation ID. `X-Request-ID` identifies the current HTTP attempt. To resume, run `hatch receipt /operations/<id> --request-id <first-request-id>` with the values from the response.
- **409 Conflict** means that key was already used with different input in this scope. Keep a key for network retries. Choose a new key for an intentional new attempt, including a hold after replenishment.

The history is ordered by admission. Use `next_after` as the next `after` value, with `limit` between 1 and 100. The digest covers the typed JSON command, ignoring object field order and preserving array order. It is an equality check. Limit access to authorized readers because a digest permits guessing low-entropy inputs.

## Change a rule and test it

1. Read `CASE.md` and change a domain test first. Keep decisions deterministic and free of external calls. A rejection advances the sequence without changing the prior snapshot. An invalid saved state returns an error and blocks that scope for repair.
2. Keep `api/schemas/requests/Command.yml`, `internal/domain` and the event contract in sync. Rebuild before testing. For one command without persistence try `hatch try inventory.commands --example`. It starts with empty state.
3. Edit `exercise.json` and `expected.json` independently. The exercise checks 1–100 commands, runs validation for every step before admission, retries the first key and sends a conflicting command if the fixture includes a different action. Each command is its own transaction. A lost connection halfway through can leave a partial run. Inspect it with `hatch request` and use a new scope for another full exercise.
4. Run `go test -race ./...`, `hatch contracts --live` and `hatch exercise --json`. Look for `ok` and check the returned scope. Run `hatch exercise --check <scope>` after a restart. `hatch smoke` is shorter and leaves one stored operation.

## Know the boundaries

The service uses a shared local credential by default. A scope orders work and separates projections. It supplies no account or tenant authorization. Enforce access on both scope and receipt reads before serving multiple organizations. The examples perform no bank transfers and change no actual deployment traffic. Reviewer names in the rollout exercise are test data.

With a separate transport, the relay can publish a command more than once. The journal commits the decision and projection together. External calls made by your own code need separate idempotency and recovery handling. Plan retention for commands, closed business references and replay keys. Review each example's explicit capacity limits before changing storage or deleting history.

The [native restart test](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/scenarios_e2e_test.go) checks the real CLI and generated services. The [Compose test](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/commands/scenarios_backend_test.go) rejects changed keys during an outage, checks recovery with and without process restart and races two orders for the last unit. Run `task integration TRANSPORTS=nats-jetstream` from the Hatch repository to exercise the backend locally.
