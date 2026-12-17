"""Use a private issuer and proxy to race two signed, topic-scoped decisions."""
from __future__ import annotations

import concurrent.futures
import contextlib
import http.client
from http.cookies import SimpleCookie
import json
import re
import secrets
import ssl
import sys
import threading
from urllib.parse import urlsplit

from client import apis, forward, pods, ready_pods
from cluster import NS, HERE, ephemeral, until
from preflight import credentials
from proof import drained
from repeated import receipt, submit

ORIGIN = "https://review.recovery:8443"
ISSUER = "https://identity.recovery:9443"
SETTINGS = """
existingSecret: private-orders
databaseCA: database-ca
transactions:
  requireSchema: true
operations:
  oidc:
    enabled: true
    existingSecret: hatch-oidc
    ca: identity-root
    proxyNamespace: recovery
    proxyName: private-console
"""


def fixture(lab, client_secret, login):
    # A standalone, stdlib-only test fixture. Its image has no private keys.
    lab.guard()
    arch = lab.kube("get", "node", lab.node, "-o", "jsonpath={.status.nodeInfo.architecture}")
    assert arch in {"arm64", "amd64"}
    folder = lab.root / "console"
    folder.mkdir()
    (folder / "main.go").write_bytes((HERE / "console.go.example").read_bytes())
    lab.run("go", "build", "-trimpath", "-o", "console", "main.go", cwd=folder, timeout=300,
            extra_env={"GOOS": "linux", "GOARCH": arch, "CGO_ENABLED": "0"})
    (folder / "Dockerfile").write_text('FROM scratch\nCOPY console /console\nUSER 65532:65532\nENTRYPOINT ["/console"]\n')
    image = lab.image + "-console"
    lab.images.append(image)
    lab.run("docker", "build", "-t", image, ".", cwd=folder)
    lab.load_images(image)
    lab.run("openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-keyout", "identity.key",
            "-out", "identity.crt", "-subj", "/CN=identity", "-days", "1", "-addext",
            "subjectAltName=DNS:identity.recovery,DNS:review.recovery")
    ca = (lab.root / "identity.crt").read_text()
    lab.secret("identity-test", {"server.key": (lab.root / "identity.key").read_text(), "server.crt": ca,
                                 "client": client_secret, "test": login})
    lab.resource(dict(apiVersion="v1", kind="ConfigMap", metadata=dict(name="identity-root"), data={"ca.crt": ca}))
    labels = {"app.kubernetes.io/name": "private-console"}
    lab.resource(dict(apiVersion="v1", kind="Service", metadata=dict(name="identity"), spec=dict(
        selector=labels, ports=[dict(port=9443, targetPort=9443)])))
    lab.resource(dict(apiVersion="v1", kind="Pod", metadata=dict(name="console", labels=labels), spec=dict(
        automountServiceAccountToken=False,
        securityContext=dict(runAsNonRoot=True, fsGroup=65532, seccompProfile=dict(type="RuntimeDefault")),
        volumes=[dict(name="credentials", secret=dict(secretName="identity-test", defaultMode=0o440))],
        containers=[dict(name="console", image=image, imagePullPolicy="Never",
                         securityContext=dict(readOnlyRootFilesystem=True, allowPrivilegeEscalation=False,
                                              capabilities=dict(drop=["ALL"])),
                         volumeMounts=[dict(name="credentials", mountPath="/mounted", readOnly=True)],
                         readinessProbe=dict(tcpSocket=dict(port=9443), periodSeconds=1))])))
    lab.kube("wait", "pod/console", "--for=condition=Ready", "--timeout=80s")


