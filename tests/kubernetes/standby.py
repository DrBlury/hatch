"""Fence a lab PostgreSQL primary with an admission and two workers in flight."""
from __future__ import annotations

import ipaddress
import json
import secrets
import subprocess
from concurrent.futures import ThreadPoolExecutor

from client import Client, apis, forward, pods, ready_pods
from cluster import HERE, ephemeral, until
from outages import identifiers
from proof import ledger_entry
from preflight import credentials


def replica(lab, sql):
    return lab.kube("exec", "-i", "standby", "-c", "postgres", "--", "psql", "-v", "ON_ERROR_STOP=1",
                    "-AtXq", "-U", "postgres", "-d", "orders", data=sql + "\n")


def attach(lab):
    """Clone to an independent PVC on the second node. Nothing targets the user's cluster."""
    lab.guard()
    assert lab.worker_node
    cidr = ipaddress.ip_network(lab.kube("get", "node", lab.worker_node, "-o", "jsonpath={.spec.podCIDR}"))
    assert cidr.is_private and cidr.prefixlen >= 16
    password = secrets.token_hex(32)
    lab.sql(f"CREATE ROLE hatchcopy LOGIN REPLICATION PASSWORD '{password}'", quiet=True)
    lab.secret("copy-login", {"password": password})
    lab.kube("exec", "store", "--", "sh", "-ec",
             'echo "hostssl replication hatchcopy $1 scram-sha-256" >> "$PGDATA/pg_hba.conf"', "sh", str(cidr))
    assert lab.sql("SELECT pg_reload_conf()") == "t"
    # Reuse the lab's security context, TLS, readiness and image. Only the
    # standby gets a private, memory-backed password file for streaming.
    spec = (HERE / "database.yaml").read_text().rsplit("\n---\n", 1)[1]
    pod = json.loads(lab.kube("create", "--dry-run=client", "-f", "-", "-o", "json", data=spec))
    pod["metadata"] = {"name": "standby", "labels": {"app": "standby"}}
    p = pod["spec"]
    p["nodeSelector"] = {"kubernetes.io/hostname": lab.worker_node}
    db, = p["containers"]
    volume, = [v for v in p["volumes"] if v["name"] == "data"]
    volume["persistentVolumeClaim"]["claimName"] = "standby"
    lab.resource(dict(apiVersion="v1", kind="PersistentVolumeClaim", metadata=dict(name="standby"),
                      spec=dict(accessModes=["ReadWriteOnce"], resources=dict(requests={"storage": "1Gi"}))))
    p["volumes"].append(dict(name="copy", emptyDir={"medium": "Memory"}))
    mounts = db["volumeMounts"] + [{"name": "copy", "mountPath": "/run/copy"}]
    copy = {k: db[k] for k in ("image", "imagePullPolicy", "securityContext")}
    copy["env"] = [v for v in db["env"] if v["name"] == "PGDATA"] + [
        dict(name="COPY_PASSWORD", valueFrom=dict(secretKeyRef=dict(name="copy-login", key="password")))]
    copy["name"], copy["volumeMounts"] = "clone", mounts
    copy["command"] = ["sh", "-ec", """
        umask 077
        export PGPASSFILE=/run/copy/pgpass PGSSLMODE=verify-full PGSSLROOTCERT=/cert/server.crt
        echo "store:5432:replication:hatchcopy:$COPY_PASSWORD" > "$PGPASSFILE"
        unset COPY_PASSWORD
        pg_basebackup -w -h store -p 5432 -U hatchcopy -D "$PGDATA" -X stream --checkpoint=fast
        touch "$PGDATA/standby.signal"
    """]
    p["initContainers"] = [copy]
    db["volumeMounts"] = mounts
    # Keep replication tied to the original IP even when the writer Service
    # moves. TLS still verifies the store DNS name.
    origin = ipaddress.ip_address(lab.kube("get", "pod", "store", "-o", "jsonpath={.status.podIP}"))
    db["args"] += ["-c", f"primary_conninfo=host=store hostaddr={origin} port=5432 user=hatchcopy "
                         "passfile=/run/copy/pgpass application_name=hatch_copy sslmode=verify-full "
                         "sslrootcert=/cert/server.crt"]
    db["env"] = [v for v in db["env"] if v["name"] != "POSTGRES_PASSWORD"]
    lab.resource(pod)
    lab.kube("wait", "pod/standby", "--for=condition=Ready", "--timeout=110s")
    assert lab.kube("get", "pod", "store", "-o", "jsonpath={.spec.nodeName}") == lab.node
    assert lab.kube("get", "pod", "standby", "-o", "jsonpath={.spec.nodeName}") == lab.worker_node
    volumes = [lab.kube("get", "pvc", name, "-o", "jsonpath={.spec.volumeName}") for name in ("store", "standby")]
    assert all(volumes) and len(set(volumes)) == 2
    assert replica(lab, "SELECT pg_is_in_recovery()") == "t"
    query = """SELECT state, sync_state, ssl FROM pg_stat_replication JOIN pg_stat_ssl USING(pid)
               WHERE application_name = 'hatch_copy'"""
    until("standby streaming over TLS", lambda: lab.sql(query) == "streaming|async|t")
    # Change only the primary after the base backup. Once promoted the
    # surviving node must never wait for itself as a synchronous replica.
    lab.sql("""ALTER SYSTEM SET synchronous_standby_names = 'FIRST 1 (hatch_copy)';
               ALTER SYSTEM SET synchronous_commit = 'remote_apply';
               SELECT pg_reload_conf();""")
    until("synchronous replica", lambda: lab.sql(query) == "streaming|sync|t")
    assert lab.sql("SHOW synchronous_commit") == "remote_apply"
    print("Synchronous TLS replication ready on a different node and volume", flush=True)


