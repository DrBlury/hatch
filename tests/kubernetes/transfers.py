"""Interrupt both sides of a dead-letter transfer in a fresh kind cluster."""

from __future__ import annotations

import concurrent.futures
import contextlib
import http.client
import json
import re
import sys
import threading
import time
from urllib.parse import urlencode

from client import Client, apis, forward, pods, ready_pods
from cluster import ephemeral, until
from faults import AppContainer, blocked, replacements, stop_worker
from proof import drained, ledger_entry, verify_ledger

# Inject a temporary database error after the sale increment, and pause the
# transaction that would transfer this delivery to the dead-letter queue.
FIXTURE = """
CREATE SEQUENCE bad_sale;
CREATE SEQUENCE to_dead;
GRANT USAGE ON SEQUENCE bad_sale,to_dead TO app;

CREATE FUNCTION bad_sale() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM nextval('bad_sale');
    RAISE EXCEPTION 'test only outage';
END $$;
CREATE TRIGGER bad_sale BEFORE INSERT ON hatch_receipts
 FOR EACH ROW EXECUTE FUNCTION bad_sale();

CREATE FUNCTION to_dead() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF nextval('to_dead') = 1 THEN PERFORM pg_sleep(60); END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER to_dead BEFORE INSERT ON protoflow.dead_letter_queue
 FOR EACH ROW EXECUTE FUNCTION to_dead();
"""

RESTORE = """
DROP TRIGGER bad_sale ON hatch_receipts;
CREATE SEQUENCE from_dead;
CREATE SEQUENCE final_ack;
GRANT USAGE ON SEQUENCE from_dead,final_ack TO app;

CREATE FUNCTION from_dead() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF nextval('from_dead') = 1 THEN PERFORM pg_sleep(60); END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER from_dead BEFORE INSERT ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION from_dead();

CREATE FUNCTION final_ack() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.topic = 'orders.priced' AND nextval('final_ack') = 1 THEN
        PERFORM pg_sleep(60);
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER final_ack BEFORE DELETE ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION final_ack();
"""

# Compare the exact bytes and metadata on both sides. Never persist the payload.
DATA = "SELECT uuid, encode(payload,'hex'), metadata::text, retry_count FROM protoflow."
QUEUE = DATA + "messages"
DEAD = DATA + "dead_letter_queue"


def failed_sale(lab):
    assert lab.sql("SELECT count(*) FROM hatch_sales; SELECT count(*) FROM hatch_receipts") == "0\n0"


def interrupt_transfer(lab):
    (ip,) = until("failed attempt moving to dead letters", lambda: blocked(lab), 60, 0.2)
    original = lab.sql(QUEUE)
    assert original.endswith("|3") and len(original.splitlines()) == 1
    assert lab.sql(DEAD) == ""
    assert lab.sql("SELECT last_value FROM bad_sale; SELECT last_value FROM to_dead") == "4\n1"
    failed_sale(lab)
    uid = stop_worker(lab, ip, "inside worker transfer to dead letters")
    assert lab.sql(QUEUE) == original and lab.sql(DEAD) == ""
    replacements(lab, {uid})
    until("successful transfer by new worker", lambda: lab.sql(DEAD) == original, 60, 0.5)
    assert drained(lab)
    failed_sale(lab)
    assert lab.sql("SELECT last_value FROM bad_sale; SELECT last_value FROM to_dead") == "5\n2"
    print(
        "Duplicate attempt after the lost worker. One intact dead letter, zero sales.",
        flush=True,
    )
    return uid, original


def inspect_letter(client, correlation):
    status, _, raw = client.request("GET", "/api/dlq?topic=orders.priced")
    assert status == 200 and b"test only outage" not in raw and b"unit_price_cents" not in raw
    (item,) = json.loads(raw)["items"]
    assert item["correlation_id"] == correlation and re.fullmatch("[0-9a-f]{64}", item["revision"])
    return (
        "/api/dlq/"
        + str(item["id"])
        + "/replay?"
        + urlencode({"topic": "orders.priced", "revision": item["revision"]})
    )


def stop_api(lab, port, api, path, expected):
    ip = api["status"]["podIP"]
    task = AppContainer(lab, api, "api")
    request = http.client.HTTPConnection("127.0.0.1", port, timeout=12)
    start = time.monotonic()
    try:
        # The operator's connection is intentionally lost during the DB move.
        request.request(
            "POST",
            path,
            headers={
                "Authorization": "Bearer " + lab.replay_token,
                "Accept": "application/json",
            },
        )
        assert until("operator API suspended", lambda: blocked(lab), 6, 0.1) == [ip]
        assert lab.sql(DEAD) == expected and drained(lab)
        assert lab.sql("SELECT last_value FROM from_dead") == "1"
        task.check_running()
        assert blocked(lab) == [ip]
        assert time.monotonic() - start < 5
        task.kill()
        assert time.monotonic() - start < 10
    finally:
        request.close()
    lab.kube("delete", "pod", api["metadata"]["name"], "--wait=false")
    until("API disconnect reached database", lambda: not blocked(lab), 12, 0.25)
    assert lab.sql(DEAD) == expected and drained(lab)
    print(
        "Operator API killed during replay. The full reviewed entry is still present.",
        flush=True,
    )


