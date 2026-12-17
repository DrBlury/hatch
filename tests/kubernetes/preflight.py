"""Check the real rollout through an isolated TLS-verified PostgreSQL tunnel."""
import contextlib
import json
import os

from client import forward
from cluster import NS


@contextlib.contextmanager
def credentials(lab, kind, values):
    path = lab.root / ("preflight-" + kind + ".env")
    with os.fdopen(os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "w") as out:
        for key, value in values.items():
            print(f"{key}={value}", file=out)
    try:
        yield str(path)
    finally:
        path.unlink()


def migrate(lab, project, db, role, owner):
    """Use a separate schema login, then exercise the printed runtime grants."""
    lab.guard()
    hatch = str(lab.root / "hatch")
    with credentials(lab, "owner", {"DATABASE_URL": owner}) as private:
        def execute(*args):
            with forward(lab, "pod/store", 5432) as port:
                raw = lab.run(hatch, "cluster", "migrate", "--database-file", private,
                              "--json", "--ca", str(lab.root / "ca.crt"), "--via", f"127.0.0.1:{port}",
                              *args, cwd=project)
            assert owner not in raw and "postgres://" not in raw
            return json.loads(raw)

        review = execute()
        assert not review["applied"] and not review["current"]
        assert lab.sql("SELECT to_regclass('protoflow.messages') IS NULL", database=db) == "t"
        commit = execute("--apply", review["plan"]["digest"])
        assert commit["applied"] and commit["current"] and execute()["current"]
    scaler = ["--scaler-role", "scaler"] if db == "orders" else []
    grant = lab.run(hatch, "cluster", "grants", "--role", role, *scaler, cwd=project)
    lab.sql(grant, database=db)
    assert lab.sql(f"""SELECT NOT has_schema_privilege('{role}','public','CREATE')
                   AND NOT has_schema_privilege('{role}','protoflow','CREATE')
                   AND NOT has_table_privilege('{role}','protoflow.inbox','DELETE')
                   AND NOT has_table_privilege('{role}','protoflow.schema_migrations','UPDATE')
                   AND NOT has_table_privilege('{role}','protoflow.operations_sessions','SELECT')""",
                   database=db) == "t"
    print(f"Reviewed migration and limited runtime grants for {db}", flush=True)


def verify(lab, *, scaling=False):
    lab.guard()
    mode = "idle" if scaling else "fixed"
    values = lab.root / f"{mode}.yaml"
    values.write_text(lab.image_values() + "databaseCA: database-ca\ntransactions:\n  requireSchema: true\n"
                      f"worker:\n  scaling:\n    mode: {mode}\n    maxReplicas: 4\n")
    with contextlib.ExitStack() as stack:
        service = stack.enter_context(credentials(lab, "app", lab.service_values))

        def execute(command, *args):
            # Use a fresh tunnel for every CLI invocation. A TCP close can
            # also terminate a kubectl streaming session.
            with forward(lab, "pod/store", 5432) as port:
                raw = lab.run(str(lab.root / "hatch"), "cluster", command, "--service-file", service,
                              "--json", "--ca", str(lab.root / "ca.crt"), "--via", f"127.0.0.1:{port}",
                              *args, cwd=lab.service)
            assert all(value not in raw for value in lab.service_values.values())
            assert "postgres://" not in raw and "postgresql://" not in raw
            return json.loads(raw)

        args = ["--context", lab.context, "--namespace", NS, "--values", str(values)]
        if scaling:
            scaler = stack.enter_context(credentials(lab, "scaler", lab.scaler_values))
            args.extend(["--scaler-file", scaler])
        else:
            review = execute("migrate")
            assert not review["applied"] and review["current"]
        result = execute("preflight", *args)
        assert result["ready"] and all(c["ok"] for c in result["checks"])
        keys = {c["id"] for c in result["checks"]}
        assert {"kubernetes.namespace", "kubernetes.access", "kubernetes.secret", "kubernetes.ca",
                "database.mount", "database.tls", "database.writer", "database.durability",
                "database.capacity", "database.schema", "database.grants", "database.sequences"} <= keys
        if scaling:
            assert {"scaler.login", "scaler.query", "scaler.grants"} <= keys
        assert result["required_connections"] == (64 if scaling else 56)
        print(f"Live {mode} preflight passed with {len(result['checks'])} checks", flush=True)
        return dict(checks=len(result["checks"]), required_connections=result["required_connections"],
                    schema_verified=True, migrations_implicit=False, restricted_login=True, tls_hostname_verified=True)