def reject_standby(lab):
    """Use the app login through a real TLS connection before cutover."""
    lab.guard()
    with credentials(lab, "health", lab.service_values) as service, forward(lab, "pod/standby", 5432) as port:
        args = [str(lab.root / "hatch"), "cluster", "preflight", "--database-only", "--json",
                "--service-file", service, "--via", f"127.0.0.1:{port}", "--ca", str(lab.root / "ca.crt")]
        check = subprocess.run(args, cwd=lab.service, env=lab.env, text=True, capture_output=True, timeout=60)
        assert check.returncode != 0
        assert all(value not in check.stdout + check.stderr for value in lab.service_values.values())
        report = json.loads(check.stdout)
        checks = {row["id"]: row["ok"] for row in report["checks"]}
        assert checks["database.tls"] and checks["database.schema"]
        assert not report["ready"] and not checks["database.writer"]
    print("Preflight recognized the physical standby and refused a writer rollout", flush=True)


def barriers(lab):
    # Transactions in different phases must all be active at the cutover.
    # After promotion the standby has no synchronous_standby_names setting.
    lab.sql("""
        CREATE FUNCTION pause_primary() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF current_setting('synchronous_standby_names') <> '' THEN
                IF current_setting('synchronous_commit') <> 'remote_apply' THEN
                    RAISE EXCEPTION 'expected synchronous commits on primary';
                END IF;
                IF TG_OP='DELETE' THEN
                    IF OLD.topic='orders.priced' AND convert_from(OLD.payload,'UTF8')::jsonb->>'sku'='committed' THEN
                        PERFORM pg_sleep(60);
                    END IF;
                ELSIF TG_TABLE_NAME='hatch_receipts' THEN
                    IF convert_from(NEW.data,'UTF8')::jsonb->>'sku'='in-flight' THEN
                        PERFORM pg_sleep(60);
                    END IF;
                ELSIF NEW.topic='orders.created' AND convert_from(NEW.payload,'UTF8')::jsonb->>'sku'='admission' THEN
                    PERFORM pg_sleep(60);
                END IF;
            END IF;
            IF TG_OP='DELETE' THEN RETURN OLD; END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER pause_receipt BEFORE INSERT ON hatch_receipts FOR EACH ROW EXECUTE FUNCTION pause_primary();
        CREATE TRIGGER pause_queue BEFORE INSERT OR DELETE ON protoflow.messages
            FOR EACH ROW EXECUTE FUNCTION pause_primary();
    """)


def phases(lab):
    return lab.sql("""
        SELECT count(*) FILTER (WHERE query LIKE 'DELETE FROM protoflow.messages%'),
               count(*) FILTER (WHERE query LIKE 'INSERT INTO hatch_receipts%'),
               count(*) FILTER (WHERE query LIKE '%INSERT INTO protoflow.messages%')
          FROM pg_stat_activity WHERE usename='app' AND wait_event='PgSleep'
           AND state='active' AND query_start > statement_timestamp() - interval '10s'
    """)