def install(lab, login):
    client_secret = secrets.token_hex(32)
    fixture(lab, client_secret, login)
    service = {k: v for k, v in lab.service_values.items() if not k.startswith("PROTOFLOW_OPERATIONS_")}
    policy = dict(service="orders", issuer=ISSUER, origin=ORIGIN, client_id="review", grants=[
        dict(service="orders", subject=actor, role=role, topics=[topic])
        for actor, role, topic in [("reader", "read", "orders.created"), ("other-team", "replay", "orders.priced"),
                                   ("alex", "replay", "orders.created"), ("riley", "replay", "orders.created")]])
    oidc = {"HATCH_OIDC_CONFIG": json.dumps(policy, separators=(",", ":")), "HATCH_OIDC_CLIENT_SECRET": client_secret}
    values = lab.root / "operators.yaml"
    values.write_text(lab.image_values() + SETTINGS)
    hatch = str(lab.root / "hatch")
    # A deployment adding individual sessions also needs the session grants.
    lab.sql(lab.run(hatch, "cluster", "grants", "--role", "app", "--oidc", cwd=lab.service))
    with credentials(lab, "service", service) as app, credentials(lab, "oidc", oidc) as sign_in:
        lab.run(hatch, "cluster", "--oidc", "--check", app, cwd=lab.service)
        lab.run(hatch, "cluster", "--for", "oidc", "--check", sign_in, cwd=lab.service)
        for secret, path in [("private-orders", app), ("hatch-oidc", sign_in)]:
            lab.kube("create", "secret", "generic", secret, "--from-env-file=" + path, quiet=True)
        with forward(lab, "pod/store", 5432) as port:
            raw = lab.run(hatch, "cluster", "preflight", "--context", lab.context, "--namespace", NS,
                          "--values", str(values), "--service-file", app, "--via", f"127.0.0.1:{port}",
                          "--ca", str(lab.root / "ca.crt"), "--json", cwd=lab.service)
            assert json.loads(raw)["ready"] and client_secret not in raw
    lab.helm(extra=("-f", str(values)))
    for role, count in (("api", 2), ("worker", 3)):
        for pod in ready_pods(lab, role, count):
            service = pod["spec"]["containers"][0]
            names = {e["name"] for e in service["env"]}
            assert not {"PROTOFLOW_OPERATIONS_READ_TOKEN", "PROTOFLOW_OPERATIONS_TOKEN"} & names
            assert ("HATCH_OIDC_CONFIG_FILE" in names) == (role == "api")
            assert ("HATCH_OIDC_PROXY" in names) == (role == "api")
            assert ("operator-login" in {m["name"] for m in service.get("volumeMounts", [])}) == (role == "api")
    print("Signed console rollout passed preflight. Only API pods received operator credentials", flush=True)


class Tunnel(http.client.HTTPSConnection):
    """Dial the isolated port forward but verify the in-cluster TLS hostname."""

    def __init__(self, origin, port, roots):
        url = urlsplit(origin)
        super().__init__(url.hostname, url.port, timeout=12, context=roots)
        connect = self._create_connection
        self._create_connection = lambda _, *a, **k: connect(("127.0.0.1", port), *a, **k)


class Session:
    def __init__(self, lab, actor, login, proxy, issuer, roots):
        self.jar = {}
        self.binding = ""
        self.actor = actor
        self.proxy = Tunnel(ORIGIN, proxy, roots)
        self.idp = Tunnel(ISSUER, issuer, roots)
        self.call("GET", "/api/events", 401, extra={"Authorization": "Bearer " + lab.replay_token})
        authorize = self.call("POST", "/api/auth/start", 200)["url"]
        assert authorize.startswith(ISSUER + "/authorize?")
        self.idp.request("GET", authorize[len(ISSUER):], headers={"X-Lab-Subject": actor, "X-Lab-Login": login})
        response = self.idp.getresponse()
        response.read()
        redirect = response.getheader("Location")
        assert response.status == 302 and redirect.startswith(ORIGIN + "/api/auth/callback?")
        self.call("GET", redirect[len(ORIGIN):], 303)
        self.call("GET", "/api/events", 200)
        assert self.binding

    def close(self):
        self.proxy.close()
        self.idp.close()

    def call(self, method, path, want, *, extra=None):
        headers = {"Origin": ORIGIN, "Sec-Fetch-Site": "same-origin", "X-Protoflow-Session": "1",
                   "Cookie": "; ".join(k + "=" + v for k, v in self.jar.items())}
        if self.binding:
            headers["X-Protoflow-Binding"] = self.binding
        if extra:
            headers.update(extra)
        self.proxy.request(method, path, headers=headers)
        response = self.proxy.getresponse()
        body = response.read()
        assert response.status == want, (self.actor, path.split("?")[0], response.status, want)
        for key, value in response.getheaders():
            if key.lower() == "set-cookie":
                cookies = SimpleCookie()
                cookies.load(value)
                for name, cookie in cookies.items():
                    if cookie.value:
                        assert cookie["secure"] and cookie["httponly"]
                        self.jar[name] = cookie.value
                    else:
                        self.jar.pop(name, None)
        binding = response.getheader("X-Protoflow-Binding")
        if binding:
            assert not self.binding or binding == self.binding
            self.binding = binding
        assert b"private-approval" not in body and b"test-diagnostic" not in body
        if want == 200:
            return json.loads(body)


