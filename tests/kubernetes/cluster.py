"""Disposable, private kind cluster for the worker recovery experiment."""
from __future__ import annotations

import contextlib
import json
import os
import pathlib
import re
import secrets
import subprocess
import tempfile
import time
from collections.abc import Callable

NODE = "kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
DATABASE = "postgres:16-alpine"
NS = "recovery"
HERE = pathlib.Path(__file__).resolve().parent


def until(what: str, check: Callable, timeout: int = 120, interval: float = 1):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = check()
        if value:
            return value
        time.sleep(interval)
    raise RuntimeError(f"Timed out waiting for {what}")


class Lab:
    """Never use a caller's kubeconfig. Never accept a cluster name via CLI."""

    def __init__(self, path: pathlib.Path, name: str, *, two_nodes=False):
        if not re.fullmatch(r"hatch-recovery-[a-f0-9]{10}", name):
            raise ValueError("invalid test cluster name")
        self.root, self.name = path, name
        self.node = name + "-control-plane"
        self.worker_node = name + "-worker" if two_nodes else None
        self.env = dict(os.environ, KUBECONFIG=str(path / "config"), KIND_EXPERIMENTAL_PROVIDER="docker",
                        HELM_CONFIG_HOME=str(path / "helm/config"), HELM_CACHE_HOME=str(path / "helm/cache"),
                        HELM_DATA_HOME=str(path / "helm/data"), GOWORK="off")
        self.context = "kind-" + name
        self.image = "hatch-recovery-local:" + name
        self.images = [self.image]
        self.service = self.root / "orders"
        self.chart = str(self.service / "deploy/helm")
        self.tokens = {}

    def run(self, *args, data=None, timeout=180, cwd=None, quiet=False, extra_env=None):
        result = subprocess.run(args, cwd=cwd or self.root, env={**self.env, **(extra_env or {})}, input=data, timeout=timeout,
                                text=True, capture_output=True)
        if result.returncode:
            # stdin can contain disposable passwords. Never log the input or a raw Secret.
            error = "" if quiet else result.stderr[-1600:] or result.stdout[-1600:]
            if not quiet and args[1:3] == ("cluster", "preflight") and result.stdout.startswith("{"):
                # Diagnostics are limited to known check IDs and numeric counts.
                report = json.loads(result.stdout)
                failed = [check["id"] for check in report.get("checks", [])
                          if not check["ok"] and re.fullmatch(r"[a-zA-Z.]+", check["id"])]
                required = int(report.get("required_connections", 0))
                available = int(report.get("available_connections", 0))
                error = f"checks {failed}, {required} connections required, {available} available"
            raise RuntimeError(f"{args[0]} {args[1]} exited {result.returncode} {error}")
        return result.stdout.strip()

    def guard(self):
        if self.run("kubectl", "config", "current-context") != self.context:
            raise RuntimeError("expected an isolated kubeconfig")
        label = self.run("docker", "inspect", self.node, "--format", '{{index .Config.Labels "io.x-k8s.kind.cluster"}}')
        if label != self.name:
            raise RuntimeError("expected a disposable kind control plane")
        names = self.run("kubectl", "--context", self.context, "get", "node", "-o", "name")
        expected = {"node/" + self.node}
        if self.worker_node:
            expected.add("node/" + self.worker_node)
        if set(names.splitlines()) != expected:
            raise RuntimeError("unexpected Kubernetes cluster")

    def kube(self, *args, ns=NS, **kwargs):
        return self.run("kubectl", "--context", self.context, "-n", ns, *args, **kwargs)

    def resource(self, obj, ns=NS):
        self.kube("create", "-f", "-", data=json.dumps(obj), ns=ns, quiet=obj["kind"] == "Secret")

    def secret(self, name, values):
        self.resource(dict(apiVersion="v1", kind="Secret", metadata=dict(name=name), stringData=values))

    def sql(self, sql, *, quiet=False, database="orders"):
        return self.kube("exec", "-i", "store", "--", "psql", "-v", "ON_ERROR_STOP=1",
                         "-AtXq", "-U", "postgres", "-d", database, data=sql + "\n", quiet=quiet)

    def inputs(self, project, secret, updates, kind="service", recipient=None):
        """Exercise the same offline key generation and kubectl upload as the runbook."""
        file = self.root / (secret + ".env")
        hatch = str(self.root / "hatch")
        choice = ("--recipient", recipient) if recipient else ("--for", kind)
        self.run(hatch, "cluster", *choice, "--init", file, cwd=project)
        assert file.stat().st_mode & 0o077 == 0
        lines = (s.split("=", 1) for s in file.read_text().splitlines() if s and not s.startswith("#"))
        values = dict(lines)
        assert set(updates) == {key for key, value in values.items() if not value}
        values.update(updates)
        file.write_text("".join(f"{key}={value}\n" for key, value in values.items()))
        self.run(hatch, "cluster", *choice, "--check", file, cwd=project, quiet=True)
        self.kube("create", "secret", "generic", secret, "--from-env-file=" + str(file), quiet=True)
        file.unlink()
        return values

    def database(self):
        self.guard()
        self.resource(dict(apiVersion="v1", kind="Namespace",
                           metadata={"name": NS, "labels": {"pod-security.kubernetes.io/enforce": "restricted"}}))
        # One-use certificate and credentials. Only the DB gets the server private key.
        self.run("openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-keyout", "server.key",
                 "-out", "ca.crt", "-subj", "/CN=store", "-days", "2", "-addext",
                 "subjectAltName=DNS:store,DNS:store.recovery,DNS:store.recovery.svc")
        cert = (self.root / "ca.crt").read_text()
        self.secret("database-server", {"server.key": (self.root / "server.key").read_text(),
                                        "server.crt": cert, "password": secrets.token_hex(32)})
        self.resource(dict(apiVersion="v1", kind="ConfigMap", metadata=dict(name="database-ca"),
                           data={"ca.crt": cert}))
        self.kube("create", "-f", str(HERE / "database.yaml"))
        self.kube("wait", "pod/store", "--for=condition=Ready", "--timeout=150s")
        db_password, scaler_password = secrets.token_hex(32), secrets.token_hex(32)
        migration = secrets.token_hex(32)
        self.sql(f"""
          CREATE ROLE app LOGIN PASSWORD '{db_password}';
          CREATE ROLE scaler LOGIN PASSWORD '{scaler_password}';
          CREATE ROLE orders_owner LOGIN PASSWORD '{migration}';
          ALTER DATABASE orders OWNER TO orders_owner;
          ALTER ROLE app SET idle_in_transaction_session_timeout = '2min';
          ALTER ROLE app SET statement_timeout = '90s';
          ALTER ROLE app SET client_connection_check_interval = '100ms';
        """, quiet=True)
        options = "store.recovery:5432/orders?sslmode=verify-full&sslrootcert=/etc/hatch/db/ca.crt"
        values = self.inputs(self.service, "hatch-service", {"DATABASE_URL": f"postgres://app:{db_password}@{options}"})
        import preflight
        preflight.migrate(self, self.service, "orders", "app", f"postgres://orders_owner:{migration}@{options}")
        self.service_values = values
        self.token = self.tokens["shop"] = values["HATCH_API_TOKEN"]
        self.read_token = values["PROTOFLOW_OPERATIONS_READ_TOKEN"]
        self.replay_token = values["PROTOFLOW_OPERATIONS_TOKEN"]
        assert len({self.token, self.read_token, self.replay_token}) == 3
        self.scaler_values = self.inputs(self.service, "hatch-scaler", {"KEDA_DATABASE_URL": f"postgres://scaler:{scaler_password}@{options}"},
                    kind="scaler")

    def helm(self, mode="fixed", *, release="shop", chart=None, image=None, extra=()):
        repo, tag = (image or self.image).rsplit(":", 1)
        extra = ("--set", "transactions.requireSchema=true", *extra)
        return self.run("helm", "upgrade", "--install", release, chart or self.chart, "-n", NS,
                        "--kube-context", self.context, "--wait", "--timeout=180s",
                        "--set-string", f"image.repository={repo},image.tag={tag}",
                        "--set", f"image.pullPolicy=Never,databaseCA=database-ca,worker.scaling.mode={mode}",
                        *extra, timeout=205)

    def image_values(self, name="shop"):
        image = self.image if name == "shop" else self.image + "-" + name
        repository, tag = image.rsplit(":", 1)
        return f"image:\n  repository: {repository}\n  tag: '{tag}'\n  pullPolicy: Never\n"

    def load_images(self, *images):
        self.guard()
        # A containerd-backed Docker engine can retain a multi-platform
        # index after pulling only one architecture. kind's --all-platforms
        # import then asks for layers that were never pulled on this runner.
        platform = self.kube("get", "node", self.node, "-o",
                             "jsonpath={.status.nodeInfo.operatingSystem}/{.status.nodeInfo.architecture}")
        if not re.fullmatch(r"linux/[a-z0-9_]+", platform):
            raise RuntimeError("expected a Linux kind node")
        version = self.run("docker", "version", "--format", "{{.Server.APIVersion}}")
        if tuple(map(int, version.split("."))) < (1, 48) or "--platform" not in self.run("docker", "image", "save", "--help"):
            # Classic Docker's local store has a single platform per tag.
            self.run("kind", "load", "docker-image", "--name", self.name, *images, timeout=300)
            return
        print("Loading the node's image variants for", platform, flush=True)
        with tempfile.TemporaryDirectory(dir=self.root) as directory:
            archive = pathlib.Path(directory) / "native.tar"
            self.run("docker", "image", "save", "--platform", platform,
                     "--output", archive, *images, timeout=300)
            self.run("kind", "load", "image-archive", archive, "--name", self.name, timeout=300)

    def deploy_other(self, name, extra=()):
        """Use a separate database, principal, secret and image in this lab."""
        self.guard()
        if not re.fullmatch("[a-z]{3,16}", name):
            raise ValueError("expected an internal test case name")
        cwd = self.root / name
        image = self.image + "-" + name
        self.images.append(image)
        self.run("go", "test", "-mod=readonly", "./...", cwd=cwd, timeout=300)
        self.run("docker", "build", "-t", image, ".", cwd=cwd, timeout=900)
        self.load_images(image)
        password = secrets.token_hex(32)
        migration = secrets.token_hex(32)
        self.sql(f"""
          CREATE ROLE {name} LOGIN PASSWORD '{password}';
          CREATE ROLE {name}_owner LOGIN PASSWORD '{migration}';
          CREATE DATABASE {name} OWNER {name}_owner;
          ALTER ROLE {name} SET client_connection_check_interval = '100ms';
        """, quiet=True)
        url = f"postgres://{name}:{password}@store.recovery:5432/{name}?sslmode=verify-full&sslrootcert=/etc/hatch/db/ca.crt"
        import preflight
        preflight.migrate(self, cwd, name, name, url.replace(f"{name}:{password}@", f"{name}_owner:{migration}@"))
        values = self.inputs(cwd, name, {"DATABASE_URL": url})
        self.tokens[name] = values["HATCH_API_TOKEN"]
        assert self.tokens[name] != self.token
        self.helm(release=name, chart=cwd / "deploy/helm", image=image, extra=("--set", "existingSecret=" + name, *extra))
        return values

    # Each lab has fresh volumes, credentials, pods and application images.
    # Avoid pulling the identical PostgreSQL tag for each cluster of a run.
    database_image_id = None

    def prepare(self):
        print("Generating a service from this checkout and building its Dockerfile", flush=True)
        self.run("go", "build", "-o", str(self.root / "hatch"), "./cmd/hatch", cwd=HERE.parents[1], timeout=480)
        self.run(str(self.root / "hatch"), "init", "orders", "--target", "kubernetes", "--operations", "replay",
                 timeout=300)
        self.run("docker", "build", "-t", self.image, ".", cwd=self.service, timeout=900)
        if Lab.database_image_id is None:
            self.run("docker", "pull", DATABASE, timeout=300)
            Lab.database_image_id = self.run("docker", "image", "inspect", DATABASE, "--format", "{{.Id}}")
        elif Lab.database_image_id != self.run("docker", "image", "inspect", DATABASE, "--format", "{{.Id}}"):
            raise RuntimeError("database image changed between clusters")
        self.load_images(DATABASE, self.image)
        self.database()
        import preflight
        self.preflight = preflight.verify(self)
        self.helm()


