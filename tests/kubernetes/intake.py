"""Run an imported API, two HTTPS subscribers and an audit listener on kind."""
from __future__ import annotations

import hashlib
import json
import secrets
import sys
from urllib.parse import urlencode

from client import Client, apis, forward, ready_pods
from cluster import HERE, NS, ephemeral, until
from faults import blocked, stop_worker
from preflight import credentials

TOPIC = "dispatch.received.pfsub.billing"
# Fault after a real 202 at the remote API. Reject local persistence of the
# successful response, then stop the sender before the queue can record its
# negative acknowledgement. Never insert an imitation provider response.
BARRIERS = """
CREATE SEQUENCE billing_replies;
CREATE SEQUENCE interrupted_nack;
GRANT USAGE ON SEQUENCE billing_replies,interrupted_nack TO intake;
CREATE FUNCTION lose_reply() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.recipient='billing' AND NEW.state='accepted' AND NEW.http_status=202
 AND nextval('billing_replies')=1 THEN
   RAISE EXCEPTION 'injected response persistence loss';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER lose_reply BEFORE UPDATE ON hatch_deliveries
 FOR EACH ROW EXECUTE FUNCTION lose_reply();
CREATE FUNCTION pause_nack() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.topic='dispatch.received.pfsub.billing' AND NEW.retry_count>OLD.retry_count
 AND nextval('interrupted_nack')=1 THEN PERFORM pg_sleep(60); END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER pause_nack BEFORE UPDATE ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION pause_nack();
"""
SETTINGS = """
existingSecret: intake
databaseCA: database-ca
transactions:
  requireSchema: true
worker:
  recipients:
    billing: {ca: shop-ca}
    shipping: {ca: labels-ca}
"""


def trust(lab, service):
    assert service in ("shop", "labels")
    host = service + "-api"
    key = lab.root / (service + ".key")
    crt = lab.root / (service + ".crt")
    lab.run("openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-keyout", key,
            "-out", crt, "-subj", "/CN=" + host, "-days", "1", "-addext", "subjectAltName=DNS:" + host)
    lab.resource(dict(apiVersion="v1", kind="Secret", type="kubernetes.io/tls", metadata={"name": service + "-tls"},
                      stringData={"tls.crt": crt.read_text(), "tls.key": key.read_text()}))
    lab.resource(dict(apiVersion="v1", kind="ConfigMap", metadata={"name": service + "-ca"},
                      data={"ca.crt": crt.read_text()}))


def configure(lab):
    print("Linking an imported partner API to two separate HTTPS services", flush=True)
    lab.guard()
    hatch = str(lab.root / "hatch")
    cwd = lab.root / "intake"
    for service in ("shop", "labels"):
        trust(lab, service)
    lab.helm(extra=("--set", "api.tlsSecret=shop-tls"))
    lab.run(hatch, "init", "labels", "--target", "kubernetes", "--template", "minimal", "--with-api")
    lab.run(hatch, "api", "add-resource", "Label", "--path", "/labels", "--properties",
            "shipment:string:required:nonblank,tenant:string:required:nonblank,site:string:required:nonblank",
            cwd=lab.root / "labels")
    labels = lab.deploy_other("labels", extra=("--set", "api.tlsSecret=labels-tls,connections.application=2,connections.queue=3"))
    lab.run(hatch, "init", "intake", "--target", "kubernetes", "--template", "minimal",
            "--with-api", "--operations", "replay")
    for route, fields, address, token in (
        ("billing", "sku=body.part,quantity=body.units,unit_price_cents=body.cents",
         "https://shop-api:8080/orders", lab.token),
        ("shipping", "shipment=body.part,tenant=path.tenant,site=headers.X-Site",
         "https://labels-api:8080/labels", labels["HATCH_API_TOKEN"]),
    ):
        lab.run(hatch, "add", route.title(), "--consume", "dispatch.received", "--subscription", route,
                "--recipient", route, "--delivery-fields", fields, cwd=cwd)
        prefix = "HATCH_DELIVERY_" + route.upper()
        lab.inputs(cwd, "hatch-recipient-" + route, {prefix + "_URL": address, prefix + "_TOKEN": token},
                   recipient=route)
    lab.run(hatch, "add", "Audit", "--consume", "dispatch.received", "--subscription", "audit",
            "--type", "proto", cwd=cwd)
    lab.run(hatch, "api", "import", str(HERE / "dispatch.yaml"), "--accept",
            "submitDispatch=dispatch.received", "--apply", cwd=cwd)
    lab.run(hatch, "contracts", cwd=cwd)
    preview = lab.run(hatch, "try", "dispatch.received", "--example", cwd=cwd)
    assert preview.count("HTTPS preview") == 2 and "dispatch.received.pfsub.audit" in preview
    path = lab.root / "intake.yaml"
    # Each service has a dedicated database, but all three share one server.
    # Limit the total steady budget to 75 (40 + 10 + 25) and roll one at a time.
    budget = json.loads(lab.run(hatch, "cluster", "--budget", "35", "--json", cwd=cwd))
    assert budget["fits"] and budget["recommended_with_surge"] == 35 and budget["worker_cap"] == 3
    settings = lab.run(hatch, "cluster", "--budget", "35", "--yaml", cwd=cwd) + "\n"
    path.write_text(lab.image_values("intake") + SETTINGS + settings)
    config = lab.deploy_other("intake", extra=("-f", str(path)))
    with credentials(lab, "intake", config) as file, forward(lab, "pod/store", 5432) as port:
        raw = lab.run(hatch, "cluster", "preflight", "--context", lab.context, "--namespace", NS,
                      "--service-file", file, "--via", f"127.0.0.1:{port}", "--values", str(path),
                      "--ca", str(lab.root / "ca.crt"), "--json", cwd=cwd)
        check = json.loads(raw)
        assert check["ready"] and check["required_connections"] == 35
        assert all(value not in raw for value in config.values())
        print("Verified both recipients and the 35-connection budget including surge", flush=True)
    for role, count in (("api", 2), ("worker", 3)):
        for pod in ready_pods(lab, role, count, "intake"):
            env = {e["name"]: e for e in pod["spec"]["containers"][0]["env"]}
            for name in ("billing", "shipping"):
                prefix = "HATCH_DELIVERY_" + name.upper()
                for suffix in ("_URL", "_TOKEN", "_CA_FILE"):
                    assert (prefix + suffix in env) == (role == "worker")
                if role == "worker":
                    source = env[prefix + "_TOKEN"]["valueFrom"]["secretKeyRef"]
                    assert source == {"key": prefix + "_TOKEN", "name": "hatch-recipient-" + name}
    return config, labels


