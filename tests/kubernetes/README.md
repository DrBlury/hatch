# Crash a generated worker during real transactions

[Hatch](../../README.md) · [Kubernetes guide](../../docs/KUBERNETES.md) · [CI workflow](../../.github/workflows/ci.yml)

This test builds Hatch from the checkout, generates Go services, builds their Dockerfiles and installs their Helm charts in a new single-node [kind](https://kind.sigs.k8s.io/) cluster. The worker containers are replaceable. Only the test PostgreSQL server uses a persistent volume. The test deliberately stops processes and pods. Use a disposable development or CI Docker environment.

## Run

From the repository root, use Python 3.11 or newer with assertions enabled, Go matching `go.mod`, Docker with Linux containers, OpenSSL, kind, kubectl and Helm 3. The Python harness uses only the standard library. The [Linux CI installer](clients.sh) pins kind 0.33.0, kubectl 1.37.3 and Helm 3.17.3. The lab pins the Kubernetes node image by digest. For a containerd-backed Docker image store use a client and server with [single-platform image export](https://docs.docker.com/reference/cli/docker/image/save/) (API 1.48 or later). This keeps other architectures out of the [kind image archive](https://kind.sigs.k8s.io/docs/user/quick-start/#loading-an-image-into-your-cluster). Older classic Docker stores use the direct loader. Allow room for the cluster, image builds and PostgreSQL. First runs need network access for modules, images and the optional KEDA chart.

```sh
# Pull requests and pushes
python3 -B tests/kubernetes/run.py --orders 250 --kills 2 --cases

# Full recovery exercise
python3 -B tests/kubernetes/run.py --orders 10000 --kills 5 --seed 8531 \
  --cases --keda --node-stall --failover --interruptions --report /tmp/hatch-recovery-result.json
```

Choose a **new** file for `--report`. The script refuses to overwrite an existing report. A manual CI dispatch runs the larger workload with the default seed and records the result in the job summary. The seed selects payloads and active workers. Scheduling and timing vary. A failed assertion fails the run. There is no option to point the test at an existing cluster.

[Cluster setup](cluster.py) creates a random cluster name, a private kubeconfig and temporary Helm directories. It checks the context, Docker node label and expected node names before disruptive steps. It generates short-lived test keys and self-signed certificates and uses `hatch cluster --init`, `--check` and `kubectl create secret --from-env-file`. The test removes its own kind cluster and generated image tags in cleanup. A forced interruption can prevent cleanup. Inspect the specific printed `hatch-recovery-…` cluster name before removing leftovers. Never prune unrelated Docker data.

## What counts as evidence

1. [Two API replicas](client.py) handle 24 concurrent identical writes. One creates a submission. The others return the saved identity. Missing keys, wrong credentials and changed requests are rejected. Later traffic repeats every twentieth submission through the other API.
2. [Test-only SQL triggers](barriers.sql) pause **real generated handlers** at precise points. [The controller](faults.py) maps a blocked PostgreSQL connection to the pod IP, runtime container ID, namespace, label and UID. It verifies the pause again, sends SIGKILL inside this node, checks exit 137 and deletes the old pod. A fresh worker UID with no data mount replaces it. The main workload adds randomly selected deaths while transactions are in flight. Before a load kill the controller matches the exact backend PID, statement start and pod IP twice during an eight-second receipt barrier. A candidate that finished before the signal is discarded. Every requested kill must still be confirmed in the time window or the run fails.
3. [The independent ledger](proof.py) compares every admitted ID, body, original correlation and amount in cents with database receipts. It also recomputes **order counts, quantities and money by SKU**. A duplicate increment cannot hide behind an overwritten receipt. Each order needs three inbox entries, one admission and two handlers. Success requires zero queue rows and zero dead letters after recovery.
4. All application replicas restart. A saved response and an existing trace must still be readable through the other API. [Replay](replay.py) forces a persistent error, exhausts the delivery policy, denies a reader, recovers one reviewed entry as an operator and rejects the stale operation.
5. [Planned shutdown and storage outage](outages.py) terminate a worker normally during SQL, then remove and replace the database pod during another write. The volume identity stays the same. Readiness must fail, liveness must stay up, a new write must receive 503 and no application pod may restart. The test retries both identities after reconnection. It also reconnects through a read-only role default on the same primary, verifies that all five pods leave readiness, sends a direct write that must return 503 and checks one effect when the same key is retried after recovery. This exercises the admission guard without simulating a replicated database failover.

| Paused operation | Required result |
| --- | --- |
| Before the pricing output commits | Two attempts, one committed output |
| After adding sales but before the receipt commits | Two attempts, one sale |
| After commit and before deletion of the input | One business attempt, two settlement attempts |
| Planned termination with a write in progress | One attempt, acknowledged before a replacement could reclaim it |

The attempt counters use PostgreSQL sequences that advance even when the transaction rolls back. The measured counts must match the expected pattern. A lost message or a worker killed at the wrong point fails the test.

## Extend coverage

- **`--cases`** builds a reservations API incrementally from `minimal` with [ordinary Hatch commands](cases.py). It forces publication failure after a record write, checks rollback, retries CRUD mutations with ETags and verifies stock and audit fan-out. A second service orders commands by warehouse. The test scales workers to zero, kills an API during dispatch, checks only one head is queued, then kills the worker during its decision and verifies the final projection on another replica.
- **`--cases`** also exercises [HTTPS handoff](partners.py) using separate application databases, credentials and a private CA. One consumer uses [custom business code](inventory.go.example). The second uses `hatch add --deliver-http` unchanged. Each sender dies after successful remote acceptance and before local commit. The recipient must return the original result. Four attempts must produce exactly two orders.
- **`--keda`** installs a checksum-verified chart in the lab. [The scaling test](autoscale.py) uses a separate PostgreSQL login with narrow column grants and verified TLS. It waits for zero workers and verifies that unrelated and future messages leave the deployment asleep. It submits 24 orders, checks 300 units and 3,000 cents, then waits for zero again. Switching from idle to queue scaling must start a warm worker. A slow burst of 48 more orders must bring additional workers online and settle exactly 1,176 units and 11,760 cents. Shorter polling and cooldown intervals and a smaller maximum are specific to this exercise.
- **`--node-stall`** runs [a separate two-node experiment](stalled.py) after the first cluster is gone. Docker must support pausing a Linux container. A chart worker runs on its own kind node with no data mount. After its database connection enters a receipt trigger, we pause the entire worker node by its verified Docker ID. PostgreSQL finishes the statement. The test observes the open, idle transaction and checks that the sale is still invisible. The server must disconnect the stalled client, a worker on the other node must commit the original order, and the test checks that the old node is **still paused**. The first pod must then process a different order after resuming. Three attempts must produce two receipts, five units and 3,307 cents, with no pending work or dead letters.
- **`--failover`** creates [another two-node cluster](standby.py) with PostgreSQL 16 on separate volumes and nodes. A temporary replication role runs [pg_basebackup](https://www.postgresql.org/docs/16/app-pgbasebackup.html) over verified TLS. The primary waits for synchronous replay. The controller checks three simultaneous SQL barriers and confirms five inbox records, two leased inputs and one receipt on the standby. It removes the primary pod, routes clients to the still read-only standby, confirms all five application pods are unready and checks that writes get 503. It verifies the old server is absent before promotion. It then retries all three keys. Two must replay their original identities and the interrupted admission must commit once. The result must be three matching receipts, nine inbox entries, nine units and 4,040 cents. No app restarts, dead letters or queued rows are allowed. Run just this check with `python3 -B tests/kubernetes/standby.py`.

Read `primary` for the initial requested batch and `including_partner` for the final cumulative result when running all cases. `final` includes the supplemental replay, scaling and outage orders before the cross-service test. Never add cumulative totals together. `node_stall` is an independent database and two additional orders. Its failover time includes lease expiry and explicit startup of a second worker. It does not measure automatic node eviction or an availability target. The `failover` result uses a third database with three independent orders. The run reports cluster-wide worker and API kill counts separately from the primary batch.

## Interruptions

Add `--interruptions` to the main command or run **only these three tests** with `task recovery:interruptions`. Each uses an independent, single-node kind cluster and fresh data. Run any one directly with `python3 -B tests/kubernetes/<file>.py`. The real lease waits take several minutes. Read the separate `reinstall`, `repeated` and `transfers` result objects. Their order and kill counts are independent of the primary batch.

| Case | What the test interrupts | Required evidence |
| --- | --- | --- |
| [Full reinstall](reinstall.py) | Kill three workers and two APIs with five transactions or settlements paused. Remove the Helm release. Let every lease expire with zero application pods present. | Five new pod identities, six matching receipts and six traces. Of two unread HTTP replies, one submission had committed and the other had to be admitted on retry. |
| [One delivery, ten deaths](repeated.py) | Inject three SQL errors. Kill five workers after a sales increment but before commit, then five more during acknowledgement. Submit retries, changed requests and competing sales. | The original queue identity and three recorded failures persist. Nine receipt attempts and six acknowledgement attempts produce one sale of 11 units. Both APIs and aggregate counters must agree on all 21 orders. |
| [Interrupted dead-letter transfers](transfers.py) | Kill a worker while moving a failed delivery to the dead-letter queue and an API while restoring it. Race twelve operator requests through two replicas. Kill the worker acknowledging the repaired sale. | Each interrupted move preserves the source. Replay restores the exact message ID, payload and metadata once. One operator succeeds, eleven find the entry gone. One seven-unit sale remains. |

The tests use temporary SQL triggers and sequences in the lab database. PostgreSQL sequences count attempts outside rollback. The tests read the committed state from a different session and compare it with expected business changes. A delivery can outlive the configured error limit if workers keep dying before that failure is recorded. See the [operator runbook](../../docs/KUBERNETES.md#when-workers-keep-restarting).

## What this cannot demonstrate

The optional two [kind nodes](https://kind.sigs.k8s.io/docs/user/configuration/#nodes) share one Docker host. This cannot demonstrate multi-zone scheduling, CNI enforcement, automatic provider failover or disaster recovery. The standby test explicitly fences one database pod and promotes a synchronous copy. It does not simulate two competing writers or test the loss of both volumes. The test PostgreSQL role uses a short connection check interval so deliberately paused sessions detect a lost client. A real network partition can retain locks for longer. The HTTPS fixture shares one PostgreSQL server across separate application databases. It does not measure throughput or prove an arbitrary third-party API implements deduplication. Re-run the failure cases in staging with your driver settings, issuer, network policies, queue load, actual downstream contract, backup process and service-level objectives.
