"""Opt-in scale-to-zero exercise with a separate read-only database role."""

import hashlib

from cluster import NS, until

VERSION = "2.21.0"
SHA256 = "a7da56bf41a33dad9d2fc82a6fdecee552fff947d80bf1e1dbcf4db0f9e26dee"


def install(lab):
    lab.guard()
    assert lab.sql("SELECT has_column_privilege('scaler','protoflow.messages','status','SELECT')") == "t"
    lab.kube("create", "namespace", "keda")
    lab.kube("create", "configmap", "database-ca", "--from-file=ca.crt", ns="keda")
    folder = lab.root / "charts"
    folder.mkdir(exist_ok=True)
    package = folder / f"keda-{VERSION}.tgz"
    if not package.exists():
        lab.run("helm", "pull", "keda", "--repo", "https://kedacore.github.io/charts",
                "--version", VERSION, "--destination", folder)
    if hashlib.sha256(package.read_bytes()).hexdigest() != SHA256:
        raise RuntimeError("unexpected KEDA chart checksum")
    lab.run("helm", "install", "keda", package, "--namespace", "keda", "--kube-context", lab.context,
            "--set", f"watchNamespace={NS},image.pullPolicy=IfNotPresent",
            "--set", "volumes.keda.extraVolumes[0].name=ca,volumes.keda.extraVolumes[0].configMap.name=database-ca",
            "--set", "volumes.keda.extraVolumeMounts[0].name=ca,volumes.keda.extraVolumeMounts[0].mountPath=/etc/hatch/db,volumes.keda.extraVolumeMounts[0].readOnly=true",
            "--wait", "--timeout=240s", timeout=275)
    until("KEDA metrics API", lambda: "True" in lab.kube(
        "get", "apiservice/v1beta1.external.metrics.k8s.io", "-o", "jsonpath={.status.conditions[?(@.type=='Available')].status}"))


def ignored_backlog(lab):
    """Neither an unrelated consumer nor a future retry should wake a pod."""
    from client import pods
    import time

    lab.guard()
    lab.sql("""
        INSERT INTO protoflow.messages(uuid,topic,payload,available_at)
        VALUES ('test-remote','other.team','{}',now()),
               ('test-future','orders.created','{}',now()+interval '1 hour');
    """)
    # Observe multiple complete test polling intervals, then delete only
    # these two synthetic rows. The primary ledger is always real traffic.
    deadline = time.monotonic() + 16
    while time.monotonic() < deadline:
        assert not pods(lab, "worker"), "unrelated or delayed work woke a worker"
        time.sleep(1)
    assert lab.sql("""
        WITH removed AS (
          DELETE FROM protoflow.messages WHERE uuid IN ('test-remote','test-future')
          AND locked_until IS NULL AND retry_count = 0 RETURNING *
        ) SELECT count(*) FROM removed
    """) == "2"
    assert lab.sql("SELECT has_column_privilege('scaler','protoflow.messages','payload','SELECT')") == "f"
    print("Other services' work and delayed retries did not wake a worker", flush=True)


def warm_burst(lab):
    """Verify the cold to warm transition and horizontal scale-out under real work."""
    from client import apis, pods, ready_pods
    from proof import drained, ledger_entry

    lab.guard()
    print("Switching an idle deployment to the warm queue profile", flush=True)
    lab.helm("queue", extra=("--set", "worker.scaling.pollingSeconds=5,worker.scaling.messagesPerWorker=2,worker.scaling.maxReplicas=4"))
    ready_pods(lab, "worker", 1)
    # Keep one worker busy long enough to span at least one HPA sync.
    # Distinct SKUs avoid a shared hot row serializing the consumer pool.
    lab.sql("""
        CREATE FUNCTION slow_burst() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
          IF convert_from(NEW.data,'UTF8')::jsonb->>'sku' LIKE 'burst-%' THEN
            PERFORM pg_sleep(2);
          END IF;
          RETURN NEW;
        END $$;
        CREATE TRIGGER warm_burst BEFORE INSERT ON hatch_receipts
          FOR EACH ROW EXECUTE FUNCTION slow_burst();
    """)
    expected = []
    with apis(lab) as clients:
        for i in range(48):
            key = "burst-" + str(i)
            body = {"sku": key, "quantity": i + 1, "unit_price_cents": 10}
            order_id, submission, replay = clients[i % 2].submit(key, body)
            assert not replay
            expected.append(ledger_entry(order_id, submission, body))

    def scaled():
        workers = [p for p in pods(lab, "worker") if not p["metadata"].get("deletionTimestamp")]
        assert len(workers) <= 4, "scaled above the configured maximum"
        ready = sum(any(c.get("ready") for c in p["status"].get("containerStatuses", []))
                    for p in workers)
        return ready if ready >= 2 and not drained(lab) else False

    count = until("additional ready workers while the backlog is nonempty", scaled, 100)
    until("warm workers to settle the burst", lambda: drained(lab), 180)
    assert lab.sql("""
        SELECT sum(orders),sum(units),sum(cents) FROM hatch_sales WHERE sku LIKE 'burst-%'
    """) == "48|1176|11760"
    lab.sql("DROP TRIGGER warm_burst ON hatch_receipts; DROP FUNCTION slow_burst()")
    print(f"Observed {count} healthy workers under load after one warm worker. All 48 writes settled", flush=True)
    lab.helm("fixed")
    ready_pods(lab, "worker", 3)
    return expected, count


def scale_to_zero(lab):
    from client import apis, pods
    from proof import drained, ledger_entry
    import json
    import time

    print("Checking KEDA scale-to-zero and automatic wakeup", flush=True)
    lab.helm("idle", extra=("--set", "worker.scaling.cooldownSeconds=30,worker.scaling.pollingSeconds=5,worker.scaling.messagesPerWorker=2,worker.scaling.maxReplicas=4"))

    def active():
        status = json.loads(lab.kube("get", "scaledobject", "shop-worker", "-o", "json"))["status"]
        return any(item["type"] == "Ready" and item["status"] == "True" for item in status.get("conditions", []))

    until("ready PostgreSQL scaler", active, 120)
    until("all workers to scale down", lambda: not pods(lab, "worker"), 210, 2)
    assert lab.sql("SELECT has_table_privilege('scaler','protoflow.inbox','SELECT')") == "f"
    ignored_backlog(lab)
    print("Worker count reached zero. Sending new orders", flush=True)
    expected = []
    start = time.monotonic()
    with apis(lab) as clients:
        for i in range(24):
            body = {"sku": "wake", "quantity": i + 1, "unit_price_cents": 10}
            key = "wake-" + str(i)
            order_id, submission, replay = clients[i % 2].submit(key, body)
            assert not replay
            expected.append(ledger_entry(order_id, submission, body))
    until("workers to return", lambda: pods(lab, "worker"), 120)
    until("all wakeup messages to settle", lambda: drained(lab), 180)
    duration = round(time.monotonic() - start, 1)
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='wake'") == "24|300|3000"
    assert lab.sql("""SELECT bool_and(s.ssl) FROM pg_stat_activity a
                      JOIN pg_stat_ssl s USING(pid) WHERE a.usename='scaler'""") == "t"
    until("workers to cool down again", lambda: not pods(lab, "worker"), 210, 2)
    print("KEDA drained a new batch and returned to zero", flush=True)
    return expected, duration
