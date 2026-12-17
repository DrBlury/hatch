# Run an order through two independent reviews

Start at the root of the Hatch repository or an extracted [native v1.0.0 archive](https://github.com/DrBlury/hatch/releases/tag/v1.0.0) on macOS or Linux. This lab uses a Go toolchain, Bash, Docker and Compose v2. It creates a new service in a temporary directory. It does not need a Kubernetes cluster.

```sh
repo="$PWD"
lab="$(mktemp -d)"
if [ -f cmd/hatch/main.go ]; then
  go build -o "$lab/hatch" ./cmd/hatch && export PATH="$lab:$PATH"
else
  export PATH="$repo:$PATH"
fi
hatch --version
```

Confirm that the intended binary is available before continuing in the same shell.

```sh
cd "$lab"
export COMPOSE_PROJECT_NAME="settlement-lab-$$"
bash "$repo/examples/settlement/build.sh"
cd settlement
hatch events --check
hatch try payments.authorized --data '{"reference":"shp-701","cents":1300,"wait_seconds":60}'
```

The preview shows `billing.confirmed` and **two** audit replies. [The build script](build.sh) starts from `minimal`. It adds a typed HTTP request, five handlers and two named subscriptions, then copies in three Go files implementing the decision. Those Go changes are part of the application. Regenerating from `hatch.yaml` alone omits them.

## Observe a live decision

```sh
hatch stack up
hatch status
hatch request POST /settlements --key order-701 -i \
  -d '{"reference":"shp-701","cents":1300,"wait_seconds":60}'
```

A `202` confirms admission. Repeat the command with the same key and body to see `Idempotency-Replayed: true`. Change the amount under that same key to check for a `409`. A second key with the identical reference and body can be admitted, but [Begin](begin.go.example) checks the stored request again before dispatch. A different body under the same business reference is a worker-side failure. Keep the original key on any retry.

```mermaid
flowchart LR
    A["POST /settlements"] --> B["Begin"]
    B --> C["billing"]
    B --> D["audit"]
    C --> E["Collect"]
    D -->|reply plus duplicate| E
    E --> F{"Both before deadline?"}
    F -->|yes| G["completed"]
    F -->|no| H["expired"]
    G --> I["One decision"]
    H --> I
```

Open the local dashboard shown by `hatch status` to follow the request. Enter the read key from your private `.env` when prompted. Inspect the terminal decision after the workers finish.

```sh
docker compose exec -T database psql -X -U hatch -d hatch \
  -c "SELECT revision, convert_from(data,'UTF8')::jsonb->>'state' AS outcome FROM hatch_records WHERE collection='settlement_decisions';"
hatch stack down
```

For the request above expect **one row**, revision **1**, outcome **completed**. [Collect](collect.go.example) associates both audit messages with the same part and deduplicates their value. [Decide](decide.go.example) verifies the amounts and increments the decision revision on every actual application. A second application would show up as revision 2. Stopping the stack retains the local database volume.

## Interrupt a decision

With the [recovery lab tools](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) installed, run `python3 -B tests/kubernetes/settlement.py` from the repository root. It creates and removes a separate local kind cluster. The test pauses billing until both audit replies were processed, kills the worker, then repeats the experiment with a shorter deadline. It kills the worker publishing the expiry before commit and replaces every worker. One decision completes and the other expires with billing missing. A late reply cannot change either decision.

This is a simulation. Billing echoes an amount and audit emits test events. It sends no money and performs no financial authorization. For your own service derive tenant identity from trusted authentication, validate every result, decide how to reconcile external effects and choose the deadline on the server. See [subscriptions and timers](../../docs/WORKFLOWS.md) and [external recipients](../../docs/DESTINATIONS.md).
