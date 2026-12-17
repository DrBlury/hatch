"""Exercise an accepted submission with a lost HTTP response and a fresh process."""
from __future__ import annotations

import contextlib
import http.client
import http.server
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import threading
import time

HERE = Path(__file__).resolve().parent
ROUTE = "/v1/depots/D7/returns?inspected=true"
BODY = json.dumps({"ticket": "RET-7", "items": [
    {"sku": "case", "quantity": 2, "credit_cents": 1299},
    {"sku": "cable", "quantity": 1, "credit_cents": 582},
]}).encode()


def request(port, path, body=None, headers=None):
    with contextlib.closing(http.client.HTTPConnection("127.0.0.1", port, timeout=8)) as client:
        client.request("GET" if body is None else "POST", path, body, headers or {})
        response = client.getresponse()
        response.read()
        return response.status, response.headers


def lose_reply(port, headers):
    """The gateway reads the actual upstream 202, then closes the downstream socket."""
    received = []

    class Gateway(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            self.connection.settimeout(8)
            assert self.path == "/gateway" + ROUTE
            assert int(self.headers["Content-Length"]) == len(BODY)
            body = self.rfile.read(len(BODY))
            forwarded = {name: self.headers[name] for name in headers}
            received.append(request(port, self.path.removeprefix("/gateway"), body, forwarded))
            self.close_connection = True

    with http.server.HTTPServer(("127.0.0.1", 0), Gateway) as proxy:
        proxy.timeout = 12
        thread = threading.Thread(target=proxy.handle_request)
        thread.start()
        try:
            request(proxy.server_port, "/gateway" + ROUTE, BODY, headers)
            raise AssertionError("an accepted reply reached the client")
        except http.client.RemoteDisconnected:
            pass
        finally:
            thread.join(15)
    (code, response), = received
    assert code == 202 and response.get("Hatch-Event") == "published"
    assert not response.get("Idempotency-Replayed") and response.get("Hatch-Submission-ID")
    return response["Hatch-Submission-ID"]


@contextlib.contextmanager
def process(root, env, role, db_port):
    settings = dict(HATCH_ROLE=role, APP_BIND_HOST="127.0.0.1", METRICS_BIND_HOST="127.0.0.1",
                    DATABASE_URL=f"postgres://hatch@127.0.0.1:{db_port}/hatch?sslmode=disable")
    port = int(env["APP_SERVER_PORT"])
    with subprocess.Popen([root / "app"], cwd=root, env=settings, stdout=subprocess.DEVNULL) as app:
        try:
            for _ in range(150):
                if app.poll() is not None:
                    raise RuntimeError("generated service exited during startup")
                try:
                    if request(port, "/readyz")[0] == 200:
                        break
                except (OSError, http.client.HTTPException):
                    pass
                time.sleep(0.2)
            else:
                raise TimeoutError("service readiness")
            yield port
        finally:
            if app.poll() is None:
                app.kill()
            app.wait(timeout=10)


def exercise(root):
    project = "hatch-returns-" + secrets.token_hex(10)
    env = dict(line.split("=", 1) for line in (root / ".env").read_text().splitlines()
               if "=" in line and not line.startswith("#"))

    def compose(*args, data=None):
        return subprocess.check_output(["docker", "compose", "-p", project, *args], cwd=root,
                                       env=dict(os.environ, HATCH_DB_PORT="0"), input=data,
                                       text=True, timeout=180).strip()

    def sql(statement):
        return compose("exec", "-T", "database", "psql", "-XAtq", "-v", "ON_ERROR_STOP=1",
                       "-U", "hatch", "-d", "hatch", data=statement + "\n")

    headers = {"Authorization": "Bearer " + env["HATCH_API_TOKEN"], "Idempotency-Key": "return-7",
               "Content-Type": "application/json", "X-Desk": "north"}
    try:
        compose("up", "-d", "--wait", "--wait-timeout", "120", "database")
        host, db_port = compose("port", "database", "5432").rsplit(":", 1)
        assert host == "127.0.0.1" and db_port.isdigit()
        sql((root / "returns.sql").read_text())
        with process(root, env, "api", db_port) as port:
            reader = "Bearer " + env["PROTOFLOW_OPERATIONS_READ_TOKEN"]
            assert request(port, ROUTE, BODY, dict(headers, Authorization=reader))[0] == 401
            assert request(port, ROUTE, BODY.replace(b'"quantity": 2', b'"quantity": 0'), headers)[0] == 400
            assert sql("SELECT count(*) FROM protoflow.inbox") == "0"
            submission = lose_reply(port, headers)
        topics = sql("SELECT topic FROM protoflow.messages ORDER BY topic")
        assert topics.splitlines() == ["returns.new.pfsub.accounting", "returns.new.pfsub.audit"]
        print("Lost the first HTTP 202. Both copies survived API termination.", flush=True)

        def verify():
            for _ in range(100):
                if sql("SELECT count(*) FROM protoflow.messages") == "0":
                    break
                time.sleep(0.2)
            else:
                raise TimeoutError("delivery")
            assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"
            assert sql("SELECT count(*) FROM protoflow.inbox") == "3"
            assert sql("SELECT depot,credits,units,cents FROM depot_credit") == "D7|1|3|3180"
            assert sql("SELECT depot,desk,inspected,ticket,submission FROM return_audit") == \
                "D7|north|t|RET-7|" + submission

        for attempt in range(2):
            with process(root, env, "all", db_port) as port:
                code, response = request(port, ROUTE, BODY, headers)
                assert code == 202 and response["Idempotency-Replayed"] == "true"
                assert response["Hatch-Submission-ID"] == submission
                for url, body, meta in (
                    (ROUTE.replace("D7", "D8"), BODY, headers),
                    (ROUTE.replace("true", "false"), BODY, headers),
                    (ROUTE, BODY.replace(b"RET-7", b"RET-8"), headers),
                    (ROUTE, BODY, {**headers, "X-Desk": "south"}),
                ):
                    assert request(port, url, body, meta)[0] == 409
                verify()
                print(f"Retry {attempt + 1} returned the original submission. Four changed requests "
                      "rejected. One credit for 3180 cents, three units and one audit row.", flush=True)
    finally:
        compose("down", "--volumes", "--timeout", "10")


def main():
    if not __debug__:
        raise SystemExit("Run without -O so the checks are enabled.")
    if os.getenv("HATCH_BIN") and not Path(os.environ["HATCH_BIN"]).is_absolute():
        raise SystemExit("Use an absolute HATCH_BIN path or put hatch on PATH.")
    with tempfile.TemporaryDirectory() as work:
        root = Path(work).resolve() / "returns"
        subprocess.run(["bash", HERE / "build.sh"], cwd=work, check=True, timeout=420)
        subprocess.run(["go", "build", "-mod=readonly", "-o", "app", "."], cwd=root, check=True, timeout=300)
        exercise(root)


if __name__ == "__main__":
    main()
