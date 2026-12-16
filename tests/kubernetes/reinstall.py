"""Lose every process in a throwaway installation, including the HTTP replies."""

import concurrent.futures
import http.client
import json
import time

from client import apis, pods, ready_pods
from cluster import HERE, NS, ephemeral, until
from faults import AppContainer
from proof import ledger_entry, trace, verify


def stop_all(lab, tasks, start):
    lab.guard()
    for task in tasks:
        task.check_running()
    assert len(tasks) == len({task.cid for task in tasks}) == 5
    jobs = barriers(lab)
    assert len(jobs) == 5 and len(set(jobs)) == 4
    assert {p["status"]["podIP"] for p in pods(lab, "worker")} <= set(jobs)
    assert time.monotonic() - start < 10  # before the generated statement timeout
    with concurrent.futures.ThreadPoolExecutor(5) as pool:
        exits = list(pool.map(AppContainer.kill, tasks))
    assert exits == [137] * 5 and time.monotonic() - start < 14
    return exits


def barriers(lab):
    return lab.sql("""SELECT host(client_addr) FROM pg_stat_activity
        WHERE usename='app' AND wait_event='PgSleep' AND state='active'
        ORDER BY client_addr,pid""").splitlines()


def no_reply(client, key, data):
    conn = http.client.HTTPConnection("127.0.0.1", client.port, timeout=15)
    payload = json.dumps(data, separators=(",", ":")).encode()
    conn.request(
        "POST",
        "/orders",
        body=payload,
        headers={
            "Authorization": "Bearer " + client.token,
            "Idempotency-Key": key,
            "Content-Type": "application/json",
            "Accept": "application/json",
        },
    )
    return conn  # Intentionally never call getresponse.


def snapshot(lab):
    return lab.sql("""SELECT topic,convert_from(payload,'UTF8')::jsonb->>'sku' AS sku
        FROM protoflow.messages ORDER BY topic,sku;
        SELECT count(*),sum(orders) FROM hatch_sales;
        SELECT count(*) FROM hatch_receipts;
        SELECT count(*),count(result) FROM protoflow.inbox;
        SELECT count(*) FROM protoflow.dead_letter_queue""")


def exercise():
    with ephemeral() as lab:
        lab.prepare()
        lab.sql((HERE / "barriers.sql").read_text())
        lab.sql("""
            CREATE SEQUENCE extra_receipt; CREATE SEQUENCE lost_admission;
            GRANT USAGE ON SEQUENCE extra_receipt,lost_admission TO app;
            CREATE FUNCTION stop_extra() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN
                IF convert_from(NEW.data,'UTF8')::jsonb->>'sku'='extra-before' AND nextval('extra_receipt')=1
                THEN PERFORM pg_sleep(60); END IF;
                RETURN NEW;
            END $$;
            CREATE TRIGGER extra BEFORE INSERT ON hatch_receipts FOR EACH ROW EXECUTE FUNCTION stop_extra();
            CREATE FUNCTION stop_admit() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN
                IF nextval('lost_admission')=6 THEN PERFORM pg_sleep(60); END IF;
                RETURN NEW;
            END $$;
            CREATE TRIGGER admission BEFORE UPDATE OF result ON protoflow.inbox FOR EACH ROW EXECUTE FUNCTION stop_admit();
        """)
        workers = ready_pods(lab, "worker", 3)
        api = ready_pods(lab, "api", 2)
        old = workers + api
        tasks = [AppContainer(lab, p, "worker") for p in workers] + [AppContainer(lab, p, "api") for p in api]
        assert len({p["metadata"]["uid"] for p in old}) == 5
        skus = ["stop-before", "stop-after", "extra-before", "stop-publish", "lost-after", "lost-before"]
        orders = [{"sku": sku, "quantity": i + 1, "unit_price_cents": 197 + i} for i, sku in enumerate(skus)]
        responses = []
        with apis(lab) as clients:
            committed = no_reply(clients[0], skus[4], orders[4])
            until(
                "first request settled without reading a response",
                lambda: (
                    lab.sql("SELECT count(*) FROM hatch_receipts; SELECT count(*) FROM protoflow.messages")
                    == "1\n0"
                ),
                30,
                0.2,
            )
            committed.close()
            start = time.monotonic()
            for i in range(4):
                reply = clients[i % 2].submit(skus[i], orders[i])
                assert not reply[2]
                responses.append(reply[:2])
            until(
                "all three worker containers in active transactions",
                lambda: len(barriers(lab)) == 4,
                5,
                0.08,
            )
            uncommitted = no_reply(clients[1], skus[5], orders[5])
            try:
                until("last request in flight", lambda: len(barriers(lab)) == 5, 3, 0.05)
                visible = snapshot(lab)
                assert visible.splitlines() == (
                    [
                        "orders.created|stop-publish",
                        "orders.priced|extra-before",
                        "orders.priced|stop-after",
                        "orders.priced|stop-before",
                        "2|2",
                        "2",
                        "11|5",
                        "0",
                    ]
                ), visible
                print(
                    "Five committed admissions and two visible sales. Dropping every application pod.",
                    flush=True,
                )
                assert (
                    lab.sql("SELECT count(*) FROM protoflow.messages WHERE locked_until>clock_timestamp()")
                    == "4"
                )
                exits = stop_all(lab, tasks, start)
            finally:
                uncommitted.close()
        lab.guard()
        lab.run("helm", "uninstall", "shop", "--wait", "-n", NS, "--kube-context", lab.context)
        until("every worker and API pod gone", lambda: not pods(lab, "worker") and not pods(lab, "api"))
        now = snapshot(lab)
        assert now == visible, now
        until(
            "every old lease expired",
            lambda: (
                lab.sql("SELECT count(*) FROM protoflow.messages WHERE locked_until>clock_timestamp()") == "0"
            ),
            60,
        )
        assert snapshot(lab) == visible and not pods(lab, "worker") and not pods(lab, "api")
        print("Zero application pods and no live leases. Reinstalling from the same chart.", flush=True)
        lab.helm()
        fresh = ready_pods(lab, "worker", 3) + ready_pods(lab, "api", 2)
        assert {p["metadata"]["uid"] for p in fresh}.isdisjoint({p["metadata"]["uid"] for p in old})
        expected = []
        with apis(lab) as clients:
            for i, body in enumerate(orders):
                oid, cid, replayed = clients[1 - i % 2].submit(skus[i], body)
                assert replayed == (i < 5)
                if i < 4:
                    assert (oid, cid) == responses[i]
                assert clients[i % 2].submit(skus[i], body) == (oid, cid, True)
                expected.append(ledger_entry(oid, cid, body))
        record = verify(lab, expected)
        assert (
            lab.sql("SELECT last_value FROM extra_receipt; SELECT last_value FROM lost_admission") == "2\n7"
        )
        for item in expected:
            trace(lab, item)
        return dict(
            api_sigkills=2,
            worker_sigkills=3,
            exit_codes=exits,
            zero_pods_and_expired_leases=True,
            prior_admissions=5,
            prior_receipts=2,
            unread_responses=2,
            unread_replayed=1,
            unread_new=1,
            all_pods_replaced=True,
            interrupted_leases=4,
            traces_checked=len(expected),
            **record,
        )


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("use normal assertions")
    print(json.dumps(exercise(), indent=2))
