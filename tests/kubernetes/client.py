"""Bounded local port forwards and callers with stable request keys."""
from __future__ import annotations

import contextlib
import http.client
import json
import re
import subprocess
import threading
import time

from cluster import NS, until


@contextlib.contextmanager
def forward(lab, resource, port):
    log = lab.root / f'forward-{resource.replace("/", "-")}-{port}.log'
    with log.open("w") as output, subprocess.Popen(
        ["kubectl", "--context", lab.context, "-n", NS, "port-forward",
         "--address=127.0.0.1", resource, f":{port}"], env=lab.env, stdout=output, stderr=output
    ) as process:
        def ready():
            line = log.read_text()
            if process.poll() is not None:
                raise RuntimeError(f"kubectl port-forward stopped {line[:250]}")
            match = re.search(r"Forwarding from 127\.0\.0\.1:(\d+)", line)
            return int(match.group(1)) if match else None

        try:
            yield until(f"port-forward {resource}", ready, 30, 0.1)
        finally:
            process.terminate()
            try:
                process.wait(5)
            except subprocess.TimeoutExpired:
                process.kill()


class Client:
    def __init__(self, port, token):
        self.port = port
        self.token = token
        self.local = threading.local()

    def request(self, method, path, *, key="", body=None, token=None, extra=None, attempts=4):
        headers = {"Accept": "application/json", "Authorization": "Bearer " + (self.token if token is None else token)}
        payload = None
        if key:
            headers["Idempotency-Key"] = key
        if body is not None:
            payload = json.dumps(body, separators=(",", ":")).encode()
            headers["Content-Type"] = "application/json"
        headers.update(extra or {})
        for attempt in range(attempts):
            try:
                if getattr(self.local, "conn", None) is None:
                    self.local.conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=15)
                conn = self.local.conn
                conn.request(method, path, body=payload, headers=headers)
                response = conn.getresponse()
                result = response.status, response.headers, response.read()
                if response.status not in (502, 503, 504) or attempt + 1 == attempts:
                    return result
            except (OSError, http.client.HTTPException):
                if attempt + 1 == attempts:
                    raise
            if getattr(self.local, "conn", None):
                self.local.conn.close()
                self.local.conn = None
            time.sleep(0.15 * (attempt + 1))

    def submit(self, key, order):
        code, headers, raw = self.request("POST", "/orders", key=key, body=order)
        assert code == 202, (code, raw[:200])
        result = json.loads(raw)
        assert headers.get("Location") == "/orders/" + result["id"]
        assert headers.get("Hatch-Event") == "published"
        submission = headers.get("Hatch-Submission-ID")
        assert submission and result["state"] == "accepted"
        return result["id"], submission, headers.get("Idempotency-Replayed") == "true"


def pods(lab, role, release="shop"):
    selector = f"app.kubernetes.io/instance={release},app.kubernetes.io/component={role}"
    return json.loads(lab.kube("get", "pods", "-l", selector, "-o", "json"))["items"]


def ready_pods(lab, role, count, release="shop"):
    def healthy():
        all_pods = pods(lab, role, release)
        if len(all_pods) != count:
            return False
        for pod in all_pods:
            status = pod["status"].get("containerStatuses", [])
            if "deletionTimestamp" in pod["metadata"] or not status or not status[0].get("ready"):
                return False
        return all_pods

    return until(f"{count} healthy {role} pods", healthy, 150)


@contextlib.contextmanager
def apis(lab, release="shop"):
    # Explicitly address different pods. A Service port-forward can stick to one replica.
    with contextlib.ExitStack() as stack:
        yield [Client(stack.enter_context(forward(lab, "pod/" + pod["metadata"]["name"], 8080)), lab.tokens[release])
               for pod in ready_pods(lab, "api", 2, release)]
