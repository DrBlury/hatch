"""Production-shaped service built incrementally, without an orders recipe."""
from __future__ import annotations

import json
import time

from client import apis, pods, ready_pods
from cluster import HERE, until
from faults import blocked, stop_worker


def reservations(lab):
    print("Generating a reservations API, two inputs and independent stock and audit consumers", flush=True)
    name = "reservations"
    hatch = str(lab.root / "hatch")
    cwd = lab.root / name
    lab.run(hatch, "init", name, "--template", "minimal", "--with-api", "--target", "kubernetes")
    lab.run(hatch, "api", "add-resource", "Reservation", "--path", "/reservations", "--properties",
            "dock:string:required:nonblank,packages:uint32:required:min=1", "--publish", "booked", cwd=cwd)
    for handler, inputs, outputs in [
        ("Relay", "booked,amended", "stock,audit"),
        ("Inventory", "stock", ""),
        ("Audit", "audit", ""),
    ]:
        lab.run(hatch, "add", handler, "--type", "json", "--consume", inputs,
                *(["--publish", outputs] if outputs else []), cwd=cwd)
    lab.run(hatch, "api", "add-endpoint", "Ship", "--method", "post", "--path", "/ship",
            "--request-body", "--publish", "shipping.direct", cwd=cwd)
    lab.run(hatch, "add", "ShipOrder", "--consume", "shipping.direct", "--deliver-http", cwd=cwd)
    inputs = (cwd / "deploy/helm/templates/_inputs.tpl").read_text()
    assert "'amended', 'audit', 'booked', 'shipping.direct', 'stock'" in inputs, inputs
    assert "hatch-recipient" in inputs
    lab.inputs(cwd, "hatch-recipient", {"HATCH_DELIVERY_URL": "https://shop-api:8080/orders",
                                        "HATCH_DELIVERY_TOKEN": lab.token}, kind="recipient")
    # Replace just the business handler, keeping the generated registry and contracts.
    (cwd / "handlers/inventory.go").write_text((HERE / "inventory.go.example").read_text())
    lab.deploy_other(name)
    return check_reservations(lab, name)


def check_reservations(lab, name):
    def sql(query):
        return lab.sql(query, database=name)

    # Break the publication after the real INSERT. A 503 must not strand
    # either a business row or a saved replay response in the database.
    sql("""
      CREATE FUNCTION fail_publish() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
         IF NEW.topic='booked' THEN RAISE EXCEPTION 'fixture offline'; END IF;
         RETURN NEW;
      END $$;
      CREATE TRIGGER fail_publish BEFORE INSERT ON protoflow.messages
        FOR EACH ROW EXECUTE FUNCTION fail_publish();
    """)
    body = {"dock": "A", "packages": 5}
    with apis(lab, name) as (first, second):
        path = "/reservations"
        assert first.request("POST", path, key="hold", body=body, attempts=1)[0] == 503
        assert sql("""SELECT (select count(*) FROM hatch_records),
            (select count(*) FROM protoflow.inbox),(select count(*) FROM protoflow.messages)""") == "0|0|0"
        sql("DROP TRIGGER fail_publish ON protoflow.messages; DROP FUNCTION fail_publish();")
        code, headers, raw = second.request("POST", path, key="hold", body=body)
        assert code == 201 and headers["Hatch-Event"] == "published", (code, raw[:140])
        again, copied, same = first.request("POST", path, key="hold", body=body)
        assert again == code and raw == same and copied["Idempotency-Replayed"] == "true"
        assert first.request("POST", path, key="hold", body={**body, "dock": "B"})[0] == 409
        item = path + "/" + json.loads(raw)["id"]
        match = {"If-Match": headers["ETag"]}
        updated = {**body, "packages": 8}
        status, next_headers, revised = first.request("PUT", item, key="revise", extra=match, body=updated)
        assert status == 200 and next_headers["ETag"] != match["If-Match"], (status, revised[:140])
        retry, copied, same = second.request("PUT", item, key="revise", extra=match, body=updated)
        assert retry == 200 and copied["Idempotency-Replayed"] == "true" and same == revised
        assert second.request("PUT", item, key="outdated", extra=match, body=body)[0] == 412
        assert second.request("GET", item)[2] == revised
        match = {"If-Match": next_headers["ETag"]}
        assert second.request("DELETE", item, key="cancel", extra=match)[0] == 204
        status, headers, _ = first.request("DELETE", item, key="cancel", extra=match)
        assert status == 204 and headers["Idempotency-Replayed"] == "true"
        assert first.request("GET", item)[0] == 404
    until("reservation events", lambda: sql("SELECT count(*) FROM protoflow.messages") == "0")
    assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    assert sql("SELECT count(*) FROM protoflow.inbox") == "12"
    actual = sql("SELECT topic,count(*) FROM protoflow.activity WHERE kind='processed' GROUP BY topic ORDER BY topic")
    assert actual == "audit|3\nbooked|3\nstock|3", actual
    print("Reservation create, update and cancel committed once each, including both destinations", flush=True)
    return {"rollback": True, "mutations": 3, "stock": 3, "audit": 3}


def inventory(lab):
    print("Generating a scoped inventory journal and stopping every consumer", flush=True)
    name = "inventorylab"
    lab.run(str(lab.root / "hatch"), "init", name, "--scenario", "inventory", "--target", "kubernetes")
    lab.deploy_other(name)
    return check_inventory(lab, name)


