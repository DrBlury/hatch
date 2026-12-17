# Hatch roadmap

[What ships in v1.0.0](docs/FEATURES.md) · [Upgrade a service](docs/UPGRADING.md) · [Run the checks](CONTRIBUTING.md) · [Test worker loss](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md)

These are proposed additions and tests, in priority order. Each item starts with a problem a service owner can reproduce today. The checks describe what would justify marking the work complete. There are no scheduled dates.

## First priority · Protect existing services

### 1. Rehearse upgrades against released projects

[`hatch diff`](docs/UPGRADING.md) compares a checkout with generated files. A recipe alone cannot reproduce a team’s domain code, migrations or old dependencies.

- Keep fixtures made with the released CLI for an HTTP service, a worker without HTTP and a shared service with subscriptions and timers. Add custom handlers, an edited support file and an application migration.
- Generate into a sibling directory with the candidate CLI. Show every change and flag manual merges. Check that the original tree, credentials and volumes stay untouched. Run both clients against the merged version.
- Restore a database with unfinished work. Retry accepted keys and complete the old jobs. Compare delivery identities, business totals, receipts and pending timers across the switch. Document the point after which rollback requires a restore.

### 2. Plan subscription changes before cutover

[Named subscriptions](docs/WORKFLOWS.md#give-each-handler-its-own-copy) persist in PostgreSQL. Removing a handler can leave a queue receiving copies. Switching a plain source to named copies requires a coordinated cutover.

- Compare the desired catalog with the database and show added, retained and orphaned queues with ready, leased, held and dead work. Explain whether new copies receive historical events.
- Exercise a cutover with an old publisher still active, then with publishers paused. Refuse an unsafe plan. Interrupt the operation and resume it without duplicate copies. Verify the untouched subscriber by checking its business totals.
- Coordinate catalog changes with [Protoflow](https://github.com/DrBlury/protoflow/tree/v1.0.0) and require a separate reviewed action for any retirement.

### 3. Prove the recovery boundary beyond one Docker host

The [kind suite](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/kubernetes/README.md) includes optional node stalls and PostgreSQL promotion. The nodes share one Docker host. A real deployment depends on its writer endpoint, durable storage and failover policy.

- Add an opt-in staging procedure for separate hosts with a network policy enforcing ingress. Record the Kubernetes, network, storage and database versions and the selected durability policy.
- Isolate a worker during a SQL increment, interrupt the HTTP response after commit and interrupt a recipient after acceptance. Reconcile every admitted ID, additive total and external outcome. Check both the replay and read-only roles.
- Exercise a fenced promotion and a backup restore separately. Measure recovery time and identify any missing acknowledged writes. Keep external delivery off after restore until affected records are reconciled.

## Next priority · Help teams bring their own clients

### 4. Show exactly what an imported contract can preserve

The [importer](docs/API_IMPORT.md#what-carries-over) supports a defined subset of OpenAPI. Extend the review with field-level migration advice and evaluate non-overlapping `oneOf` variants with [APIWeaver](https://github.com/DrBlury/apiweaver/tree/v1.0.0).

- Use a new customer-style contract with nested variants, repeated query fields and a required header. Try a valid example per variant, an invalid one and an ambiguous match. Reject unsupported rules visibly before generation.
- Compare the CLI inventory, Starter, Studio, generated validators, exported OpenAPI and running service. Check that a synthetic reply cannot be mistaken for an accepted queue write.

### 5. Separate tenant identities throughout one request

The [example bearer token](docs/KUBERNETES.md) represents a single application principal. [Operator sign-in](docs/OIDC.md) protects operations separately.

- Prototype an application authorization hook and tenant-scoped keys for admission, record access, receipts and workflow state. Require a migration plan for old keys.
- Use two principals with identical request keys and object IDs. Prove independent writes and retries. Deny cross-tenant reads, updates and correlation lookups. Repeat after credential rotation and a worker restart.

### 6. Explain readiness with workload-specific tests

The [development stacks](docs/INTEGRATIONS.md) exercise selected adapter combinations. A Compose pass cannot predict the limits of a managed broker.

- Add opt-in tests against a managed broker and a real SNS/SQS test account. Use isolated destinations and synthetic data. Report cleanup failures and skip these jobs explicitly when credentials are absent.
- Restart during delivery, force a consumer handoff, delay acknowledgements and break connectivity. Report ordering, duplicates, readiness transitions, retry exhaustion and recovery for each transport. Keep these results separate from the shared PostgreSQL guarantees.

## Later · Manage long-lived installations

- **Retention planning.** Build on the [read-only report](docs/POSTGRES.md#6-measure-retention-without-removing-protection). Estimate growth by state type and expose dependencies between inboxes, timers, dead letters, receipts and external decisions. Test a restored copy with very late retries and confirm that the planner changes no data.
- **Capacity evidence.** Extend the [connection budget](docs/KUBERNETES.md#sizing-and-shutdown) with measured scenarios for fixed, burst and scale-to-zero workers. Record pool saturation, queue age, cold-start delay and latency during rollout. Publish the exact workload and configuration alongside results.
- **Onboarding accessibility.** Repeat the [first-request journey](https://github.com/DrBlury/hatch/blob/v1.0.0/tests/browser/onboarding.js) with keyboard-only navigation, reduced motion and a screen reader. Import a new service, correct an invalid field, change a busy port and locate the first handler result. Record where focus moves and whether errors are announced.

## How to close an item

Link the change and a reproducible check for the same revision. List skipped environments and remaining limits. Update the [feature list](docs/FEATURES.md), relevant setup guide and generated instructions together. For changes shared with Protoflow or APIWeaver, record all module versions and rerun a generated service with the published dependencies.
