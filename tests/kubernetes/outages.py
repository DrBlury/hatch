"""Exercise planned termination and loss of the backing PostgreSQL process."""
from __future__ import annotations

import json
import time

from client import Client, apis, forward, pods, ready_pods
from cluster import HERE, until
from faults import blocked
from proof import drained, ledger_entry


def barriers(lab):
    # These are test-only pauses. No handler or deployment lifecycle code
    # changes between graceful shutdown, force kill and database outage.
    lab.sql("""
        CREATE SEQUENCE drain_attempts;
        CREATE SEQUENCE outage_attempts;
        GRANT USAGE ON SEQUENCE drain_attempts,outage_attempts TO app;
        CREATE FUNCTION pause_for_maintenance() RETURNS trigger LANGUAGE plpgsql AS $$
        DECLARE item text := convert_from(NEW.data,'UTF8')::jsonb->>'sku';
        BEGIN
          IF item='planned-stop' AND nextval('drain_attempts')=1 THEN
            PERFORM pg_sleep(8);
          ELSIF item='store-restart' AND nextval('outage_attempts')=1 THEN
            PERFORM pg_sleep(70);
          END IF;
          RETURN NEW;
        END $$;
        CREATE TRIGGER maintenance BEFORE INSERT ON hatch_receipts
          FOR EACH ROW EXECUTE FUNCTION pause_for_maintenance();
    """)


def identifiers(lab):
    return {p["metadata"]["uid"]: p["status"]["containerStatuses"][0]["restartCount"]
            for role in ("api", "worker") for p in pods(lab, role)}


def drain(lab):
    lab.guard()
    barriers(lab)
    item = {"sku": "planned-stop", "quantity": 2, "unit_price_cents": 632}
    with apis(lab) as (app, _):
        order_id, submission, replay = app.submit("rolling", item)
        assert not replay
        ip, = until("active handler for graceful shutdown", lambda: blocked(lab), 30, 0.1)
        old, = [p for p in pods(lab, "worker") if p["status"]["podIP"] == ip]
        name, uid = old["metadata"]["name"], old["metadata"]["uid"]
        assert old["spec"]["nodeName"] == lab.node and name.startswith("shop-worker-")
        assert ip in blocked(lab)
        start = time.monotonic()
        lab.kube("delete", "pod", name, "--wait=false")
        # A dropped ACK would leave a 30-second lease. Verify completion
        # while it is still too early for a replacement to take it over.
        until("graceful settlement", lambda: drained(lab), 22, 0.4)
        seconds = round(time.monotonic() - start, 1)
    assert uid not in {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3)}
    assert lab.sql("SELECT last_value FROM drain_attempts") == "1"
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='planned-stop'") == "1|2|1264"
    print("SIGTERM drained a live write and its acknowledgement before lease expiry", flush=True)
    return {"seconds_to_settle": seconds, "handler_attempts": 1}, ledger_entry(order_id, submission, item)


def read_only(lab):
    """Reconnect through a read-only session default on a writable lab server."""
    lab.guard()
    api = ready_pods(lab, "api", 2)[0]["metadata"]["name"]
    ready_pods(lab, "worker", 3)
    before = identifiers(lab)
    assert len(before) == 5
    order = {"sku": "read-only", "quantity": 3, "unit_price_cents": 33}

    def fresh_connections(change):
        # Only the disposable lab role in the current orders database.
        lab.guard()
        lab.sql(f"""
            ALTER ROLE app {change};
            SELECT pg_terminate_backend(pid) FROM pg_stat_activity
             WHERE datname=current_database() AND usename='app' AND pid<>pg_backend_pid();
        """)

    with apis(lab) as (first, second), forward(lab, "pod/" + api, 9090) as port:
        probe = Client(port, "")
        assert probe.request("GET", "/readyz", attempts=1)[0] == 204
        try:
            fresh_connections("SET default_transaction_read_only = on")
            until("new read-only application sessions", lambda: int(lab.sql("""
                SELECT count(*) FROM pg_stat_activity WHERE usename='app'
            """)) >= 3, 60)
            until("read-only backend withdrawn from service", lambda: all(
                not p["status"]["containerStatuses"][0].get("ready")
                for role in ("api", "worker") for p in pods(lab, role)), 50)
            assert identifiers(lab) == before
            assert probe.request("GET", "/healthz", attempts=1)[0] == 204
            assert probe.request("GET", "/readyz", attempts=1)[0] == 503
            status, _, _ = first.request("POST", "/orders", key="read-only", body=order, attempts=1)
            assert status == 503, status
            assert lab.sql("SELECT count(*) FROM hatch_sales WHERE sku='read-only'") == "0"
        finally:
            fresh_connections("RESET default_transaction_read_only")
        ready_pods(lab, "api", 2)
        ready_pods(lab, "worker", 3)
        assert before == identifiers(lab)
        order_id, submission, replay = second.submit("read-only", order)
        assert not replay
        assert first.submit("read-only", order) == (order_id, submission, True)
    until("one write after writable primary returned", lambda: drained(lab), 90)
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='read-only'") == "1|3|99"
    print("Read-only PostgreSQL withdrew readiness, recovered one write and kept all application pods", flush=True)
    return dict(write_status=status, application_restarts=0, orders=1), ledger_entry(order_id, submission, order)