def recover(lab, config, submission):
    # Confirm the exact admitted order, without sending another POST.
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='valve-7'") == "1|2|1440"
    assert lab.sql("SELECT count(*) FROM hatch_receipts") == "1"
    with forward(lab, "deployment/intake-api", 8081) as port:
        read, replay = (config["PROTOFLOW_OPERATIONS_" + suffix] for suffix in ("READ_TOKEN", "TOKEN"))
        env = {"APP_BIND_HOST": "127.0.0.1", "WEBUI_PORT": str(port),
               "PROTOFLOW_OPERATIONS_READ_TOKEN": read, "PROTOFLOW_OPERATIONS_TOKEN": replay}

        def review(*args):
            raw = lab.run(str(lab.root / "hatch"), "deliveries", *args, "--json",
                          extra_env=env, cwd=lab.root / "intake", quiet=True)
            assert all(value not in raw for value in (read, replay, "private-note", "valve-7"))
            return json.loads(raw)

        rec, = review("list", TOPIC, "--waiting", "--correlation-id", submission)["items"]
        detail = review("show", TOPIC, rec["id"])
        assert rec["state"] == "held" and rec["attempts"] == 1 and detail["record"] == rec
        expected = b'{"quantity":2,"sku":"valve-7","unit_price_cents":720}'
        assert rec["body_sha256"] == hashlib.sha256(expected).hexdigest()
        assert rec["key"].startswith("pf1_")
        confirmed = review("confirm", TOPIC, rec["id"], "--ticket", "VERIFIED-47", "--confirm", rec["revision"])
        assert confirmed["state"] == "accepted" and confirmed["attempts"] == 1
        assert review("show", TOPIC, rec["id"])["history"][0]["ticket"] == "VERIFIED-47"
        reader = Client(port, read)
        code, _, raw = reader.request("GET", "/api/dlq?topic=" + TOPIC)
        assert code == 200 and b"private-note" not in raw
        item, = json.loads(raw)["items"]
        assert item["correlation_id"] == submission
        path = "/api/dlq/" + str(item["id"]) + "/replay?" + urlencode({
            "topic": TOPIC, "revision": item["revision"]})
        code, _, raw = reader.request("POST", path, token=replay, attempts=1)
        assert code == 200 and json.loads(raw)["state"] == "replayed"
    print("Confirmed the remote sale and replayed the reviewed queue entry", flush=True)


def rotate(lab, labels):
    # Restart both ends. The old application token is no longer authorized.
    # No plaintext credentials are placed into the process argument list.
    lab.guard()
    token = secrets.token_hex(32)
    assert token != labels["HATCH_API_TOKEN"]
    for secret, key in [("labels", "HATCH_API_TOKEN"), ("hatch-recipient-shipping", "HATCH_DELIVERY_SHIPPING_TOKEN")]:
        lab.kube("patch", "secret", secret, "--type=merge", "--patch-file=/dev/stdin",
                 data=json.dumps({"stringData": {key: token}}), quiet=True)
    for deployment in ("labels-api", "intake-worker", "intake-api"):
        lab.kube("rollout", "restart", "deployment/" + deployment)
        lab.kube("rollout", "status", "deployment/" + deployment, "--timeout=150s")
    lab.tokens["labels"] = token
    print("Rotated the shipping credential and replaced both sides", flush=True)