def cutover(lab, clients, orders, accepted):
    lab.guard()
    a, b = clients
    api = ready_pods(lab, "api", 2)[0]["metadata"]["name"]
    before = identifiers(lab)
    assert len(before) == 5
    with forward(lab, "pod/" + api, 9090) as port, ThreadPoolExecutor(1) as work:
        probe = Client(port, "")
        for i, body in enumerate(orders[:2]):
            oid, cid, replay = clients[i].submit(body["sku"], body)
            assert not replay
            accepted.append(ledger_entry(oid, cid, body))
        future = work.submit(a.request, "POST", "/orders", body=orders[2], key="admission", attempts=1)
        until("two active handlers plus admission", lambda: phases(lab) == "1|1|1", 8, 0.1)
        assert replica(lab, """SELECT (SELECT count(*) FROM protoflow.inbox),
                         (SELECT count(*) FROM protoflow.messages),
                         (SELECT count(*) FROM protoflow.messages WHERE topic='orders.priced'),
                         (SELECT count(*) FROM hatch_sales),
                         (SELECT count(*) FROM hatch_receipts)""") == "5|2|2|1|1"
        assert json.loads(replica(lab, "SELECT convert_from(data,'UTF8') FROM hatch_receipts")) == accepted[0]
        assert phases(lab) == "1|1|1"
        print("Removing primary with an uncommitted POST, a sales update and an unacknowledged sale", flush=True)
        lab.kube("delete", "pod", "store", "--wait=true", "--timeout=80s")
        assert not lab.kube("get", "pod", "store", "--ignore-not-found", "-o", "name")
        status = future.result(timeout=10)[0]
        assert status == 503, status
        assert probe.request("GET", "/healthz", attempts=1)[0] == 204
        assert probe.request("GET", "/readyz", attempts=1)[0] == 503
        assert b.request("POST", "/orders", body=orders[2], key="admission", attempts=1)[0] == 503
        # Deliberately route clients to a real hot standby before promotion.
        # A TCP check alone would immediately give this database live writes.
        lab.kube("patch", "service/store", "--type=merge", "-p", '{"spec":{"selector":{"app":"standby"}}}')
        until("application connections on hot standby", lambda: int(replica(lab,
              "SELECT count(DISTINCT client_addr) FROM pg_stat_activity WHERE usename='app'")) == 5, 65)
        until("all replicas out of readiness", lambda: not any(
            p["status"]["containerStatuses"][0]["ready"] for role in ("api", "worker") for p in pods(lab, role)))
        assert replica(lab, "SELECT pg_is_in_recovery()") == "t"
        assert probe.request("GET", "/healthz", attempts=1)[0] == 204
        assert probe.request("GET", "/readyz", attempts=1)[0] == 503
        standby_status = b.request("POST", "/orders", body=orders[2], key="admission", attempts=1)[0]
        assert standby_status == 503, standby_status
        assert replica(lab, "SELECT count(*) FROM protoflow.inbox") == "5"
        print("All five pods connected to the read-only standby. Readiness stayed off and POST returned 503",
              flush=True)
        lab.guard()
        assert not lab.kube("get", "pod", "store", "--ignore-not-found", "-o", "name")
        assert replica(lab, "SELECT pg_promote(true,30)") == "t"
        assert replica(lab, "SELECT pg_is_in_recovery()") == "f"
        ready_pods(lab, "api", 2)
        ready_pods(lab, "worker", 3)
        assert identifiers(lab) == before
        assert probe.request("GET", "/readyz", attempts=1)[0] == 204
        print("Promoted independent replica. All five application pods reconnected without restarting", flush=True)
        for i, body in enumerate(orders):
            oid, cid, replay = clients[(i + 1) % 2].submit(body["sku"], body)
            if i < 2:
                assert replay and accepted[i] == ledger_entry(oid, cid, body)
            else:
                assert not replay
                accepted.append(ledger_entry(oid, cid, body))
            assert clients[i % 2].submit(body["sku"], body) == (oid, cid, True)


def exercise():
    with ephemeral(two_nodes=True) as lab:
        lab.guard()
        lab.kube("cordon", lab.worker_node)
        lab.kube("taint", "node", lab.node, "node-role.kubernetes.io/control-plane:NoSchedule-")
        lab.prepare()
        lab.kube("uncordon", lab.worker_node)
        attach(lab)
        reject_standby(lab)
        barriers(lab)
        orders = [{"sku": "committed", "quantity": 3, "unit_price_cents": 540},
                  {"sku": "in-flight", "quantity": 2, "unit_price_cents": 300},
                  {"sku": "admission", "quantity": 4, "unit_price_cents": 455}]
        accepted = []
        with apis(lab) as clients:
            cutover(lab, clients, orders, accepted)
        until("all inputs to settle", lambda: replica(lab, "SELECT count(*) FROM protoflow.messages") == "0")
        assert replica(lab, "SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
        assert replica(lab, "SELECT count(*) FROM protoflow.inbox") == "9"
        receipts = [json.loads(row) for row in replica(
            lab, "SELECT convert_from(data,'UTF8') FROM hatch_receipts").splitlines()]
        assert len(receipts) == len(accepted) == 3 and all(entry in receipts for entry in accepted)
        assert replica(lab, "SELECT sku,orders,units,cents FROM hatch_sales ORDER BY sku") == (
            "admission|1|4|1820\ncommitted|1|3|1620\nin-flight|1|2|600")
        assert replica(lab, """SELECT bool_and(s.ssl) FROM pg_stat_activity a JOIN pg_stat_ssl s USING(pid)
                              WHERE a.usename='app'""") == "t"
        return dict(nodes=2, separate_volumes=True, standby_rejected=True, synchronous_commit="remote_apply", repl_tls=True,
                    old_primary_absent_before_promotion=True, app_restarts=0, interrupted_post_status=503,
                    standby_write_status=503, unready_on_standby=5, replayed_admissions=2, orders=3, receipts=3,
                    units=9, cents=4040, duplicate_effects=0,
                    missing=0, pending=0, dead_letters=0, inbox=9)


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("Run Python without optimization so assertions stay active")
    print(json.dumps(exercise(), indent=2))
