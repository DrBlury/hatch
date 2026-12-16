"""Exhaust all but the last application attempt, then lose ten workers on one message."""

from __future__ import annotations

import json
import sys
import time
from functools import partial

from client import apis, ready_pods
from cluster import ephemeral, until
from faults import replacements, stop_worker
from proof import drained, ledger_entry, verify_ledger

# Count entrance to each stage outside rollback using test-only sequences.
# Go services and deployments are untouched. Only the test order has 11 units.
FIXTURE = """
CREATE SEQUENCE receipt_entry;
CREATE SEQUENCE ack_entry;
GRANT USAGE ON SEQUENCE receipt_entry,ack_entry TO app;

CREATE FUNCTION delayed_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item jsonb := convert_from(NEW.data,'UTF8')::jsonb;
        attempt int;
BEGIN
  IF item->>'sku'='relay' AND item->>'quantity'='11' THEN
    attempt := nextval('receipt_entry');
    IF attempt <= 3 THEN
      RAISE EXCEPTION 'injected pricing outage';
    ELSIF attempt <= 8 THEN
      PERFORM pg_sleep(60);
    END IF;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER delayed_receipt BEFORE INSERT ON hatch_receipts
 FOR EACH ROW EXECUTE FUNCTION delayed_receipt();

CREATE FUNCTION delayed_ack() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item jsonb := convert_from(OLD.payload,'UTF8')::jsonb;
BEGIN
  IF OLD.topic='orders.priced' AND item->>'sku'='relay'
     AND item->>'quantity'='11' AND nextval('ack_entry') <= 5 THEN
    PERFORM pg_sleep(60);
  END IF;
  RETURN OLD;
END $$;
CREATE TRIGGER delayed_ack BEFORE DELETE ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION delayed_ack();
"""

WORK = """
SELECT host(client_addr),pid,extract(epoch FROM query_start),
       CASE WHEN query LIKE 'INSERT INTO hatch_receipts%' THEN 'receipt'
            WHEN query LIKE 'DELETE FROM %messages%' THEN 'ack'
            ELSE 'unexpected' END
FROM pg_stat_activity WHERE usename='app' AND wait_event='PgSleep'
  AND state='active' AND query_start > statement_timestamp() - interval '8 seconds'
"""

QUEUE = """
SELECT id,uuid,encode(payload,'hex'),retry_count,locked_until IS NOT NULL
 FROM protoflow.messages WHERE topic='orders.priced' AND
 convert_from(payload,'UTF8')::jsonb->>'sku'='relay' AND
 convert_from(payload,'UTF8')::jsonb->>'quantity'='11'
"""

ATTEMPTS = """
SELECT CASE WHEN r.is_called THEN r.last_value ELSE 0 END,
       CASE WHEN a.is_called THEN a.last_value ELSE 0 END
FROM receipt_entry r, ack_entry a
"""


def submit(client, key, order):
    identifier, correlation, replay = client.submit(key, order)
    assert not replay
    return ledger_entry(identifier, correlation, order)


def receipt(client, entry):
    code, _, raw = client.request("GET", "/orders/" + entry["id"], attempts=1)
    if code in {202, 404}:
        return False
    assert code == 200 and json.loads(raw) == entry, (code, entry["sku"])
    return True


