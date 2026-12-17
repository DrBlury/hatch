# Run replaceable workers

[Hatch](../README.md) · [Choose a stack](FEATURES.md) · [Run the fault tests](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) · [How Protoflow commits work](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/transactional-workers.md)

If a pod disappears during a write, the replacement needs two pieces of information. **What work is still owed? Which changes already committed?** The shared and Kubernetes targets keep both answers in the same PostgreSQL database as the application data. Any healthy replica with the same configuration can take over. The application pods need no persistent volume.

## Choose a target

| What do you need to survive? | Choose | What you operate |
| --- | --- | --- |
| A local demonstration or just records on this machine | `--target local` or a local profile | Choose storage and transport separately. SQLite records can survive while the in-process queue disappears. |
| A restart, a lost response or competing processes | `--target shared` | PostgreSQL, the app and one or more worker processes. Compose supplies a development database. |
| Pod deletion, rescheduling and rolling deployments | `--target kubernetes` | The same shared transactions plus a Helm chart. Bring a suitable cluster, registry, durable PostgreSQL and credentials. |

Run `hatch studio`, start with your own JSON request and answer **Where will the service run?** For a first cluster use **Steady or unsure**. Choose **Bursts of work** if KEDA is already available and the first job must start promptly. Choose **Long quiet periods** only when a cold start is acceptable. Keep the read-only dashboard unless your operators have a replay procedure. The form shows connection requirements and the consequences of each choice.

A target selects a delivery model. A [profile](SETUP.md) preselects local dependencies. Selecting PostgreSQL as both broker and application database in a local recipe still leaves two independent roles and connections. Select a shared target explicitly for atomic writes. Use the local target for independently operated Kafka, JetStream and other transports. Each needs its own delivery and recovery design.

## Try it on your computer first

This uses the orders starter, two handlers and a local PostgreSQL dependency. It neither contacts a Kubernetes cluster nor installs KEDA.

```sh
hatch init shop --target kubernetes
cd shop
hatch cluster
hatch dev --deps
```

In a second terminal inside `shop`, run the following command twice without changing it.

```sh
hatch request POST /orders --key order-4711 --wait -i \
  -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
```

Expect the same receipt for **3,897 cents**, the same `Hatch-Submission-ID` and `Idempotency-Replayed: true` on the second response. Change the quantity with that key and expect 409. Stop the service and run it again with the same database. Repeat the original request. A new key means a **new order**. Use `hatch receipt` with the returned location if only the outcome is missing.

Run `hatch config` for local addresses, `hatch validate --verbose` for the active role and pool sizes and `hatch contracts --live` to check the served contracts. `hatch down` stops the Compose stack and leaves the development volumes. Local test data and tokens never need to be copied into a cluster.

## Start with a real interface