def check_inventory(lab, name):
    def sql(query):
        return lab.sql(query, database=name)

    # Pause the first handoff and then the first decision. Changes to
    # sequences survive a rollback and count even the transactions we kill.
    sql("""
      CREATE SEQUENCE test_command;
      CREATE SEQUENCE test_handoff;
      GRANT USAGE ON SEQUENCE test_command,test_handoff TO inventorylab;
      CREATE FUNCTION pause_handoff() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
         IF nextval('test_handoff')=1 THEN PERFORM pg_sleep(70); END IF;
         RETURN NEW;
      END $$;
      CREATE TRIGGER pause_handoff BEFORE INSERT ON protoflow.messages
        FOR EACH ROW EXECUTE FUNCTION pause_handoff();
      CREATE FUNCTION pause_decision() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
         IF NEW.scope='quiet' AND NEW.position=1 AND NEW.state='applied'
             AND nextval('test_command')=1 THEN PERFORM pg_sleep(70); END IF;
         RETURN NEW;
      END $$;
      CREATE TRIGGER pause_decision BEFORE UPDATE ON protoflow_commands
        FOR EACH ROW EXECUTE FUNCTION pause_decision();
    """)
    steps = json.loads((lab.root / name / "exercise.json").read_text())
    path = "/warehouses/quiet/commands"
    first, hold = (steps[index]["command"] for index in (0, 3))
    assert first["action"] == "receive" and hold["action"] == "hold"
    count = """SELECT (SELECT count(*) FROM protoflow.messages),accepted,processed,
          (SELECT sum(attempts) FROM protoflow_commands WHERE scope='quiet')
          FROM protoflow_command_scopes WHERE scope='quiet'"""
    lab.kube("scale", "deployment/" + name + "-worker", "--replicas=0")
    try:
        until("workers down", lambda: not pods(lab, "worker", name))
        with apis(lab, name) as (a, b):
            code, headers, raw = a.request("POST", path, key="batch", body=first)
            assert code == 202 and json.loads(raw)["state"] == "pending", (code, raw[:140])
            operation = headers["Location"]
            ip, = until("relay barrier", lambda: blocked(lab, name), 30, 0.1)
            assert sql(count) == "0|1|0|0"
            killed = stop_worker(lab, ip, "between admission and dispatch", name, role="api")
        assert killed not in {p["metadata"]["uid"] for p in ready_pods(lab, "api", 2, name)}
        with apis(lab, name) as (a, b):
            for client in (a, b):
                status, headers, raw = client.request("POST", path, key="batch", body=first)
                assert status == 200 and headers["Location"] == operation and headers["Idempotency-Replayed"] == "true"
            assert b.request("POST", path, key="batch", body=hold)[0] == 409
            code, _, raw = b.request("POST", path, key="hold", body=hold)
            assert code == 202 and json.loads(raw)["sequence"] == 2, (code, raw[:140])
        until("one dispatch", lambda: sql(count) == "1|2|0|1")
        # Remain offline beyond the previous five-second republication lease.
        time.sleep(6)
        assert sql(count) == "1|2|0|1"
        assert sql("SELECT last_value FROM test_handoff") == "2"
        print("Two commands accepted, one head queued, no repeated publication while offline", flush=True)
    finally:
        lab.kube("scale", "deployment/" + name + "-worker", "--replicas=3")
    ip, = until("decision barrier", lambda: blocked(lab, name), 60, 0.1)
    assert sql(count) == "1|2|0|1"
    assert sql("SELECT count(*) FROM protoflow.inbox") == "0"
    killed = stop_worker(lab, ip, "after stock update before decision", name)
    assert killed not in {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3, name)}
    # Exercise another scope while the first worker's lease is still out.
    full = scenario_exercise(lab, name, steps)
    until("ordered recovery", lambda: sql(count) == "0|2|2|2")
    assert sql("SELECT last_value FROM test_command") == "2"
    assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    assert sql("SELECT count(*) FROM protoflow.inbox") == str(len(steps) + 2)
    assert sql("SELECT count(*) FROM protoflow_commands WHERE attempts<>1") == "0"
    with apis(lab, name) as (a, b):
        status, _, raw = a.request("GET", operation)
        assert status == 200 and json.loads(raw)["outcome"] == "received"
        status, _, raw = b.request("GET", "/warehouses/quiet")
        snap = json.loads(raw)
        assert status == 200 and snap["accepted"] == snap["processed"] == 2
        stock = snap["data"]["stock"]
        assert stock["HUB-4"] == {"available": 18, "held": 2, "committed": 0}
        assert stock["USB-C-2M"] == {"available": 8, "held": 4, "committed": 0}
    print("Received stock once, then held the correct quantity after both crashes", flush=True)
    return dict(api_sigkills=1, worker_sigkills=1, admitted_offline=2, queued_heads=1,
                handoff_attempts=2, decision_attempts=2, stock=stock, exercise=full)


def scenario_exercise(lab, name, steps):
    def run(client, action):
        env = {"HATCH_API_TOKEN": lab.tokens[name], "APP_SERVER_PORT": str(client.port)}
        result = lab.run(str(lab.root / "hatch"), "exercise", action, "independent", "--json",
                         cwd=lab.root / name, extra_env=env)
        return json.loads(result)

    with apis(lab, name) as (a, b):
        submitted, checked = run(a, "--scope"), run(b, "--check")
        assert submitted["ok"] and submitted["replay_checked"] and submitted["conflict_checked"]
        assert checked["read_only"] and checked["ok"]
        assert submitted["steps"] == checked["steps"] and len(checked["steps"]) == len(steps)
        assert checked["applied"] + checked["rejected"] == len(steps)
        return {"commands": len(steps), "applied": checked["applied"], "rejected": checked["rejected"],
                "verified_on_second_api": True}
