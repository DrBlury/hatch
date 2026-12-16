"""Stop a disposable kind node with an open, idle business transaction."""
import json
import re
import time

from client import apis, ready_pods
from cluster import ephemeral, until
from proof import ledger_entry


def worker(lab):
    # Keep PostgreSQL, DNS and the APIs on the other node. The extra node
    # will host only a copy of the chart's generated worker and system pods.
    lab.guard()
    lab.kube("cordon", lab.worker_node)
    lab.kube("taint", "node", lab.node, "node-role.kubernetes.io/control-plane:NoSchedule-")
    lab.kube("patch", "deployment/coredns", "-p", json.dumps({
        "spec": {"template": {"spec": {"nodeSelector": {"kubernetes.io/hostname": lab.node}}}}
    }), ns="kube-system")
    lab.kube("rollout", "status", "deployment/coredns", "--timeout=120s", ns="kube-system")
    lab.prepare()
    lab.kube("scale", "deployment/shop-worker", "--replicas=0")
    until("no original consumers", lambda: not lab.kube(
        "get", "pod", "-l", "app.kubernetes.io/component=worker", "-o", "name"))
    template = json.loads(lab.kube("get", "deployment/shop-worker", "-o", "json"))["spec"]["template"]
    template["spec"]["nodeName"] = lab.worker_node
    labels = template["metadata"]["labels"]
    labels["app.kubernetes.io/instance"] = "stranded"
    lab.resource(dict(apiVersion="v1", kind="Pod", metadata=dict(name="stranded-worker", labels=labels),
                      spec=template["spec"]))
    pod, = ready_pods(lab, "worker", 1, "stranded")
    assert pod["spec"]["nodeName"] == lab.worker_node
    assert all("configMap" in v for v in pod["spec"].get("volumes", []))
    assert pod["spec"]["containers"][0]["securityContext"]["readOnlyRootFilesystem"]
    return pod


def node_id(lab):
    lab.guard()
    if lab.worker_node != lab.name + "-worker":
        raise RuntimeError("expected a disposable kind worker")
    state, = json.loads(lab.run("docker", "inspect", lab.worker_node))
    labels = state["Config"]["Labels"]
    if (state["Name"] != "/" + lab.worker_node or labels["io.x-k8s.kind.cluster"] != lab.name
            or labels["io.x-k8s.kind.role"] != "worker" or not re.fullmatch("[a-f0-9]{64}", state["Id"])
            or not state["State"]["Running"] or state["State"]["Paused"]):
        raise RuntimeError("unexpected worker node")
    return state["Id"]


def sales(lab):
    return lab.sql("""
        SELECT (SELECT count(*) FROM hatch_receipts), (SELECT sum(orders) FROM hatch_sales),
               (SELECT sum(units) FROM hatch_sales), (SELECT sum(cents) FROM hatch_sales),
               (SELECT count(*) FROM protoflow.messages), (SELECT count(*) FROM protoflow.dead_letter_queue),
               (SELECT count(*) FROM protoflow.inbox), (SELECT last_value FROM simulated_stall)
    """)


def pause(lab, node, pid, client, order, expected):
    def status():
        return lab.sql(f"SELECT state FROM pg_stat_activity WHERE pid={pid}")

    print("Pausing the disposable worker node after the sales increment", flush=True)
    started = time.monotonic()
    lab.run("docker", "pause", node)
    try:
        until("orphaned idle transaction", lambda: status() == "idle in transaction", 12, 0.3)
        idle_at = time.monotonic()
        assert lab.sql("SELECT count(*) FROM hatch_sales") == "0"
        print("The open transaction is idle. No sale has committed.", flush=True)
        lab.kube("scale", "deployment/shop-worker", "--replicas=1")
        # A new owner alone cannot release an orphaned transaction's locks.
        until("database termination of the idle transaction", lambda: not status(), 24, 0.3)
        released = round(time.monotonic() - idle_at, 1)
        assert 10 <= released <= 25, released
        print(f"PostgreSQL closed the stale connection after {released}s idle", flush=True)
        takeover, = ready_pods(lab, "worker", 1)
        assert takeover["spec"]["nodeName"] == lab.node
        assert client.submit("node-stall", order) == (expected["id"], expected["correlation_id"], True)
        until("takeover without the original node", lambda: sales(lab) == "1|1|3|2697|0|0|3|2", 55, 0.5)
        recovered = round(time.monotonic() - started, 1)
        assert lab.run("docker", "inspect", node, "--format", "{{.State.Paused}}") == "true"
        assert json.loads(lab.sql("SELECT convert_from(data,'UTF8') FROM hatch_receipts")) == expected
        assert lab.sql("""SELECT instance FROM protoflow.activity
                          WHERE kind='processed' AND topic='orders.priced'""") == takeover["metadata"]["name"]
        print(f"Different node committed once after {recovered}s. Original still paused.", flush=True)
        return released, recovered
    finally:
        lab.run("docker", "unpause", node)