def decide(lab, login):
    roots = ssl.create_default_context(cafile=str(lab.root / "identity.crt"))
    with contextlib.ExitStack() as stack:
        proxy = stack.enter_context(forward(lab, "pod/console", 8443))
        issuer = stack.enter_context(forward(lab, "pod/console", 9443))
        sessions = {}
        for actor in ("reader", "other-team", "alex", "riley"):
            sessions[actor] = Session(lab, actor, login, proxy, issuer, roots)
            stack.callback(sessions[actor].close)
        reader, other = sessions["reader"], sessions["other-team"]
        page = "/api/dlq?topic=orders.created"
        row, = reader.call("GET", page, 200)["items"]
        assert re.fullmatch(r"[a-f0-9]{64}", row["revision"]) and row["id"].isdigit()
        other.call("GET", page, 404)
        path = f"/api/dlq/{row['id']}/replay?topic=orders.created&revision={row['revision']}"
        headers = {"X-Protoflow-Reason": "fault-fixed"}
        for client in (reader, other):
            client.call("POST", path, 403, extra=headers)
        barrier = threading.Barrier(2, timeout=15)

        def post(actor):
            barrier.wait()
            try:
                sessions[actor].call("POST", path, 404, extra=headers)
                return "gone"
            except http.client.RemoteDisconnected:
                return "lost"

        with concurrent.futures.ThreadPoolExecutor(2) as executor:
            outcomes = dict(zip(("alex", "riley"), executor.map(post, ("alex", "riley"))))
        assert sorted(outcomes.values()) == ["gone", "lost"]
        assert lab.sql("SELECT count(*) FROM protoflow.messages WHERE topic='orders.created'") == "1"
        lab.kube("rollout", "restart", "deployment/shop-api")
        lab.kube("rollout", "status", "deployment/shop-api", "--timeout=120s")
        lab.kube("scale", "deployment/shop-worker", "--replicas=3")
        ready_pods(lab, "worker", 3)
        # Reconnect after replacement, retaining only the old secure cookie.
        reader.proxy.close()
        items = reader.call("GET", "/api/audit?topic=orders.created", 200)["items"]
        matches = [item for item in items if item["queue_id"] == row["id"] and item["action"] == "replay"]
        approved, = [item for item in matches if item["result"] == "replayed"]
        assert outcomes[approved["actor"]] == "lost" and approved["reason"] == "fault-fixed"
        assert approved["revision"] == row["revision"] and approved["service"] == "orders"
        assert {item["actor"] for item in matches if item["result"] == "denied"} == {"reader", "other-team"}
        assert reader.call("GET", page, 200)["items"] == []
        return approved["actor"]


def exercise(lab):
    login = secrets.token_hex(32)
    install(lab, login)
    previous = {p["metadata"]["uid"] for role in ("api", "worker") for p in pods(lab, role)}
    lab.kube("scale", "deployment/shop-worker", "--replicas=0")
    until("previous workers to exit", lambda: not pods(lab, "worker"), 90)
    with apis(lab) as callers:
        target = submit(callers[0], "approval", {"sku": "private-approval", "quantity": 7, "unit_price_cents": 630})
    # Quarantine the real input in the test database before the next worker starts.
    assert lab.sql("""WITH paused AS (
      DELETE FROM protoflow.messages WHERE topic='orders.created' RETURNING uuid,topic,payload,metadata)
      INSERT INTO protoflow.dead_letter_queue(uuid,original_topic,payload,metadata,error_message)
      SELECT uuid,topic,payload,metadata,'test-diagnostic' FROM paused RETURNING 1""") == "1"
    winner = decide(lab, login)
    until("reviewed order to finish", lambda: drained(lab), 70)
    for role, count in (("api", 2), ("worker", 3)):
        assert all(p["metadata"]["uid"] not in previous for p in ready_pods(lab, role, count))
    with apis(lab) as callers:
        assert all(receipt(client, target) for client in callers)
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='private-approval'") == "1|7|4410"
    assert lab.sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    return dict(signed_accounts=4, replay_competitors=2, lost_winner_reply=True, denied=2, winner=winner,
                application_pods_replaced=5, durable_decisions=1, session_retained=True,
                receipts=1, cents=4410, missing=0, duplicate_effects=0)


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    with ephemeral() as lab:
        lab.prepare()
        print(json.dumps(exercise(lab), indent=2))
