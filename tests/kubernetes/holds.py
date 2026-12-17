"""Trigger a reviewed hold before commit and lose two ACKs after release."""
import json
import sys
from urllib.parse import urlencode

from client import Client, apis, forward, ready_pods
from cluster import ephemeral, until
from faults import stop_worker, replacements
from proof import drained, verify_ledger
from repeated import WORK, submit, receipt

# Latch on a specific SKU. Sequences count real attempts across rollbacks.
BARRIERS = """
CREATE SEQUENCE receipt_entry;
CREATE SEQUENCE ack_entry;
GRANT USAGE ON SEQUENCE receipt_entry,ack_entry TO app;

CREATE FUNCTION delayed_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF convert_from(NEW.data,'UTF8')::jsonb->>'sku'='battery'
 AND nextval('receipt_entry')<=2 THEN PERFORM pg_sleep(60); END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER delayed_receipt BEFORE INSERT ON hatch_receipts
 FOR EACH ROW EXECUTE FUNCTION delayed_receipt();

CREATE FUNCTION delayed_ack() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.topic='orders.priced' AND convert_from(OLD.payload,'UTF8')::jsonb->>'sku'='battery'
 AND nextval('ack_entry')<=2 THEN PERFORM pg_sleep(60); END IF;
 RETURN OLD;
END $$;
CREATE TRIGGER delayed_ack BEFORE DELETE ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION delayed_ack();
"""
STATE = """
SELECT id,uuid,interruptions,consecutive_interruptions,retry_count,status
 FROM protoflow.messages WHERE topic='orders.priced' AND
 convert_from(payload,'UTF8')::jsonb->>'sku'='battery'
"""
TOTAL = "SELECT orders,units,cents FROM hatch_sales WHERE sku='battery'"
TOPIC = "orders.priced"


def crash(lab, killed, committed, identity=None):
    for index in range(2):
        backend = until("active SQL barrier", lambda: lab.sql(WORK), 70, 0.3)
        ip, _, _, operation = backend.split("|")
        assert operation == ("ack" if committed else "receipt")
        key, uuid, losses, streak, failures, state = lab.sql(STATE).split("|")
        if identity is None:
            identity = key, uuid
        assert (key, uuid) == identity
        assert (int(losses), int(streak), failures, state) == (index + 2 * committed, index, "0", "pending")
        assert lab.sql(TOTAL) == ("1|4|420" if committed else "")
        uid = stop_worker(lab, ip, f"hold drill {operation} {index + 1}")
        assert uid not in killed
        killed.add(uid)
        replacements(lab, killed)
    return identity


def release(lab, identity, target):
    with forward(lab, "deployment/shop-api", 8081) as port:
        reader = Client(port, lab.read_token)
        code, _, raw = reader.request("GET", "/api/interruptions?topic=" + TOPIC)
        assert code == 200 and b"battery" not in raw and b"unit_price_cents" not in raw
        page = json.loads(raw)
        assert page["held"] == page["total"] == 1
        item, = page["items"]
        assert (item["id"], item["message_id"]) == identity
        assert item["state"] == "held" and item["correlation_id"] == target["correlation_id"]
        assert item["interruptions"] == item["consecutive"] == len(item["recent_interruptions"]) == 2

        def decide(token, revision):
            path = "/api/interruptions/" + item["id"] + "/release?" + urlencode({
                "topic": TOPIC, "revision": revision})
            return reader.request("POST", path, token=token, attempts=1, extra={"X-Protoflow-Reason": "fault-fixed"})

        assert decide(lab.read_token, item["revision"])[0] == 403
        assert decide(lab.replay_token, "0" * 64)[0] == 412
        assert lab.sql(STATE).endswith("|2|2|0|held")
        # Connect the actual Hatch CLI to the port-forward. Only its
        # environment contains these disposable dashboard credentials.
        env = {"APP_BIND_HOST": "127.0.0.1", "WEBUI_PORT": str(port),
               "PROTOFLOW_OPERATIONS_READ_TOKEN": lab.read_token,
               "PROTOFLOW_OPERATIONS_TOKEN": lab.replay_token}

        def review(*args):
            out = lab.run(str(lab.root / "hatch"), "interruptions", *args,
                          cwd=lab.service, extra_env=env, quiet=True)
            assert all(value not in out for value in (lab.read_token, lab.replay_token, "battery", "unit_price_cents"))
            return out

        display = review(TOPIC)
        assert "age " in display and "2 consecutive" in display and item["revision"] in display
        reviewed, = json.loads(review(TOPIC, "--json"))["items"]
        assert reviewed["revision"] == item["revision"] and len(reviewed["recent_interruptions"]) == 2
        result = json.loads(review("release", "--json", "--confirm", reviewed["revision"],
                                   "--reason", "fault-fixed", "--", TOPIC, item["id"]))
        assert result == {"state": "released", "topic": TOPIC, "id": item["id"]}


