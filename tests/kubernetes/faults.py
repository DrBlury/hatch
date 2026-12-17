"""Interrupt a verified application container while its database backend is blocked."""
from __future__ import annotations

import json
import random
import re
import time

from client import ready_pods, pods
from cluster import NS, until


def blocked(lab, release="shop"):
    if release not in ("shop", "inventorylab", "reservations", "settlement", "intake"):
        raise ValueError("unexpected test release")
    user = "app" if release == "shop" else release
    return lab.sql(f"""
        SELECT host(client_addr) FROM pg_stat_activity
        WHERE usename='{user}' AND wait_event='PgSleep' AND state='active'
        ORDER BY client_addr
    """).splitlines()


def load_barriers(lab):
    # A worker may have finished one order and started another between kubectl
    # calls. Sample only the first half of the 8s barrier, and match the exact
    # statement on the same connection again immediately before the signal.
    rows = lab.sql("""
        SELECT host(client_addr), pid, extract(epoch FROM query_start)
        FROM pg_stat_activity
        WHERE usename='app' AND wait_event='PgSleep' AND state='active'
          AND query LIKE 'INSERT INTO hatch_receipts%'
          AND query_start > statement_timestamp() - interval '4 seconds'
        ORDER BY client_addr, pid
    """)
    return [tuple(line.split("|")) for line in rows.splitlines()]


class AppContainer:
    """Identify an application task in our private cluster before any signal."""

    def __init__(self, lab, pod, role, release="shop"):
        if not __debug__:
            raise RuntimeError("run the lab with assertions enabled")
        if release not in ("shop", "inventorylab", "reservations", "settlement", "intake") or role not in ("api", "worker"):
            raise ValueError("unexpected lab target")
        lab.guard()
        self.lab = lab
        self.name = pod["metadata"]["name"]
        assert self.name.startswith(f"{release}-{role}-")
        assert pod["metadata"]["namespace"] == NS and pod["spec"]["nodeName"] == lab.node
        assert all("configMap" in v for v in pod["spec"].get("volumes", []))
        spec, = pod["spec"]["containers"]
        assert spec["name"] == "service" and spec["securityContext"]["readOnlyRootFilesystem"]
        self.uid = pod["metadata"]["uid"]
        task, = pod["status"]["containerStatuses"]
        self.cid = task["containerID"].removeprefix("containerd://")
        assert re.fullmatch("[a-f0-9]{64}", self.cid)
        self.check_running()

    def status(self):
        info = json.loads(self.lab.run("docker", "exec", self.lab.node, "crictl",
                                       "inspect", "-o", "json", self.cid))["status"]
        labels = info["labels"]
        if (info["id"] != self.cid or labels["io.kubernetes.pod.uid"] != self.uid
                or labels["io.kubernetes.pod.namespace"] != NS or labels["io.kubernetes.pod.name"] != self.name
                or labels["io.kubernetes.container.name"] != "service"):
            raise RuntimeError("no matching test container")
        return info

    def check_running(self):
        if self.status()["state"] != "CONTAINER_RUNNING":
            raise RuntimeError("the expected container is no longer running")

    def kill(self):
        self.lab.run("docker", "exec", self.lab.node, "ctr", "-n", "k8s.io",
                     "tasks", "kill", "--signal", "SIGKILL", self.cid)

        def dead():
            value = self.status()
            return value.get("exitCode") if value["state"] == "CONTAINER_EXITED" else None

        code = until("killed container", dead, 10, 0.1)
        if code != 137:
            raise RuntimeError(f"unexpected exit code {code} for {self.name}")
        return code


def stop_worker(lab, ip, phase, release="shop", role="worker", *, barrier=None):
    if role not in ("api", "worker") or (role == "api" and release != "inventorylab"):
        raise ValueError("expected an application container in the test release")
    pod, = [x for x in pods(lab, role, release) if x["status"].get("podIP") == ip]
    task = AppContainer(lab, pod, role, release)
    checked = time.monotonic()
    if barrier is not None:
        assert phase == "load" and release == "shop" and role == "worker" and barrier[0] == ip
        if barrier not in load_barriers(lab) or time.monotonic() - checked >= 3:
            return None  # The statement aged out before a signal. Select a fresh barrier.
    elif ip not in blocked(lab, release):
        raise RuntimeError("no matching suspended test session")
    print(f"SIGKILL {phase} {task.name} while processing", flush=True)
    task.kill()

    if barrier is not None and time.monotonic() - checked >= 4:
        raise RuntimeError("could not confirm SIGKILL within the active receipt barrier")

    # Delete the Pod too. A container restart alone could still see an emptyDir.
    lab.kube("delete", "pod", task.name, "--wait=false")
    until("database backend detected the disconnect", lambda: ip not in blocked(lab, release), 10, 0.2)
    return task.uid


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
    deadline = time.monotonic() + 150
    while len(removed) < count:
        time.sleep(rng.uniform(0.1, 0.5))
        barrier = rng.choice(until("an active test handler", lambda: load_barriers(lab),
                                   max(0, deadline - time.monotonic()), 0.15))
        uid = stop_worker(lab, barrier[0], "load", barrier=barrier)
        if uid is not None:
            assert uid not in removed
            removed.add(uid)
    lab.sql("SELECT nextval('test_load_released')")
    replacements(lab, removed)
    return removed
