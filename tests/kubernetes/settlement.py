"""Independent subscribers, out-of-order replies and a worker lost at expiry."""
import hashlib
import json
import sys

from client import apis, pods, ready_pods
from cluster import HERE, ephemeral, until
from faults import blocked, stop_worker

CASE = "settlement"
BARRIERS = """
CREATE SEQUENCE billing_complete;
CREATE SEQUENCE billing_late;
CREATE SEQUENCE expiry;
GRANT USAGE ON SEQUENCE billing_complete,billing_late,expiry TO settlement;
CREATE FUNCTION suspend_output() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item jsonb := convert_from(NEW.payload,'UTF8')::jsonb;
BEGIN
  IF NEW.topic='billing.confirmed' THEN
    IF item->>'reference'='complete' THEN
      IF nextval('billing_complete')=1 THEN PERFORM pg_sleep(60); END IF;
    ELSIF nextval('billing_late')=1 THEN PERFORM pg_sleep(60);
    END IF;
  ELSIF NEW.topic='payments.expired' AND nextval('expiry')=1 THEN
    PERFORM pg_sleep(60);
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER suspend_output AFTER INSERT ON protoflow.messages
 FOR EACH ROW EXECUTE FUNCTION suspend_output();
"""


def key(ref):
    return "payment-" + hashlib.sha256(ref.encode()).hexdigest()


def exercise(lab):
    print("Creating a custom settlement API with a durable join and two subscribers", flush=True)
    lab.run("bash", str(HERE.parents[1] / "examples/settlement/build.sh"), timeout=360,
            extra_env={"HATCH_BIN": str(lab.root / "hatch")})
    topics = (lab.root / CASE / "deploy/helm/templates/_inputs.tpl").read_text()
    for queue in ["payments.authorized.pfsub.billing", "payments.authorized.pfsub.audit", "pf.clock.settlement"]:
        assert queue in topics
    lab.deploy_other(CASE)

    def sql(query):
        return lab.sql(query, database=CASE)

    def verify(reference, state):
        identity = key(reference)
        until(f"{reference} to reach its one decision", lambda: sql(f"""
        SELECT EXISTS(SELECT 1 FROM hatch_records WHERE collection='settlement_decisions'
        AND id='{identity}') AND NOT EXISTS(SELECT 1 FROM protoflow.messages)
        """) == "t", 130)
        assert sql(f"""SELECT state,fired FROM protoflow.workflows WHERE workflow_id='{identity}'""") == state + "|1"
        revision, data = sql(f"""SELECT revision,convert_from(data,'UTF8') FROM hatch_records
                   WHERE collection='settlement_decisions' AND id='{identity}'""").split("|", 1)
        result = json.loads(data)
        assert revision == "1" and result["id"] == identity and result["state"] == state
        assert result["missing"] == (["billing"] if state == "expired" else [])
        assert result["parts"] == ({"audit": 1300} if state == "expired" else {"audit": 1300, "billing": 1300})
        assert sql("SELECT count(*) FROM protoflow.dead_letter_queue") == "0"

    sql(BARRIERS)
    assert sql("SELECT string_agg(subscription,',' ORDER BY subscription) FROM protoflow.subscriptions") == "audit,billing"
    losses = set()
    for index, (reference, wait) in enumerate([("complete", 240), ("late", 12)]):
        identity = key(reference)
        with apis(lab, CASE) as (first, second):
            order = {"reference": reference, "cents": 1300, "wait_seconds": wait}
            code, headers, raw = first.request("POST", "/settlements", key=reference, body=order)
            assert code == 202 and json.loads(raw) == order and headers.get("Hatch-Event") == "published"
            code, headers, again = second.request("POST", "/settlements", key=reference, body=order)
            assert code == 202 and again == raw and headers.get("Idempotency-Replayed") == "true"
            assert first.request("POST", "/settlements", key=reference, body={**order, "cents": 1301})[0] == 409
        source_ip, = until("billing suspended", lambda: blocked(lab, CASE), 30, 0.2)
        # Both replies were processed, yet only one part was counted. Make
        # this assertion before signalling, while billing is still blocked.
        evidence = f"""
          SELECT state,revision,fired,parts ? 'audit',parts ? 'billing',
          (SELECT count(*) FROM protoflow.activity WHERE topic IN ('audit.confirmed','audit.duplicate') AND kind='processed'),
          (SELECT count(*) FROM protoflow.messages WHERE topic='payments.authorized.pfsub.billing')
          FROM protoflow.workflows WHERE workflow_id='{identity}'"""
        until("both audit replies while billing is paused",
              lambda: sql(evidence) == f"active|2|0|t|f|{(index + 1) * 2}|1", 7, 0.2)
        losses.add(stop_worker(lab, source_ip, "billing after both audit replies", CASE))
        if reference == "late":
            clock_ip, = until("deadline output before expiry commit", lambda: blocked(lab, CASE), 30, 0.2)
            assert sql("SELECT is_called,last_value FROM expiry") == "t|1"
            assert sql(f"""SELECT state,fired,clock_timestamp()>=due_at FROM protoflow.workflows
                        WHERE workflow_id='{identity}'""") == "active|0|t"
            losses.add(stop_worker(lab, clock_ip, "join expiry before commit", CASE))
            for role in ("worker", "api"):
                lab.kube("rollout", "restart", "deployment/" + CASE + "-" + role)
            for role in ("worker", "api"):
                lab.kube("rollout", "status", "deployment/" + CASE + "-" + role, "--timeout=130s")
        ready_pods(lab, "worker", 3, CASE)
        assert all(p["metadata"]["uid"] not in losses for p in pods(lab, "worker", CASE))
        verify(reference, "completed" if reference == "complete" else "expired")
    # The same reference under a fresh HTTP key must not open another join.
    with apis(lab, CASE) as (client, _):
        assert client.request("POST", "/settlements", key="again", body=order)[0] == 202
    verify("late", "expired")
    assert len(losses) == 3
    assert sql("SELECT last_value FROM billing_complete; SELECT last_value FROM billing_late; SELECT last_value FROM expiry") == "2\n2\n2"
    assert sql("SELECT count(*),sum(fired) FROM protoflow.workflows") == "2|2"
    assert sql("SELECT count(*),sum(revision) FROM hatch_records WHERE collection='settlement_decisions'") == "2|2"
    print("One settlement completed and one expired. The late reply had no second effect", flush=True)
    return dict(worker_sigkills=3, during_deadline=1, subscriptions=2, ignored_duplicate_replies=2,
                matched_key_retries=2, conflicting_keys_rejected=2, completed=1, expired=1,
                independent_audit=True, terminal_effects=2, pending=0, dead_letters=0, missing=0, duplicate_effects=0)


if __name__ == "__main__":
    if not __debug__:
        sys.exit("Run the recovery tests with assertions enabled")
    with ephemeral() as lab:
        lab.prepare()
        print(json.dumps(exercise(lab), indent=2))
