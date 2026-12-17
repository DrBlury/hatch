"""Run with python3 -B tests/kubernetes/run.py. No external cluster is supported."""
import argparse
import json
import pathlib
import sys
import time

import autoscale
import cases
import holds
import partners
import outages
import operators
import intake
import settlement
import preflight
import reinstall
import repeated
import replay
import stalled
import standby
import transfers
from client import apis, ready_pods
from cluster import ephemeral, HERE
from faults import interrupt, replacements
from proof import ledger_entry, repeat, trace, traffic, verify


def exercise(lab, options):
    lab.prepare()
    ready_pods(lab, "worker", 3)
    lab.sql((HERE / "barriers.sql").read_text())
    killed = set()
    with apis(lab) as clients:
        expected = [repeat(clients)]
        print("24 concurrent requests with the same key returned one submission", flush=True)
        for phase in ("publish", "before", "after"):
            order_id, submission, order, uid = interrupt(lab, clients[0], phase)
            killed.add(uid)
            expected.append(ledger_entry(order_id, submission, order))
            replacements(lab, killed)
        results, more = traffic(lab, clients, options.orders - len(expected), options.kills, options.seed)
        killed.update(more)
        expected.extend(results)
    replacements(lab, killed)
    assert len(killed) == 3 + options.kills
    record = verify(lab, expected)
    trace(lab, expected[0])

    # Restart every application replica. The original submitter's response
    # and shared activity must still be readable after all its local state is gone.
    lab.kube("rollout", "restart", "deployment/shop-api", "deployment/shop-worker")
    for role in ["worker", "api"]:
        lab.kube("rollout", "status", "deployment/shop-" + role, "--timeout=150s")
    with apis(lab) as clients:
        original = expected[0]
        order = {"sku": "one-write", "quantity": 2, "unit_price_cents": 1299}
        assert clients[0].submit("one-shared-key", order) == (original["id"], original["correlation_id"], True)
        status, _, receipt = clients[1].request("GET", "/orders/" + original["id"])
        assert status == 200 and json.loads(receipt) == original
    trace(lab, expected[0])
    result = dict(primary=record, rollout=lab.preflight, seed=options.seed, primary_sigkills=len(killed),
                  concurrent_replays=23, additional_replays=(len(results) + 19) // 20,
                  rolling_restart=True, shared_trace=True)
    expected.append(replay.review(lab))
    result["dead_letter_recovery"] = True
    print("Read-only replay denied. One reviewed retry recovered the order", flush=True)
    if options.keda:
        autoscale.install(lab)
        result["scaler_preflight"] = preflight.verify(lab, scaling=True)
        extra, duration = autoscale.scale_to_zero(lab)
        expected.extend(extra)
        burst, count = autoscale.warm_burst(lab)
        expected.extend(burst)
        result["autoscaling"] = dict(orders=len(extra), seconds_to_drain=duration, returned_to_zero=True,
                                     ignored_unrelated_and_delayed=True, warm_workers=1, burst_orders=len(burst),
                                     ready_workers_observed_during_burst=count)
    result["graceful_shutdown"], entry = outages.drain(lab)
    expected.append(entry)
    result["storage_restart"], recovered = outages.database(lab)
    expected.extend(recovered)
    result["read_only_storage"], entry = outages.read_only(lab)
    expected.append(entry)
    result["final"] = verify(lab, expected)
    if options.cases:
        result["reservations"] = cases.reservations(lab)
        result["inventory"] = cases.inventory(lab)
        result["external_delivery"], receipts = partners.exercise(lab)
        expected.extend(receipts)
        result["including_partner"] = verify(lab, expected)
    inventory = result.get("inventory", {})
    result["worker_sigkills"] = (len(killed) + inventory.get("worker_sigkills", 0)
                                 + result.get("external_delivery", {}).get("worker_sigkills", 0))
    result["api_sigkills"] = inventory.get("api_sigkills", 0)
    return result


def main():
    if not __debug__:
        sys.exit("Run the recovery assertions without python -O")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--orders", type=int, default=10000, help="Primary workload, including the control orders")
    parser.add_argument("--seed", type=int, default=117)
    parser.add_argument("--kills", type=int, default=3, help="Additional mid-handler deaths during load")
    parser.add_argument("--keda", action="store_true", help="Also install KEDA in the temporary cluster")
    parser.add_argument("--cases", action="store_true", help="Build and run a custom API and ordered inventory service")
    parser.add_argument("--node-stall", action="store_true", help="Also pause one node in a separate two-node cluster")
    parser.add_argument("--failover", action="store_true", help="Promote a synchronous PostgreSQL standby on another lab node")
    parser.add_argument("--interruptions", action="store_true",
                        help="Exercise restarts, holds, sign-in, joins, dead-letter recovery and imported dispatch")
    parser.add_argument("--report", type=pathlib.Path, help="Optional path for a new non-secret JSON result")
    options = parser.parse_args()
    if not 50 <= options.orders <= 15000 or not 1 <= options.kills <= 6:
        parser.error("Choose 50–15000 orders and 1–6 additional kills")
    if options.report and options.report.exists():
        parser.error("Report path already exists")
    start = time.monotonic()
    with ephemeral() as lab:
        result = exercise(lab, options)
    if options.node_stall:
        result["node_stall"] = stalled.exercise()
    if options.failover:
        result["failover"] = standby.exercise()
    if options.interruptions:
        # Keep independent databases and totals, including their own kill counts.
        result["reinstall"] = reinstall.exercise()
        result["repeated"] = repeated.exercise()
        result["automatic_hold"] = holds.exercise()
        with ephemeral() as lab:
            lab.prepare()
            result["operator_sign_in"] = operators.exercise(lab)
            result["settlement"] = settlement.exercise(lab)
        result["transfers"] = transfers.exercise()
        result["imported_dispatch"] = intake.exercise()
    result["elapsed_seconds"] = round(time.monotonic() - start, 1)
    report = json.dumps(result, indent=2)
    if options.report:
        with options.report.open("x") as output:
            print(report, file=output)
    print(report, flush=True)


if __name__ == "__main__":
    main()