@contextlib.contextmanager
def ephemeral(*, two_nodes=False):
    with tempfile.TemporaryDirectory(prefix="hatch-recovery-") as directory:
        lab = Lab(pathlib.Path(directory), "hatch-recovery-" + secrets.token_hex(5), two_nodes=two_nodes)
        if lab.name in lab.run("kind", "get", "clusters").splitlines():
            raise RuntimeError("name already in use")
        print("Creating a disposable kind cluster", lab.name, flush=True)
        try:
            flags, config = [], None
            if two_nodes:
                flags = ["--config", "-"]
                config = json.dumps(dict(kind="Cluster", apiVersion="kind.x-k8s.io/v1alpha4",
                                         nodes=[{"role": "control-plane"}, {"role": "worker"}]))
            lab.run("kind", "create", "cluster", "--name", lab.name, "--image", NODE, "--kubeconfig",
                    lab.env["KUBECONFIG"], *flags, "--wait", "180s", data=config, timeout=600)
            lab.guard()
            yield lab
        finally:
            # The random name belongs to this invocation, even after a partial create.
            lab.run("kind", "delete", "cluster", "--name", lab.name, "--kubeconfig", lab.env["KUBECONFIG"])
            subprocess.run(["docker", "image", "rm", *lab.images], env=lab.env, capture_output=True, timeout=90)