def exercise():
    with ephemeral() as lab:
        lab.prepare()
        config, labels = configure(lab)

        def sql(query):
            return lab.sql(query, database="intake")

        def empty():
            return sql("SELECT (SELECT count(*) FROM protoflow.messages)+(SELECT count(*) FROM protoflow.dead_letter_queue)") == "0"

        def label(id):
            rows = lab.sql("SELECT convert_from(data,'UTF8') FROM hatch_records ORDER BY id", database="labels")
            return [entry for entry in map(json.loads, rows.splitlines()) if entry["shipment"] == id]

        sql(BARRIERS)
        url = "/v2/acme/dispatch?notify=true"
        site = {"X-Site": "CGN"}
        body = {"part": "valve-7", "units": 2, "cents": 720, "note": "private-note"}
        with apis(lab, "intake") as (one, two):
            assert one.request("GET", "/v2/acme/dispatch", extra=site)[0] == 501
            assert one.request("POST", url, body=body, key="invalid")[0] == 400
            code, headers, raw = one.request("POST", url, body=body, key="pallet-7", extra=site)
            assert code == 202 and not raw and headers.get("Hatch-Event") == "published"
            submission = headers["Hatch-Submission-ID"]
            ip, = until("an accepted billing response lost at the sender", lambda: blocked(lab, "intake"), 30, 0.2)
            uid = stop_worker(lab, ip, "billing confirmed before local retry", "intake")
            assert sql("SELECT state,attempts FROM hatch_deliveries WHERE recipient='billing'") == "sending|1"
            code, headers, _ = two.request("POST", url, body=body, key="pallet-7", extra=site)
            assert code == 202 and headers["Idempotency-Replayed"] == "true"
            assert headers["Hatch-Submission-ID"] == submission
            for where, field in [(url, {"X-Site": "BER"}), (url.replace("true", "false"), site),
                                (url.replace("acme", "west"), site)]:
                assert two.request("POST", where, key="pallet-7", extra=field, body=body)[0] == 409
        assert uid not in {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3, "intake")}
        until("the one blocked billing delivery to require review",
              lambda: sql("SELECT original_topic FROM protoflow.dead_letter_queue") == TOPIC, 120)
        assert sql("SELECT state,attempts FROM hatch_deliveries WHERE recipient='shipping'") == "accepted|1"
        assert label("valve-7") == [{"shipment": "valve-7", "tenant": "acme", "site": "CGN"}]
        assert sql("SELECT count(*) FROM protoflow.activity WHERE topic='dispatch.received.pfsub.audit' AND kind='processed'") == "1"
        recover(lab, config, submission)
        until("acknowledgement without a second effect", empty)
        assert sql("SELECT last_value FROM billing_replies") == "1"
        rotate(lab, labels)
        with apis(lab, "intake") as (one, two):
            code, headers, _ = one.request("POST", url, body=body, key="pallet-7", extra=site)
            assert code == 202 and headers["Idempotency-Replayed"] == "true"
            assert two.request("POST", url, body={**body, "part": "valve-8"}, key="pallet-8", extra=site)[0] == 202
        until("second dispatch with the rotated credential", empty)
        assert sql("SELECT count(*),sum(attempts),count(DISTINCT provider_key) FROM hatch_deliveries WHERE state='accepted'") == "4|4|4"
        assert sql("SELECT count(*) FROM hatch_delivery_events WHERE ticket='VERIFIED-47'") == "1"
        assert sql("SELECT count(*) FROM protoflow.activity WHERE topic='dispatch.received.pfsub.audit' AND kind='processed'") == "2"
        until("both shop receipts", lambda: lab.sql("SELECT count(*) FROM hatch_receipts") == "2")
        assert lab.sql("SELECT count(*),sum(orders),sum(units),sum(cents) FROM hatch_sales") == "2|2|4|2880"
        assert label("valve-8") == [{"shipment": "valve-8", "tenant": "acme", "site": "CGN"}]
        assert lab.sql("SELECT count(*) FROM hatch_records", database="labels") == "2"
        print("Two dispatches, two receipts, two labels, two audits, four distinct HTTPS keys", flush=True)
        return dict(imported_operations=2, protected_preview=True, worker_sigkills=1, header_query_path_conflicts=3,
                    reviewed_confirmations=1, credential_rotations=1, subscriptions=3, recipients=2, https_attempts=4,
                    receipts=2, cents=2880, labels=2, audits=2, dead_letters=0, missing=0, duplicate_effects=0)


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    print(json.dumps(exercise(), indent=2))