This creates a reservation API from scratch. Change the fields to match the caller. For an existing request, you can also [import a redacted example](STUDIO.md#use-a-request-from-your-app). Choose the target before adding any optional integrations.

```sh
hatch init reservations --template minimal --with-api --target kubernetes
cd reservations
hatch api add-resource Reservation --path /reservations \
  --properties 'dock:string:required:nonblank,packages:uint32:required:min=1' --publish booked
hatch add Relay --type json --consume booked,amended --publish stock,audit
hatch add Inventory --type json --consume stock
hatch add Audit --type json --consume audit
hatch contracts
hatch dev --deps
```

```sh
hatch request POST /reservations --key booking-01 -i -d '{"dock":"A","packages":5}'
```

Creating a reservation inserts the record, the saved response and a `booked` message together. `amended` is a second possible input, available for another publisher. The relay forwards each input to **both** destinations. The default destination handlers log until you give them business logic. A competing replica shares each input. A second independent subscription needs a different topic. All outputs of one attempt are enqueued together. Each downstream consumer completes in its own transaction and can finish independently.

For a service with no public HTTP listener, use `--template worker` or add inputs to `minimal` without `--with-api`. Arrange a producer that writes to the same Protoflow queue. For separate service databases, use an authenticated interface such as [HTTPS delivery](#call-another-service). An unused output waits in PostgreSQL until someone consumes it. It cannot wake this service's workers unless registered here.

## What commits together

```mermaid
flowchart LR
  Client -->|same key on retry| API
  API -->|commit admission| DB[(PostgreSQL)]
  DB -->|lease input| Worker
  Worker -->|commit inbox + business SQL + outputs| DB
  Worker -.->|acknowledge after commit| DB
  DB -->|retry expired lease| Replacement
  Replacement -->|check inbox| DB
```

1. **Admission.** Authenticate, validate and send exactly one `Idempotency-Key` on writes marked in OpenAPI. Use 1–128 characters, starting with an ASCII letter or digit, then letters, digits, dot, underscore, colon or hyphen. Persist the key on the client **before** the first attempt. On a timeout or 503, retry the same method, request URI including query, content type, preconditions, declared request headers and body bytes with that key. Changing whitespace can change the fingerprint. A 409 requires investigating the original request. Avoid generating a new key just to clear the error.
2. **Execution.** Each worker leases one input at a time per polling loop. The transactional inbox serializes attempts by topic and message UUID and checks the payload fingerprint. Return all outputs and propagate failures. The PostgreSQL queue is also the outbox. Committed rows become visible to pollers without a separate publish step.
3. **Settlement.** A worker acknowledges only after commit. If it dies first, a lease can expire. A new worker executes the rolled-back attempt or skips the committed callback. The default lease is 30 seconds with renewal. Recovery can take longer if a database session holds a lock, a worker is unavailable or a retry is scheduled.
4. **Outcome.** An HTTP 202 confirms admission. Check the receipt or authoritative state for completion. An event trace is diagnostic and may expire. Multiple workers can finish out of order. Use a [command scenario](SCENARIOS.md) for per-scope ordering, rejection handling and durable decisions.

The guarantee is **at-least-once attempts and at most one committed set of participating SQL effects per retained identity**. Successful completion still requires working handlers, durable storage and recovery of any dead letters. A fresh message UUID is new work. Use a unique domain identifier at the business layer too, for example a payment provider's charge ID. Correlation IDs are for tracing.

### When a worker freezes

A lease can expire while an open SQL transaction still holds the inbox entry or a business row. Waiting for the old process to release its locks can block a replacement indefinitely. In a shared or Kubernetes service PostgreSQL enforces two [transaction-local limits](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/transactional-workers.md#a-frozen-worker-can-still-hold-locks) for API admissions, transactional handlers, the relay and command admission.

| Helm value | Local setting | Default | Why it matters |
| --- | --- | --- | --- |
| `transactions.statementSeconds` | `PROTOFLOW_POSTGRES_STATEMENT_SECONDS` | 15 | One statement, including lock waits. A query that hangs aborts. Return its error so work can retry. |
| `transactions.idleSeconds` | `PROTOFLOW_POSTGRES_IDLE_SECONDS` | 15 | Waiting for the next statement in a transaction. If a node stops responding, the database terminates that session and releases its locks. |

Use whole seconds from 1 to 86,400. A stricter server limit still applies. These settings do not cap a series of short statements, stop application code, or protect calls outside the transaction. Apply separate deadlines and pass the supplied context. Keep outbound calls shorter than the idle period. For long work, commit small durable steps. Raising a limit can delay takeover and exceed the 35-second drain window. Use `hatch validate --verbose` for local settings and inspect the deployed chart values separately.

### Put your code inside the transaction

Use the handler's context and `github.com/drblury/protoflow/transport/postgres`. For example, an inventory operation against a table you own can use this pattern.

```go
func reserve(ctx context.Context, sku string, quantity int64) error {
    tx, ok := postgres.Tx(ctx)
    if !ok {
        return errors.New("reservation requires a transactional worker")
    }
    result, err := tx.ExecContext(ctx,
        "UPDATE stock SET available = available - $1 WHERE sku = $2 AND $1 > 0 AND available >= $1",
        quantity, sku)
    if err != nil {
        return err
    }
    affected, err := result.RowsAffected()
    if err != nil {
        return err
    }
    if affected != 1 {
        return errors.New("reservation needs review")
    }
    return nil
}
```

Return an error to roll back the attempt. For a normal business rejection, consider a recorded rejection event or a command decision instead of repeated retries. Keep transactions short. Never pass the transaction to a goroutine that could outlive the handler. Opening another database connection, using an in-memory cache or calling a separate store bypasses the transaction. `hatch try` tests isolated routing on a channel. It has no production transaction. Use a real test database to test this code.

### Call another service

For new integrations, use [named HTTPS recipients](DESTINATIONS.md). Each can have a separate Secret, TLS trust and payload mapping. Use one subscription per independent recipient on a shared input. The default `review` policy pauses uncertain sends. Inspect them under **Deliveries** in the protected Protoflow dashboard, or use `hatch deliveries` with a read key. Automatic retries require the recipient to deduplicate.

#### Shared idempotent endpoint

```sh
hatch api add-endpoint Ship --method post --path /ship --request-body --publish shipping.direct
hatch add ShipOrder --consume shipping.direct --deliver-http
```

A dedicated terminal handler consumes one JSON object and POSTs it to the configured HTTPS API. This keeps the original admission independent of recipient availability. Review the payload first. The default sends the full object, at most 1 MiB, has a five-second timeout and refuses redirects. Treat a 2xx as acceptance. Non-success and ambiguous responses use the normal queue retry policy. Keep the receiver's expected schema compatible throughout the retry window.

The worker derives a stable key with `postgres.DeliveryKey`. **The recipient must store that key atomically with its effect, recognize the identical body and return the original success on retry.** A worker can die after the remote commit and before recording its local success. Without this contract, route to a reconciliation queue and review uncertain outcomes. Email, arbitrary webhooks, payouts, KV updates and object storage have no automatic duplicate protection. Never put a destination URL or token under message control.

- Set `HATCH_DELIVERY_URL` and `HATCH_DELIVERY_TOKEN` in the worker environment. The URL is HTTPS without user information, query or fragment. Supply the raw token. In development both can be absent, leaving these deliveries pending. A partial configuration fails. The built-in `hatch try` path skips the generated POST. Your own handler code can still have side effects.
- Routes using only `--deliver-http` share a single fixed endpoint and use queue retries without a delivery ledger. A named `--recipient` route can coexist with these. Preserve the target, action and projected body for outstanding messages when upgrading.
- For Kubernetes use `hatch cluster --for recipient --init FILE` outside the checkout, fill the two provider values and run `hatch cluster --for recipient --check FILE`. Supply them as `hatch-recipient`, or change `worker.deliverySecret`. Only worker containers get them. For a private CA set `worker.deliveryCA` to a ConfigMap with key `ca.crt`. Restrict egress.

## Install the chart

Open **`deploy/README.md` in your generated service** for the exact keys, commands, chart values and rollback instructions. Review the intended context and namespace before issuing any `kubectl` or `helm` command. Hatch does not access Kubernetes when generating or checking files.

1. Choose a database dedicated to one service and environment. Use durable commits, backups, restore tests and a failover policy that meets your allowed data loss. Use a separate migration login for a reviewed upgrade, then run with limited service grants and `transactions.requireSchema: true`. The development default permits automatic migration if the runtime login has sufficient rights. A recovered standby missing an acknowledged transaction can lose work. Recover the queue, inbox, journal and business tables together.
2. Run `hatch cluster` to list required inputs and the **default** connection budget. For a limited database use `hatch cluster --budget 35 --yaml` to print the sizing changes. Merge them into your rollout values. Use a secret manager or `hatch cluster --init FILE` with a new path in a private directory outside the service. Hatch generates independent random application keys. Supply actual provider values yourself. Run `hatch cluster --check FILE` before creating the Secret. It checks syntax offline. Verify network access, grants and trust separately. Use `--json` for a value-free description.
3. Set one verified `DATABASE_URL` across replicas. Use `postgres://user:password@db.example.org:5432/shop?sslmode=verify-full` with real, percent-encoded credentials. Omit `POSTGRES_URL`. For a private issuing CA set `databaseCA` to a ConfigMap with key `ca.crt` and include `&sslrootcert=/etc/hatch/db/ca.crt` in the URL. Keep the scaler and recipient credentials separate from the application Secret.
4. Build and push an image for your nodes. Prefer an immutable `image.digest`. Set `image.repository` and either a digest or an explicit release tag. Inspect `helm template`, then install into an existing dedicated namespace. For a new database select `worker.scaling.mode=fixed` on the initial install. Verify startup, access, probes, a repeated write and the expected business result.
5. For automatic scaling, install KEDA separately. Grant a different login CONNECT, USAGE on `protoflow` and SELECT on just `status, topic, available_at` of `protoflow.messages`. Prepare `hatch-scaler` with `hatch cluster --for scaler` and its `KEDA_DATABASE_URL`. Provide the operator its own network path and CA trust. Upgrade to the requested mode. Check the ScaledObject, HPA and behavior under load. Keep image, TLS and other settings on the upgrade.

**Before installing**, follow [the database rollout guide](POSTGRES.md). Run `hatch cluster migrate` with a private migration file. Print grants with `hatch cluster grants --role orders_app`. Verify the selected runtime login and namespace with `hatch cluster preflight --context staging --namespace orders --service-file ../service.env --values ../staging.yaml`. Add `--ca` for a private root and `--scaler-file` for KEDA. Include the actual image reference in the values file. Confirm the Secret values separately. Preflight sees required key names. It cannot verify the actual network path from a future pod.

### When the database primary changes

A replacement worker can recover only what survived in PostgreSQL. Decide how much acknowledged work the business can afford to lose. If that amount is zero for a primary failure, require a database service with synchronous durable copies across the failure domains you care about. Test it under load. A promotion of a lagging asynchronous replica can lose both accepted work and the keys that prevent reapplying earlier work.

- Use the provider's **writer endpoint** with hostname verification and one logical database. Confirm how existing sessions are retired during a switch. Check both the queue and application connection pools. A standby can answer a ping while rejecting every write. Liveness stays up, readiness must fail and clients should retry with the **original key and bytes**.
- Make the previous writer unable to accept writes before another writer takes over. The [database operator must control failover](https://www.postgresql.org/docs/16/warm-standby-failover.html). Hatch neither promotes a server nor arbitrates between conflicting primaries.
- Confirm what a commit means in your configuration. Our lab uses a [synchronous standby](https://www.postgresql.org/docs/16/warm-standby.html#SYNCHRONOUS-REPLICATION) and [`remote_apply`](https://www.postgresql.org/docs/16/runtime-config-wal.html#GUC-SYNCHRONOUS-COMMIT) to wait for replay on that standby. Waiting for replication adds latency and can block writes if the required copy is unavailable. Only the test database selects these settings. Test write timeouts and ambiguous responses too.
- After promotion compare accepted IDs, actual quantities, financial totals, the queue, dead letters and downstream confirmations. Check new writes as well as retries. Re-establish redundancy. Keep separate backups and test restoration of all tables together.

### Sizing and shutdown

| Chart defaults | Why | What to check |
| --- | --- | --- |
| 2 API replicas where needed | One can accept work while another restarts | `HATCH_ROLE=api` binds the HTTP listener and publishes. Scenario APIs also relay accepted commands. |
| 3 fixed workers when inputs exist | Parallelism through a rollout without a cluster operator | `HATCH_ROLE=worker` consumes. `all` is the development default. No handler means no worker deployment. |
| `queue` 1–8 or `idle` 0–8 | Keep one warm for bursts or save idle capacity | Poll every 10 s, target 50 due rows per worker and use a 120 s cooldown. The HPA, scheduling, image pulls and application startup affect real timing. |
| 3 application and 5 queue connections per pod | Bound pressure on PostgreSQL. Two queue connections are outside the transaction slot limit. | Set `connections.application` and `connections.queue`. Check the plan below. |
| 100m CPU and 96 MiB requested per container, 1 CPU and 384 MiB limits | A starting point for the generated workload | Measure CPU throttling, latency and memory, especially for large messages and many topics. |
| 60 s termination grace, bounded drain | Stop admission and allow active work to settle. A hard kill has no drain. | Use timeouts on downstream calls. Keep handlers short. Exercise long jobs and verify retry safety. |
| Internal port 9090 | `/healthz` checks liveness. `/readyz` checks the queue and application pools for a writable primary, plus the configured KV store. Already started pods can wait out a database outage. | Limit metrics and probe access. Monitor actual consumer progress separately. |

Each new database transaction checks its connection before entering your code. Read-only sessions and servers in recovery reject new admissions even on a direct pod connection. Keep the primary endpoint and grants correct. A green check cannot predict a network partition, a full disk or the outcome of a later commit. Retry an uncertain write using the original key, path, body and preconditions. New pods need a reachable writable database to initialize and may restart until it returns.

The default two APIs and three workers can open **40** application and queue connections in total. At eight workers the budget reaches **80**. Reserve up to another 16 for a surge pod in each deployment, plus room for terminating pods, the scaler, monitoring, maintenance and failover. Worker-only and API-only layouts have smaller budgets. Changed Helm values override these estimates. Reduce the cap or pools before exhausting the database.

**Fit a smaller database.** In the builder expand **Database capacity** or use these offline commands from a generated Kubernetes project.

```sh
hatch cluster --budget 64
hatch cluster --budget 64 --json
```

Enter the connections you can allocate to running and surge pods **after** reserving space for terminating pods, the scaler, other clients, maintenance and failover. With two APIs and fixed workers, 56 covers the default five pods and two surge pods. With the default KEDA cap the same service needs 96 at peak with surge. A budget of 64 yields `--set worker.scaling.maxReplicas=4` for that autoscaled chart. This ceiling still permits one warm worker or zero in idle mode.

The estimate keeps the default pools when possible. For tighter budgets it tries the minimum pools of two application and three queue connections per pod. That leaves one concurrent queue transaction per pod. It protects two replica slots per active deployment at peak. If even that will not fit, `fits` is false and no override is offered. A proposal with a smaller pool or worker cap deserves a load test. Review the `--set` fragment with your normal Helm arguments. The calculator only models the original chart defaults. It neither edits the recipe nor inspects custom Helm values, PostgreSQL or your cluster.

The [KEDA PostgreSQL scaler](https://keda.sh/docs/2.21/scalers/postgresql/) uses the chart's `_inputs.tpl` query. It counts due pending rows including active claims for **registered inputs only**. Delayed retries count when due. Dead letters never trigger scale-up. After changing handlers review that query. Hatch refreshes the generated version during edits if it is unmodified. Keep custom queries in sync with the real subscribers. A worker-only deployment at zero needs another way to monitor dead letters and a way to start a pod for operator access.

Fixed deployments with multiple replicas have a disruption budget of one available pod. Rolling updates use zero unavailable and one surge. Host and zone spreading are preferences. Neither guarantees surviving a node or zone failure. For stricter availability set your own placement, capacity and disruption policies. Keep consumers compatible with messages written by both versions throughout the rollout.

### Protect the service

- The API defaults to ClusterIP HTTP on port 8080. Protect bearer traffic in transit with a trusted gateway or mesh, or mount a `kubernetes.io/tls` Secret using `api.tlsSecret`. This enables HTTPS directly on port 8080. Use the service hostname in the certificate. Restart affected pods after rotating secrets and certificates.
- Application keys, read keys and optional replay keys are different. The chart keeps the application bearer and TLS key out of workers. When an API exists both static operations keys stay on API pods. The dashboard listens on loopback by default. Grant port-forward access carefully. For [OIDC operator accounts](OIDC.md) omit the static keys and use explicit service and topic permissions. Only this mode supports a dedicated private HTTPS proxy for the console. Metrics, probes, documentation and some dashboard counters are unauthenticated. Keep those listeners private.
- Pods run without root, a writable root filesystem or an automatic service-account token. Ingress isolation requires a CNI enforcing NetworkPolicy. Same-namespace callers can reach application and probe ports. `networkPolicy.allowNamespaces` permits additional API callers. Provide your own egress restrictions, registry policy, RBAC, TLS, alerting and backup jobs.
- The example bearer token represents **one principal**. Before adding tenants, enforce authorization on routes, scopes and record IDs, and include the authenticated tenant and caller in the idempotency scope. Keep untrusted data and credentials out of correlation IDs. Protect database snapshots, request results, dead-letter bodies and business payloads.
- Developer tools are Compose services. The chart installs no database, broker, KV server, KEDA operator, TLS issuer, public ingress or observability stack. A selected external store still needs real credentials and its own privacy and recovery controls.

## Observe, retry and restore

For a release named `shop` with static operations keys, use the context and namespace from installation. Run `kubectl --context "$CONTEXT" -n "$NS" port-forward deployment/shop-api 8081:8081`. For a worker-only deployment forward `shop-worker`. Open `http://127.0.0.1:8081`, unlock **Live flow** with the read key and look up the **original** submission ID. The shared, bounded history retains approximately 65,536 activity rows with up to 512 matches per query. Instance names show which pod observed a message. The activity window can expire or miss an event during a crash. Confirm the outcome in the business ledger. With [OIDC](OIDC.md), use the registered HTTPS origin for sign-in. For local services use [trace](TRACE.md) and [the queue console](QUEUES.md).

Start with a read-only database role to monitor growing queues without selecting bodies.

```sql
SELECT topic, count(*) AS pending, min(created_at) AS oldest_unsettled
  FROM protoflow.messages WHERE status = 'pending' GROUP BY topic;
SELECT original_topic, count(*) AS failed, min(failed_at) AS oldest_failure
  FROM protoflow.dead_letter_queue GROUP BY original_topic;
```

Alert on the age of unsettled work, repeated failures, old pending commands, lost readiness, scaler errors, pool saturation, backups and storage growth. Do not grant the monitoring queries' extra privileges to the scaler. Check your downstream system separately.

| Symptom | First action |
| --- | --- |
| No reply or 503 while writing | Keep the original key, inspect storage and retry the identical request after recovery. |
| 202 with no receipt | Check readiness, the expected subscription, outstanding leases, due times, scaler and dead letters. |
| Only one scope is stuck | Find its oldest unresolved command. The journal holds later commands until a decision commits. Recover the original delivery. |
| Worker cannot start | Verify required Secret keys, TLS chain and hostname, grants, the database connection budget and any destination configuration. |
| Extra deliveries with a single receipt | Compare the additive business totals and outgoing identities too. A receipt upsert alone cannot prove deduplication. |

### When workers keep restarting

**Four delivery attempts can involve more than four workers.** The default has no extra inline retries. PostgreSQL records a retry when a handler reports a retryable failure and the queue saves that result. Losing the process in the middle leaves a lease. After expiry another worker can take over at the previous failure count. For example, after three recorded failures the last attempt can survive several pod replacements. With the default observation policy, a crash loop can keep a message pending indefinitely, even with no dead letters. `hatch interruptions` and the **Interruptions** view show losses separately. The [hold and alert runbook](QUEUES.md#when-a-worker-keeps-disappearing) explains how to pause a single reviewed delivery, release it after repair or enable automatic holds.

1. Load `ops/queue-alerts.yml` in your Prometheus instance. Alert on restarts and the oldest unsettled message. Compare the topic and original submission ID across pods. Check for blocked database sessions, resource limits, a failed rollout or one input that consistently terminates the worker.
2. Pause the faulty deployment or return to a compatible image. Coordinate with the autoscaler if enabled. Keep the queue, inbox, application state and credentials. Fix the cause before restoring capacity. A deployment rollback cannot undo a remote effect.
3. Check receipts, totals and each downstream outcome. An expired lease allows recovery automatically. A new request key or a copied message with a fresh ID can create a **new** business action.

### When a delivery reaches the dead-letter queue

Leave poison forwarding off. Check the original error and any external effect before replay. With `--operations replay`, use the separate operator key to requeue **one reviewed entry**. A committed replay preserves the delivery identity and resets the queue failure count. Never purge a pending command’s dead letter.

| What the operator sees | What to do next |
| --- | --- |
| 403 | Use authorized operator access. The read key can inspect the failure only. |
| 412 | Refresh the entry and review its current revision before acting. |
| 404 or a lost response | Another operator may have replayed it, or the operation may have committed before the connection failed. Check the original identity in the queue, flow and business ledger. |
| Replayed | Follow the original submission ID until the expected effects appear. A successful replay response means the item returned to the queue. Processing can still fail. |

A failed transfer to either queue rolls back the move in PostgreSQL. If a pod disappears during a move, inspect both queues and the committed result before attempting further recovery. The optional activity history can miss the final event at this boundary.

Use [the read-only retention preview](POSTGRES.md#6-measure-retention-without-removing-protection) to count protected identities and outstanding work. The inbox has no automatic expiry. Keep entries, cached results and command history longer than the longest client retry, dead-letter, backup and recovery horizon. Include storage growth and privacy requirements in your retention plan. Early deletion or restoring only part of the database removes protection. Plan and test migrations before changing queue identity, idempotency scope, payload schema or recipient.

## Reproduce the failure tests

Use `task recovery:interruptions` for [seven tests of repeated failures](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md#interruptions). They replace every application pod, kill ten workers on a single delivery, verify automatic holds and interrupted dead-letter moves, race signed operators and check [billing and audit replies across a deadline](../examples/settlement/README.md). The [imported dispatch test](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/intake.py) loses a billing reply, recovers it without a second sale and rotates the shipping credential. The commands create disposable local clusters.

Use [the recovery harness](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) for the complete exercise. It builds fresh images, starts an isolated kind cluster, stops containers at verified transaction boundaries and compares receipts, IDs and aggregate changes. It also exercises planned shutdown, database pod replacement with retained storage, read-only connections, real HTTPS retries between services and optional KEDA scaling. With KEDA enabled, unrelated or future messages must leave idle workers at zero. A new burst must start workers and settle the expected totals. Switching the same deployment to warm scaling must keep one worker and add more under load. Add `--node-stall` to pause an entire worker node with an open transaction in a second, two-node cluster. The replacement must finish on a different node before the first one resumes. Use `--failover` for a separate [synchronous standby test](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/standby.py). It interrupts an API admission, an uncommitted sales change and the acknowledgement of a committed sale at the same time. All three are checked after a controlled database promotion to an independent volume. Both nodes share a Docker host. These checks do not establish a production throughput target, automated multi-zone failover, backup quality or exactly-once behavior from an arbitrary external provider.