def database(lab):
    lab.guard()
    item = {"sku": "store-restart", "quantity": 3, "unit_price_cents": 179}
    other = {"sku": "after-store", "quantity": 4, "unit_price_cents": 99}
    api = ready_pods(lab, "api", 2)[0]["metadata"]["name"]
    node = json.loads(lab.kube("get", "pod", "store", "-o", "json"))
    assert node["spec"]["nodeName"] == lab.node
    uid = node["metadata"]["uid"]
    claim = lab.kube("get", "pvc", "store", "-o", "jsonpath={.metadata.uid}")
    assert claim
    before = identifiers(lab)
    assert len(before) == 5
    with apis(lab) as (a, b), forward(lab, "pod/" + api, 9090) as port:
        probe = Client(port, "")
        assert probe.request("GET", "/readyz", attempts=1)[0] == 204
        order_id, submission, replay = a.submit("outage-one", item)
        assert not replay
        until("in-flight change before store restart", lambda: blocked(lab), 30, 0.1)
        assert lab.sql("SELECT count(*) FROM hatch_sales WHERE sku='store-restart'") == "0"
        print("Replacing the test database pod during an active transaction, retaining its PVC", flush=True)
        lab.kube("delete", "pod", "store", "--wait=true", "--timeout=90s")
        try:
            assert probe.request("GET", "/healthz", attempts=1)[0] == 204
            assert probe.request("GET", "/readyz", attempts=1)[0] == 503
            status, _, _ = b.request("POST", "/orders", key="outage-two", body=other, attempts=1)
            assert status == 503, status

            def unavailable():
                return all(not p["status"]["containerStatuses"][0].get("ready")
                           for role in ("api", "worker") for p in pods(lab, role))

            until("API and worker readiness withdrawn", unavailable, 30)
            assert identifiers(lab) == before
        finally:
            spec = (HERE / "database.yaml").read_text().rsplit("\n---\n", 1)[1]
            lab.kube("create", "-f", "-", data=spec)
        lab.kube("wait", "pod/store", "--for=condition=Ready", "--timeout=120s")
        assert lab.kube("get", "pod", "store", "-o", "jsonpath={.metadata.uid}") != uid
        assert lab.kube("get", "pvc", "store", "-o", "jsonpath={.metadata.uid}") == claim
        ready_pods(lab, "api", 2)
        ready_pods(lab, "worker", 3)
        assert identifiers(lab) == before
        assert probe.request("GET", "/readyz", attempts=1)[0] == 204
        assert b.submit("outage-one", item) == (order_id, submission, True)
        second, next_id, replay = a.submit("outage-two", other)
        assert not replay
    until("store recovery", lambda: drained(lab), 100)
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='store-restart'") == "1|3|537"
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='after-store'") == "1|4|396"
    print("No false acceptance or application restarts during the outage. Both orders recovered", flush=True)
    return {"same_volume": True, "app_restarts": 0, "offline_write_status": status, "recovered": 2}, [
        ledger_entry(order_id, submission, item), ledger_entry(second, next_id, other)]
