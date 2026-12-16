"""Cross a TLS service boundary, then kill the sender before its own commit."""
from __future__ import annotations

import json

from client import apis, ready_pods
from cluster import until
from faults import blocked, stop_worker


def wire(lab):
    # A disposable private certificate. Only the API sees the private key,
    # only the forwarding workers get the recipient credential.
    lab.run("openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-keyout", "shop.key",
            "-out", "shop.crt", "-subj", "/CN=shop-api", "-days", "1", "-addext",
            "subjectAltName=DNS:shop-api,DNS:shop-api.recovery,DNS:shop-api.recovery.svc")
    crt = (lab.root / "shop.crt").read_text()
    lab.resource(dict(apiVersion="v1", kind="Secret", type="kubernetes.io/tls", metadata={"name": "shop-tls"},
                      stringData={"tls.crt": crt, "tls.key": (lab.root / "shop.key").read_text()}))
    lab.resource(dict(apiVersion="v1", kind="ConfigMap", metadata={"name": "shop-ca"}, data={"ca.crt": crt}))
    lab.helm(extra=("--set", "api.tlsSecret=shop-tls"))
    lab.helm(release="reservations", chart=lab.root / "reservations/deploy/helm", image=lab.image + "-reservations",
             extra=("--set", "existingSecret=reservations,worker.deliveryCA=shop-ca"))
    for name in ("reservations", "shop"):
        for role, count in (("api", 2), ("worker", 3)):
            for pod in ready_pods(lab, role, count, name):
                container = pod["spec"]["containers"][0]
                keys = {entry["name"] for entry in container["env"]}
                assert ("HATCH_API_TOKEN" in keys) == (role == "api")
                assert ("HATCH_DELIVERY_TOKEN" in keys) == (name == "reservations" and role == "worker")
                assert ("HATCH_API_TLS" in keys) == (name == "shop" and role == "api")
                mounts = {v["name"] for v in container.get("volumeMounts", [])}
                assert ("api-tls" in mounts) == (name == "shop" and role == "api")


def exercise(lab):
    def sql(query):
        return lab.sql(query, database="reservations")

    print("Linking two services with distinct databases and credentials over HTTPS", flush=True)
    wire(lab)
    sql("""
      CREATE TABLE shop_confirmations(reservation text primary key, submission text NOT NULL, replayed boolean NOT NULL);
      GRANT INSERT,SELECT ON shop_confirmations TO reservations;
      CREATE SEQUENCE partner_replies;
      GRANT USAGE ON SEQUENCE partner_replies TO reservations;
      CREATE FUNCTION pause_after_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF nextval('partner_replies')=1 THEN
          IF NEW.replayed THEN RAISE EXCEPTION 'expected first receipt'; END IF;
          PERFORM pg_sleep(70);
        END IF;
        RETURN NEW;
      END $$;
      CREATE TRIGGER stable_key BEFORE INSERT ON shop_confirmations
        FOR EACH ROW EXECUTE FUNCTION pause_after_recipient();
    """)
    with apis(lab, "reservations") as (one, two):
        body = {"dock": "express", "packages": 7}
        url = "/reservations"
        assert one.request("POST", url, key="partner", body=body, token=lab.token)[0] == 401
        code, _, raw = one.request("POST", url, key="partner", body=body)
        assert code == 201, (code, raw[:200])
        reservation = json.loads(raw)["id"]
        ip, = until("downstream committed, sender still uncommitted", lambda: blocked(lab, "reservations"), 55, 0.2)
        assert sql("SELECT count(*) FROM shop_confirmations") == "0"
        assert sql("SELECT count(*) FROM protoflow.messages WHERE topic='stock'") == "1"
        killed = stop_worker(lab, ip, "after HTTPS receipt before local commit", "reservations")
        code, headers, raw = two.request("POST", url, key="partner", body=body)
        assert code == 201 and headers["Idempotency-Replayed"] == "true" and json.loads(raw)["id"] == reservation
    assert killed not in {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3, "reservations")}
    until("sender retry", lambda: sql("SELECT count(*) FROM protoflow.messages") == "0")
    assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    assert sql("SELECT last_value FROM partner_replies") == "2"
    assert sql("SELECT count(*) FROM protoflow.inbox") == "16"
    saved, submission, replay = sql("SELECT reservation,submission,replayed FROM shop_confirmations").split("|")
    assert saved == reservation and replay == "t"
    until("order processed", lambda: lab.sql("SELECT count(*) FROM protoflow.messages") == "0")
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='reserved-box'") == "1|7|5075"
    assert lab.sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    receipt = json.loads(lab.sql("""SELECT convert_from(data,'UTF8') FROM hatch_receipts
                  WHERE convert_from(data,'UTF8')::jsonb->>'sku'='reserved-box'"""))
    assert receipt["correlation_id"] == submission and receipt["quantity"] == 7 and receipt["total_cents"] == 5075
    print("Two HTTPS attempts, one committed order, one saved confirmation", flush=True)
    direct = generated_delivery(lab, sql)
    return dict(worker_sigkills=2, https=True, attempts=4, orders=2, confirmations=1, replayed=True,
                missing=0, duplicate_effects=0, units=10, cents=8075, generated_handler=True), [receipt, direct]


def generated_delivery(lab, sql):
    """Repeat the failure with the unchanged --deliver-http handler."""
    sql("""
      CREATE SEQUENCE direct_attempts;
      GRANT USAGE ON SEQUENCE direct_attempts TO reservations;
      CREATE FUNCTION pause_after_send() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF NEW.kind='processed' AND NEW.topic='shipping.direct' AND nextval('direct_attempts')=1 THEN
          PERFORM pg_sleep(70);
        END IF;
        RETURN NEW;
      END $$;
      CREATE TRIGGER after_http BEFORE INSERT ON protoflow.activity
        FOR EACH ROW EXECUTE FUNCTION pause_after_send();
    """)
    with apis(lab, "reservations") as (one, two):
        payload = {"sku": "shipping-label", "quantity": 3, "unit_price_cents": 1000}
        code, _, raw = one.request("POST", "/ship", key="ship-direct", body=payload)
        assert code == 202, (code, raw[:200])
        ip, = until("automatic HTTPS handoff", lambda: blocked(lab, "reservations"), 55, 0.2)
        assert sql("SELECT count(*) FROM protoflow.inbox") == "17"  # HTTP admission only
        killed = stop_worker(lab, ip, "after generated HTTPS delivery", "reservations")
        code, headers, _ = two.request("POST", "/ship", key="ship-direct", body=payload)
        assert code == 202 and headers["Idempotency-Replayed"] == "true"
    assert killed not in {p["metadata"]["uid"] for p in ready_pods(lab, "worker", 3, "reservations")}
    until("delivery retry", lambda: sql("SELECT count(*) FROM protoflow.messages") == "0")
    assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
    assert sql("SELECT last_value FROM direct_attempts") == "2"
    assert sql("SELECT count(*) FROM protoflow.inbox") == "18"
    until("direct order", lambda: lab.sql("SELECT count(*) FROM protoflow.messages") == "0")
    assert lab.sql("SELECT orders,units,cents FROM hatch_sales WHERE sku='shipping-label'") == "1|3|3000"
    record = json.loads(lab.sql("""SELECT convert_from(data,'UTF8') FROM hatch_receipts
                  WHERE convert_from(data,'UTF8')::jsonb->>'sku'='shipping-label'"""))
    assert record["quantity"] == 3 and record["total_cents"] == 3000
    print("An unmodified HTTPS handler recovered the same downstream order", flush=True)
    return record