def exercise():
    with ephemeral(two_nodes=True) as lab:
        original = worker(lab)
        node = node_id(lab)
        lab.sql("""
            CREATE SEQUENCE simulated_stall;
            GRANT USAGE ON SEQUENCE simulated_stall TO app;
            CREATE FUNCTION stall() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN
                IF current_setting('statement_timeout')::interval <> interval '15 seconds'
                   OR current_setting('idle_in_transaction_session_timeout')::interval <> interval '15 seconds'
                THEN RAISE EXCEPTION 'expected bounded transactions'; END IF;
                IF nextval('simulated_stall') = 1 THEN
                    PERFORM pg_sleep(5);
                END IF;
                RETURN NEW;
            END $$;
            CREATE TRIGGER before_receipt BEFORE INSERT ON hatch_receipts FOR EACH ROW EXECUTE FUNCTION stall();
        """)
        order = {"sku": "node-stall", "quantity": 3, "unit_price_cents": 899}
        with apis(lab) as clients:
            order_id, submission, replay = clients[0].submit("node-stall", order)
            assert not replay
            expected = ledger_entry(order_id, submission, order)
            session = until("receipt barrier", lambda: lab.sql("""
                SELECT pid,host(client_addr) FROM pg_stat_activity WHERE usename='app' AND wait_event='PgSleep'
            """), 20, 0.1)
            raw_pid, ip = session.split("|")
            assert ip == original["status"]["podIP"]
            released, recovered = pause(lab, node, int(raw_pid), clients[1], order, expected)

            # The original may still try to commit. Give that pod a new order
            # with no other consumer available and verify the combined totals.
            lab.kube("scale", "deployment/shop-worker", "--replicas=0")
            until("takeover pod to exit", lambda: not lab.kube(
                "get", "pod", "-l", "app.kubernetes.io/instance=shop,app.kubernetes.io/component=worker",
                "-o", "name"))
            resumed, = ready_pods(lab, "worker", 1, "stranded")
            assert resumed["metadata"]["uid"] == original["metadata"]["uid"]
            assert clients[0].submit("node-stall", order) == (order_id, submission, True)
            fresh = {"sku": "node-resumed", "quantity": 2, "unit_price_cents": 305}
            oid, cid, replay = clients[1].submit("node-resumed", fresh)
            assert not replay
            until("resumed node to process a new delivery", lambda: sales(lab) == "2|2|5|3307|0|0|6|3", 60)
            receipts = [json.loads(row) for row in lab.sql(
                "SELECT convert_from(data,'UTF8') FROM hatch_receipts").splitlines()]
            assert expected in receipts and ledger_entry(oid, cid, fresh) in receipts
            assert lab.sql("""SELECT sku,orders,units,cents FROM hatch_sales ORDER BY sku""") == (
                "node-resumed|1|2|610\nnode-stall|1|3|2697")
            assert lab.sql(f"""SELECT instance FROM protoflow.activity WHERE kind='processed'
                             AND topic='orders.priced' AND correlation_id='{cid}'""") == "stranded-worker"
            print("Original pod processed a fresh order. Both totals match.", flush=True)
            return dict(nodes=2, idle_seconds_to_release=released, seconds_to_takeover=recovered,
                        different_node=True, recovered_before_resume=True, resumed_pod_processed_new_order=True,
                        orders=2, receipts=2, attempts=3, units=5, cents=3307, duplicate_effects=0, missing=0,
                        pending=0, dead_letters=0)
