"""An external ledger of expected results, built only from successful HTTP replies."""
from __future__ import annotations

import collections
import concurrent.futures
import json
import random

from client import Client, forward
from cluster import until
from faults import concurrent_kills


def ledger_entry(order_id, submission, order):
    assert order_id.isalnum() and submission.isalnum()
    return dict(id=order_id, correlation_id=submission, sku=order["sku"], state="priced",
                quantity=order["quantity"], total_cents=order["unit_price_cents"] * order["quantity"])


def repeat(clients):
    body = {"sku": "one-write", "quantity": 2, "unit_price_cents": 1299}
    key = "one-shared-key"
    for client in clients:
        assert client.request("POST", "/orders", body=body)[0] == 400
        assert client.request("POST", "/orders", body=body, key=key, token="wrong")[0] == 401
    with concurrent.futures.ThreadPoolExecutor(12) as pool:
        results = list(pool.map(lambda i: clients[i % 2].submit(key, body), range(24)))
    assert len({r[:2] for r in results}) == 1
    assert sum(1 for r in results if not r[2]) == 1
    assert clients[1].request("POST", "/orders", body={**body, "quantity": 3}, key=key)[0] == 409
    return ledger_entry(*results[0][:2], body)


def traffic(lab, clients, n, kills, seed):
    rng = random.Random(seed)
    barriers = set(rng.sample(range(min(n, max(20, n // 5))), 3 * kills))
    orders = [{"sku": f"sample-kill-{i}" if i in barriers else f"item-{rng.randrange(37)}",
               "quantity": rng.randint(1, 23), "unit_price_cents": rng.randint(1, 100000)}
              for i in range(n)]

    def send(i):
        key = f"order-{i}"
        client = clients[i % 2]
        order_id, submission, _ = client.submit(key, orders[i])
        if i % 20 == 0:
            assert clients[1 - i % 2].submit(key, orders[i]) == (order_id, submission, True)
        return ledger_entry(order_id, submission, orders[i])

    with concurrent.futures.ThreadPoolExecutor(13) as pool:
        attempts = pool.submit(concurrent_kills, lab, kills, seed)
        accepted = []
        for result in pool.map(send, range(n)):
            accepted.append(result)
            if len(accepted) % 1000 == 0:
                print(f"{len(accepted)} load submissions accepted", flush=True)
        killed = attempts.result()
        assert len(killed) == kills
    return accepted, killed


def drained(lab):
    return lab.sql("SELECT count(*) FROM protoflow.messages") == "0"


def verify_ledger(lab, expected):
    until("all inputs to settle", lambda: drained(lab), 600, 2)
    pending, failed, inbox = map(int, lab.sql("""
        SELECT (SELECT count(*) FROM protoflow.messages),
               (SELECT count(*) FROM protoflow.dead_letter_queue),
               (SELECT count(*) FROM protoflow.inbox)
    """).split("|"))
    assert (pending, failed, inbox) == (0, 0, 3 * len(expected)), (pending, failed, inbox)
    entries = [json.loads(row) for row in lab.sql(
        "SELECT convert_from(data,'UTF8') FROM hatch_receipts ORDER BY id").splitlines()]
    by_id = {entry["id"]: entry for entry in expected}
    assert len(by_id) == len(expected) == len(entries), (len(by_id), len(expected), len(entries))
    for entry in entries:
        assert entry == by_id.pop(entry["id"]), entry
    assert not by_id
    sales = collections.defaultdict(lambda: [0, 0, 0])
    for entry in expected:
        totals = sales[entry["sku"]]
        totals[0] += 1
        totals[1] += entry["quantity"]
        totals[2] += entry["total_cents"]
    for row in lab.sql("SELECT sku,orders,units,cents FROM hatch_sales").splitlines():
        sku, *totals = row.split("|")
        assert list(map(int, totals)) == sales.pop(sku), (sku, totals)
    assert not sales
    ssl = lab.sql("""SELECT bool_and(s.ssl) FROM pg_stat_activity a JOIN pg_stat_ssl s USING(pid)
                     WHERE a.usename='app'""")
    assert ssl == "t"
    counts = lab.sql("SELECT count(*),count(DISTINCT instance) FROM protoflow.activity").split("|")
    print(f"Matched {len(entries)} accepted IDs, payloads, correlations and all SKU totals", flush=True)
    return dict(orders=len(expected), receipts=len(entries), units=sum(o["quantity"] for o in expected),
                cents=sum(o["total_cents"] for o in expected), missing=0, duplicate_effects=0,
                pending=pending, dead_letters=failed, inbox=inbox, activity_rows=int(counts[0]),
                instances_in_activity=int(counts[1]), app_tls=True)


def verify(lab, expected):
    record = verify_ledger(lab, expected)
    attempts = lab.sql("""
        SELECT (SELECT last_value FROM test_submit), (SELECT last_value FROM test_before),
               (SELECT last_value FROM test_after), (SELECT last_value FROM test_delete)
    """)
    # At least one real retry on both sides. No handler re-entry on committed work.
    publish, before, after, ack = map(int, attempts.split("|"))
    assert (publish, before, after, ack) == (2, 2, 1, 2), attempts
    return dict(publish_attempts=publish, precommit_attempts=before, postcommit_attempts=after,
                postcommit_ack_attempts=ack, **record)


def trace(lab, entry):
    with forward(lab, "deployment/shop-api", 8081) as port:
        client = Client(port, lab.read_token)
        path = "/api/events?correlation_id=" + entry["correlation_id"]
        assert client.request("GET", path, token=lab.token)[0] == 401
        code, _, raw = client.request("GET", path)
        assert code == 200 and b"unit_price_cents" not in raw
        response = json.loads(raw)
        assert response["shared"] and len(response["items"]) == 4, response
        names = {event["instance"] for event in response["items"]}
        assert any(p.startswith("shop-api-") for p in names)
        assert any(p.startswith("shop-worker-") for p in names)
        assert all(e["correlation_id"] == entry["correlation_id"] for e in response["items"])
        assert json.loads(client.request("GET", "/api/dlq/summary")[2])["total"] == 0
