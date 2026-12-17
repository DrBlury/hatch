# Let teams work independently and wait for their replies

For a working example, [build the settlement service](../examples/settlement/README.md). It starts with an empty project, adds an API, hands an event to two handlers and records one decision after both reply or the deadline passes. Use a shared or Kubernetes target. Every replica must use the same PostgreSQL service database.

| What has to happen? | Choose | Why |
| --- | --- | --- |
| Any available worker can take a job | One handler, multiple worker replicas | The workers compete for one queue entry |
| Audit and billing each need the event | One named subscription per handler | Each has its own delivery ID, inbox, retries, holds and dead letters |
| One handler needs to listen on several topics | Multiple `--consume` values | Route on `protoflow.InputTopic(ctx)` |
| A decision needs multiple replies | `--with-workflows` and a join | Store the parts and serialize the decision with the deadline |
| A reminder can move, stop or repeat | `--with-workflows` and a timer | Keep the next firing across worker replacement |
| Each warehouse must apply changes in order | [Scoped command journal](SCENARIOS.md) | Concurrent workers alone cannot guarantee completion order |

## Give each handler its own copy

```sh
hatch init clearing --template minimal --target shared --with-workflows
cd clearing
hatch add Verify --type json --consume payments.authorized \
  --subscription billing --publish billing.confirmed
hatch add Record --type json --consume payments.authorized \
  --subscription audit --publish audit.confirmed
hatch events --check
hatch try payments.authorized --data '{"reference":"shp-701","cents":1300}'
```

Choose **Independent copy** in Studio or give the handler a subscription name in the terminal. Leave the field empty for ordinary worker competition. Give every handler on the same logical topic a different name. The sample handlers forward the input. Supply your business checks and a producer before deploying. Subscriptions work without enabling timers.

Publish once to `payments.authorized`. A committed publish writes both copies together. Failed billing attempts leave audit free to progress. For permissions, alerts, [review](QUEUES.md), [external deliveries](DESTINATIONS.md) and scaling, look for the actual queues `payments.authorized.pfsub.billing` and `payments.authorized.pfsub.audit`. Their IDs differ. Metadata preserves `pf_source_id`, `pf_source_topic` and `pf_subscription`. Keep a correlation ID for the wider operation. Inspect `x-hatch-subscriptions` in the generated AsyncAPI document. The plain publisher address remains the logical topic.

Use up to 64 names per source. Each name has 1–63 characters. Start with a lowercase ASCII letter and use only lowercase ASCII letters, digits, underscores and hyphens. Keep the final address within 255 bytes. Leave `pfsub` and the `pf.clock.` prefix to Protoflow. Treat the names as persisted data. Replicas share CPU, database pools and connection limits. One saturated resource can still delay both handlers.

**Plan the cutover.** Pause writers. Drain and resolve plain deliveries and their dead letters before activating subscriptions. Run [preflight](POSTGRES.md#4-check-the-actual-target). Start the new consumers, verify the catalog, then resume publishers that understand subscriptions. Every publisher must use the same catalog. New names receive future publications only. Removing a name from a recipe leaves its persisted subscription active and copies can accumulate. Keep the consumer until a reviewed database migration retires the subscription. There is no automatic history backfill.

## Wait for two replies

In guided Studio, expand **Timers and crash recovery** and check **Wait for several replies or schedule future work**. In the full builder, select **Timers and joins**. The CLI flag is `--with-workflows`. Hatch wires `logic.Workflows` and passes `flow *protoflow.Workflows` to the generated handlers. The dedicated `pf.clock.<scope>` input is included in the chart. The scope comes from the service name. Changing names or disabling the clock while work is pending can orphan deadlines. Keep a worker available or configure scale-up on due messages. Give operators permission to review the clock topic too.

In an admission or delivery transaction, start the join **before dispatch**. Pass the original `ctx`, choose a stable ID and deadline, and return errors to the caller. Include the authenticated tenant in the business identity when applicable.

```go
_, err := flow.StartJoin(ctx, protoflow.JoinPlan{
    ID: orderID, Inputs: []string{"billing", "audit"}, Deadline: deadline,
    OnComplete: "payments.ready", OnExpire: "payments.expired",
})
if err != nil {
    return nil, err
}
// Return the dispatch message from the same handler.
```

In each reply handler record its own part, for example `_, err := flow.Arrive(ctx, orderID, "billing", json.RawMessage("1300"))`. Return that error so a failed decision rolls back. Choose 2–64 input names. Each part accepts up to 64 KiB of UTF-8 JSON. An identical part is harmless. Whitespace is ignored, but key order, string escapes and number spelling matter. A conflicting value requires investigation.

Consume both output topics. The `protoflow.JoinResult` includes the ID, state, received parts and missing input names. Database time under a row lock determines the winner. A late reply can trigger expiry and cannot reverse a terminal decision. Completion only records receipt of all parts. Check amounts, authorization and any required compensation in your own handler. For working code see [begin](../examples/settlement/begin.go.example), [collect](../examples/settlement/collect.go.example) and [decide](../examples/settlement/decide.go.example).

## Move or stop a reminder

```go
s, err := flow.Schedule(ctx, protoflow.Timer{
    ID: "report:warehouse-7", Topic: "reports.generate",
    Payload: []byte(`{"warehouse":7}`), DueAt: first, Every: time.Hour,
})
if err != nil {
    return err
}
```

Add a consumer for `reports.generate`. To change the schedule later, inspect `s, err := flow.Status(ctx, id)`. Check the error before using `s.Revision`. Call `flow.Reschedule(ctx, id, s.Revision, replacement, 2*time.Hour)` or `flow.Cancel(ctx, id, s.Revision)`. A stale revision means another operation won. Reload and review its result. Cancellation cannot recall a message already published.

- With `Every: 0` the timer fires once. Fixed intervals from one second to 366 days skip missed periods after one catch-up firing. There is no cron or timezone calendar. Allow for worker startup, polling, downtime and execution delays.
- Use one unique ID per operation within the scope. Reusing the ID with its original definition returns its state. Changing the definition under that ID conflicts. Store a stable business reference and avoid recomputing a new deadline on a retry.
- A call outside the original transaction commits separately. Keep the business write, the decision and its queued consequences together. A remote payment still requires [receiver cooperation](DESTINATIONS.md).
- `hatch try` runs an isolated preview with `flow == nil`. Guard it explicitly. It can show the independent routes. Only a live PostgreSQL test exercises deduplication, clocks and restart recovery.

See [Protoflow’s workflow reference](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/workflows.md) for timer limits, revision handling, message metadata and the underlying tests.