def matching(lab, index, committed, target):
    pid = lab.sql(WORK)
    assert len(pid.splitlines()) == 1
    assert pid.split("|")[-1] == ("ack" if committed else "receipt"), pid
    expected = f"9|{index - 4}" if committed else f"{index + 4}|0"
    assert lab.sql(ATTEMPTS) == expected
    # Another session must see only previously committed changes.
    assert target["id"].isalnum()
    rows = lab.sql(f"""
      SELECT count(*) FROM hatch_receipts WHERE id='{target["id"]}';
      SELECT coalesce(sum(orders),0),coalesce(sum(units),0),coalesce(sum(cents),0)
      FROM hatch_sales WHERE sku='relay';
      SELECT count(*) FROM protoflow.dead_letter_queue;
    """).splitlines()
    # Each previous interruption added a competing, two-unit sale worth 206 cents.
    units = index * 2 + (target["quantity"] if committed else 0)
    cents = index * 206 + (target["total_cents"] if committed else 0)
    expected = [str(int(committed)), f"{index + int(committed)}|{units}|{cents}", "0"]
    assert rows == expected, (rows, expected)
    row = lab.sql(QUEUE)
    assert len(row.splitlines()) == 1 and row.endswith("|3|t")
    return pid, row


def interrupt(lab):
    lab.prepare()
    for pod in ready_pods(lab, "worker", 3):
        env = {e["name"]: e.get("value") for e in pod["spec"]["containers"][0]["env"]}
        assert env["PROTOFLOW_SQL_MAX_DELIVER"] == "4"
    lab.sql(FIXTURE)
    removed = set()
    queue_row = None
    order = {"sku": "relay", "quantity": 11, "unit_price_cents": 774}
    with apis(lab) as clients:
        target = submit(clients[0], "relay-1", order)
        replay = target["id"], target["correlation_id"], True
        expected = [target]
        for index in range(10):
            committed = index >= 5
            stage = "after commit" if committed else "before commit"
            # Three retryable failures have already happened on this same input.
            until("busy worker before the configured SQL timeout", lambda: lab.sql(WORK), 65, 0.4)
            start = time.monotonic()
            pid, row = matching(lab, index, committed, target)
            if queue_row is None:
                queue_row = row
            assert row == queue_row
            client, other = clients[index % 2], clients[1 - index % 2]
            assert client.submit("relay-1", order) == replay
            changed = other.request(
                "POST", "/orders", key="relay-1", body={**order, "quantity": 12}, attempts=1
            )
            assert changed[0] == 409
            # A different order on this same topic must finish during the barrier.
            neighbor = submit(other, f"lane-{index}", {"sku": "lane", "quantity": 1, "unit_price_cents": 83})
            expected.append(neighbor)
            until("unrelated sale during blocked processing", partial(receipt, client, neighbor), 4, 0.1)
            assert lab.sql(WORK) == pid and time.monotonic() - start < 7
            uid = stop_worker(lab, pid.split("|")[0], f"{stage}, attempt {index + 1}")
            assert uid not in removed and time.monotonic() - start < 14
            removed.add(uid)
            assert lab.sql(QUEUE) == queue_row
            assert client.submit("relay-1", order) == replay
            # Update the same aggregate while the original lease is outstanding.
            same = submit(client, f"other-{index}", {"sku": "relay", "quantity": 2, "unit_price_cents": 103})
            expected.append(same)
            until("competing sale of the same SKU", partial(receipt, other, same), 10, 0.2)
            assert lab.sql(QUEUE) == queue_row
            replacements(lab, removed)
        until("final acknowledgement", lambda: drained(lab), 80)
        for entry in expected:
            for caller in clients:
                assert receipt(caller, entry)
        assert clients[1].submit("relay-1", order) == replay
        assert lab.sql(ATTEMPTS) == "9|6" and drained(lab)
    return dict(
        retry_limit_including_initial_attempt=4,
        failed_sql_attempts=3,
        worker_sigkills=len(removed),
        distinct_worker_pods=len(removed),
        receipt_attempts=9,
        settlement_attempts=6,
        input_identity_preserved=True,
        matching_http_retries=21,
        changed_http_requests_rejected=10,
        other_sales_while_blocked=10,
        same_sku_sales_while_leased=10,
        target={"units": target["quantity"], "cents": target["total_cents"], "effects": 1},
        **verify_ledger(lab, expected),
    )


def exercise():
    with ephemeral() as lab:
        return interrupt(lab)


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    print(json.dumps(exercise(), indent=2))
