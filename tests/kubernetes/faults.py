"""Interrupt a verified application container while its database backend is blocked."""
from __future__ import annotations

import json
import random
import re
import time

from client import ready_pods, pods
from cluster import NS, until


def blocked(lab, release="shop"):
    if release not in ("shop", "inventorylab", "reservations"):
        raise ValueError("unexpected test release")
    user = "app" if release == "shop" else release
    return lab.sql(f"""
        SELECT host(client_addr) FROM pg_stat_activity
        WHERE usename='{user}' AND wait_event='PgSleep' AND state='active'
        ORDER BY client_addr
    """).splitlines()


def stop_worker(lab, ip, phase, release="shop", role="worker"):
    lab.guard()
    if role not in ("api", "worker") or (role == "api" and release != "inventorylab"):
        raise ValueError("expected an application container in the test release")
    pod, = [x for x in pods(lab, role, release) if x["status"]["podIP"] == ip]
    name = pod["metadata"]["name"]
    assert pod["spec"]["nodeName"] == lab.node and name.startswith(release + "-" + role + "-")
    assert all("configMap" in v for v in pod["spec"].get("volumes", []))
    assert pod["spec"]["containers"][0]["securityContext"]["readOnlyRootFilesystem"]
    uid = pod["metadata"]["uid"]
    container = pod["status"]["containerStatuses"][0]["containerID"].removeprefix("containerd://")
    assert re.fullmatch("[a-f0-9]{64}", container)
    info = json.loads(lab.run("docker", "exec", lab.node, "crictl", "inspect", "-o", "json", container))["status"]
    labels = info["labels"]
    if (info["id"] != container or labels["io.kubernetes.pod.uid"] != uid
            or labels["io.kubernetes.pod.namespace"] != NS or labels["io.kubernetes.pod.name"] != name
            or labels["io.kubernetes.container.name"] != "service" or ip not in blocked(lab, release)):
        raise RuntimeError("no matching suspended test container")
    print(f"SIGKILL {phase} {name} while processing", flush=True)
    lab.run("docker", "exec", lab.node, "ctr", "-n", "k8s.io", "tasks", "kill", "--signal", "SIGKILL", container)

    def dead():
        status = json.loads(lab.run("docker", "exec", lab.node, "crictl", "inspect", "-o", "json", container))["status"]
        return status.get("exitCode") if status["state"] == "CONTAINER_EXITED" else None

    assert until("killed container", dead, 10, 0.1) == 137
    # Delete the Pod too. A container restart alone could still see an emptyDir.
    lab.kube("delete", "pod", name, "--wait=false")
    until("database backend detected the disconnect", lambda: ip not in blocked(lab, release), 10, 0.2)
    return uid


def interrupt(lab, client, phase):
    sku = "stop-" + phase
    order = {"sku": sku, "quantity": 3, "unit_price_cents": 709}
    order_id, submission, replay = client.submit(sku, order)
    assert not replay
    ip, = until(phase + " transaction barrier", lambda: blocked(lab), 30, 0.1)
    # Check what another process can see before sending SIGKILL.
    visible = lab.sql(f"""
      SELECT count(*) FROM hatch_sales WHERE sku='{sku}';
      SELECT count(*) FROM hatch_receipts WHERE id='{order_id}';
      SELECT topic FROM protoflow.messages WHERE convert_from(payload,'UTF8')::jsonb->>'sku'='{sku}'
    """)
    expected = {"publish": "0\n0\norders.created", "before": "0\n0\norders.priced", "after": "1\n1\norders.priced"}
    assert visible == expected[phase], (phase, visible)
    uid = stop_worker(lab, ip, phase)
    assert client.submit(sku, order) == (order_id, submission, True)
    return order_id, submission, order, uid


def replacements(lab, killed):
    live = {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3)}
    assert len(live) == 3 and not live.intersection(killed)


def concurrent_kills(lab, count, seed):
    rng = random.Random(seed)
    removed = set()
    for _ in range(count):
        time.sleep(rng.uniform(0.1, 0.5))
        ip = rng.choice(until("an active test handler", lambda: blocked(lab), 100, 0.15))
        removed.add(stop_worker(lab, ip, "load"))
    replacements(lab, removed)
    return removed