def exercise():
    with ephemeral() as lab:
        lab.prepare()
        lab.helm(extra=("--set", "worker.maxInterruptions=2"))
        for pod in ready_pods(lab, "worker", 3):
            env = {e["name"]: e.get("value") for e in pod["spec"]["containers"][0]["env"]}
            assert env["PROTOFLOW_POSTGRES_MAX_INTERRUPTIONS"] == "2" and env["HATCH_REQUIRE_SCHEMA"] == "1"
        lab.sql(BARRIERS)
        order = {"sku": "battery", "quantity": 4, "unit_price_cents": 105}
        killed = set()
        with apis(lab) as callers:
            target = submit(callers[0], "battery-1", order)
        identity = crash(lab, killed, False)
        until("two lost precommit claims to cause a hold", lambda: lab.sql(STATE).endswith("|2|2|0|held"), 70)
        assert lab.sql(TOTAL) == ""
        # The two real lease deadlines can exceed an HTTP keepalive.
        with apis(lab) as callers:
            assert callers[1].submit("battery-1", order) == (target["id"], target["correlation_id"], True)
            neighbor = submit(callers[1], "sibling", {"sku": "relay", "quantity": 1, "unit_price_cents": 300})
            until("a second order on the held topic", lambda: receipt(callers[0], neighbor), 20, 0.2)
            assert lab.sql("SELECT count(*) FROM protoflow.messages WHERE status='held'") == "1"
        release(lab, identity, target)
        crash(lab, killed, True, identity)
        until("committed work to settle despite two lost acknowledgements", lambda: drained(lab), 70)
        with apis(lab) as callers:
            assert receipt(callers[1], target)
            assert lab.sql("SELECT last_value FROM receipt_entry; SELECT last_value FROM ack_entry") == "3\n3"
        lab.kube("rollout", "restart", "deployment/shop-api")
        lab.kube("rollout", "status", "deployment/shop-api", "--timeout=120s")
        with forward(lab, "deployment/shop-api", 8081) as port:
            reader = Client(port, lab.read_token)
            code, _, raw = reader.request("GET", "/api/audit?topic=" + TOPIC)
            assert code == 200
            actions = [item for item in json.loads(raw)["items"] if item["queue_id"] == identity[0]]
            accepted, = [item for item in actions if item["result"] == "released"]
            assert accepted["reason"] == "fault-fixed" and accepted["action"] == "release"
            assert any(item["result"] == "stale" for item in actions)
            assert json.loads(reader.request("GET", "/api/interruptions?topic=" + TOPIC)[2])["total"] == 0
        return dict(worker_sigkills=len(killed), precommit_losses=2, postcommit_losses=2, held=1,
                    reviewed_releases=1, live_cli=True, stale_denied=True, reader_denied=True, audit_survived_restart=True,
                    independent_sale_while_held=True, target_effects=1, **verify_ledger(lab, [target, neighbor]))


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    print(json.dumps(exercise(), indent=2))