def race(lab, targets, path, correlation):
    attempts = 12
    barrier = threading.Barrier(attempts, timeout=10)
    with contextlib.ExitStack() as stack:
        reviewers = []
        for pod in targets:
            port = stack.enter_context(forward(lab, "pod/" + pod["metadata"]["name"], 8081))
            reviewer = Client(port, lab.read_token)
            assert inspect_letter(reviewer, correlation) == path
            reviewers.append(reviewer)

        def replay(i):
            reviewer = reviewers[i % 2]
            barrier.wait()
            status, _, raw = reviewer.request("POST", path, token=lab.replay_token, attempts=1)
            if status == 200:
                assert json.loads(raw)["state"] == "replayed"
            return status

        with concurrent.futures.ThreadPoolExecutor(max_workers=attempts) as pool:
            codes = list(pool.map(replay, range(attempts)))
        assert sorted(codes) == [200] + [404] * 11, codes
        for reviewer in reviewers:
            assert reviewer.request("POST", path, token=lab.replay_token, attempts=1)[0] == 404
        assert lab.sql("SELECT count(*) FROM protoflow.activity WHERE kind='replayed'") == "1"
        assert lab.sql("SELECT last_value FROM from_dead") == "2"
        print(
            "12 operator submissions across both APIs, exactly one database replay.",
            flush=True,
        )


def interrupt(lab):
    lab.prepare()
    ready_pods(lab, "worker", 3)
    lab.sql(FIXTURE)
    order = {"sku": "repair", "quantity": 7, "unit_price_cents": 135}
    with apis(lab) as callers:
        accepted = callers[0].submit("one-repair", order)
        assert not accepted[2]
        entry = ledger_entry(*accepted[:2], order)
    lost, original = interrupt_transfer(lab)
    # Keep one restored delivery observable before any worker can take it.
    lab.kube("scale", "deployment/shop-worker", "--replicas=0")
    until("workers absent", lambda: not pods(lab, "worker"), 90)
    api = ready_pods(lab, "api", 2)[0]
    with forward(lab, "pod/" + api["metadata"]["name"], 8081) as port:
        reader = Client(port, lab.read_token)
        path = inspect_letter(reader, entry["correlation_id"])
        assert reader.request("POST", path, attempts=1)[0] == 403
        stale = path[:-1] + ("a" if path[-1] != "a" else "b")
        assert reader.request("POST", stale, token=lab.replay_token, attempts=1)[0] == 412
        assert lab.sql(DEAD) == original and drained(lab)
        lab.sql(RESTORE)
        stop_api(lab, port, api, path, original)
    targets = ready_pods(lab, "api", 2)
    assert api["metadata"]["uid"] not in [p["metadata"]["uid"] for p in targets]
    race(lab, targets, path, entry["correlation_id"])
    restored = original.rsplit("|", 1)[0] + "|0"
    assert lab.sql(QUEUE) == restored and lab.sql(DEAD) == ""
    failed_sale(lab)
    lab.kube("scale", "deployment/shop-worker", "--replicas=3")
    (ip,) = until("acknowledging the repaired order", lambda: blocked(lab), 60, 0.2)
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales") == "1|7|945"
    assert lab.sql(QUEUE) == restored and lab.sql(DEAD) == ""
    ack_lost = stop_worker(lab, ip, "after replay commit before acknowledgement")
    assert ack_lost != lost
    replacements(lab, {lost, ack_lost})
    until("final acknowledgement", lambda: drained(lab), 70)
    with apis(lab) as callers:
        for caller in callers:
            assert caller.submit("one-repair", order) == (*accepted[:2], True)
            status, _, raw = caller.request("GET", "/orders/" + entry["id"])
            assert status == 200 and json.loads(raw) == entry
    assert lab.sql("SELECT last_value FROM final_ack") == "2"
    assert lab.sql(DEAD) == "" and drained(lab)
    return dict(
        api_sigkills=1,
        worker_sigkills=2,
        exit_codes=[137] * 3,
        failed_receipt_entries=5,
        queue_to_dead_letter_attempts=2,
        dead_letter_to_queue_attempts_after_repair=2,
        reader_replay_status=403,
        wrong_revision_status=412,
        operator_requests=12,
        operator_successes=1,
        already_replayed=11,
        late_requests_rejected=2,
        replay_history=1,
        restored_original_delivery=True,
        ack_attempts=2,
        **verify_ledger(lab, [entry]),
    )


def exercise():
    with ephemeral() as lab:
        return interrupt(lab)


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    print(json.dumps(exercise(), indent=2))
