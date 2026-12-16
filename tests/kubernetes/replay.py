"""Show a failed order can be reviewed and retried after a dependency is repaired."""
import json
from urllib.parse import urlencode

from client import Client, apis, forward
from cluster import until
from proof import ledger_entry, drained


def review(lab):
    print("Exhausting SQL deliveries and reviewing one dead letter", flush=True)
    lab.sql("""
        CREATE FUNCTION test_outage() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF NEW.sku = 'repair' THEN RAISE EXCEPTION 'fixture offline'; END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER test_outage BEFORE INSERT ON hatch_sales FOR EACH ROW EXECUTE FUNCTION test_outage();
    """)
    body = {"sku": "repair", "quantity": 5, "unit_price_cents": 245}
    with apis(lab) as callers:
        order_id, submission, replay = callers[0].submit("repair-1", body)
        assert not replay
    until("one reviewed dead letter", lambda: lab.sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "1", 90)
    assert lab.sql("SELECT count(*) FROM hatch_sales WHERE sku='repair'") == "0"
    with forward(lab, "deployment/shop-api", 8081) as port:
        reader = Client(port, lab.read_token)
        code, _, raw = reader.request("GET", "/api/dlq?topic=orders.priced")
        assert code == 200 and b"repair" not in raw and b"offline" not in raw
        item, = json.loads(raw)["items"]
        assert item["correlation_id"] == submission and item["revision"]
        target = "/api/dlq/" + str(item["id"]) + "/replay?" + urlencode({
            "topic": "orders.priced", "revision": item["revision"]})
        assert reader.request("POST", target)[0] == 403
        lab.sql("DROP TRIGGER test_outage ON hatch_sales; DROP FUNCTION test_outage();")
        code, _, raw = reader.request("POST", target, token=lab.replay_token, attempts=1)
        assert code == 200 and json.loads(raw)["state"] == "replayed", (code, raw[:200])
        assert reader.request("POST", target, token=lab.replay_token, attempts=1)[0] == 404
    until("repaired order to settle", lambda: drained(lab))
    assert lab.sql("SELECT orders FROM hatch_sales WHERE sku='repair'") == "1"
    return ledger_entry(order_id, submission, body)
