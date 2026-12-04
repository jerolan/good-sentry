"""Verify one merge just beyond the inline event limit on a disposable database."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.error import HTTPError
from urllib.parse import urlencode, urlsplit
from urllib.request import ProxyHandler, Request, build_opener

phase, origin, workspace, postgres = sys.argv[1:]
assert phase in ("reference", "candidate", "handoff", "pending", "return",
                 "reverse-seed", "reverse-queue", "reverse-candidate", "reverse-return",
                 "filtered-seed", "filtered-queue", "filtered-candidate", "filtered-handoff", "filtered-return")
assert re.fullmatch(r"goodsentry-ref-[a-z0-9]+-postgres-1", postgres)
work = Path(workspace)
state = json.loads((work / "sdk.json").read_text())
dsn = urlsplit(state["dsn"])
base = urlsplit(origin)
assert base.scheme == dsn.scheme == "http"
assert base.hostname == dsn.hostname == "127.0.0.1" and base.port == dsn.port
project_id = int(dsn.path[1:])
project = f"/api/0/projects/{state['org']}/synthetic-backend"
organization = f"/api/0/organizations/{state['org']}"
proof = work / "batch-pairs.json"
opener = build_opener(ProxyHandler({}))


def request(path, payload=None):
    headers = {"Authorization": f"Bearer {state['token']}", "Content-Type": "application/json"}
    data = json.dumps(payload).encode() if payload else None
    req = Request(origin + path, data=data, method="PUT" if data else "GET", headers=headers)
    with opener.open(req, timeout=6) as response:
        return response.status, json.load(response)


def capture(marker):
    event_id = subprocess.check_output(
        [work / "sdk"], text=True, timeout=15,
        env={**os.environ, "SENTRY_DSN": state["dsn"], "GOODSENTRY_FIXTURE_TEXT_PROBE": marker},
    ).strip()
    for attempt in range(40):
        try:
            event = request(project + f"/events/{event_id}/")[1]
            assert event["eventID"] == event_id and marker in event["title"]
            return {"event": event_id, "issue": int(event["groupID"]), "server_id": event["id"], "marker": marker}
        except HTTPError as error:
            if error.code != 404 or attempt == 39:
                raise
            time.sleep(0.2)


def psql(sql, *variables):
    return subprocess.check_output(
        ["docker", "exec", "-i", postgres, "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
         "-U", "postgres", "-d", "postgres", *variables],
        input=sql, text=True, timeout=12,
    ).strip()


def seed(event):
    # Cross the branch by one row without driving artificial ingestion traffic.
    rows = psql("""
WITH added AS (
    INSERT INTO issue_events_issueevent
    (id, event_id, timestamp, issue_id, organization_id, release_id, type, level, title, transaction, data, tags, hashes)
    SELECT uuidv7(), gen_random_uuid(), e.timestamp, e.issue_id, e.organization_id, e.release_id, e.type,
        e.level, e.title, e.transaction, e.data, e.tags, e.hashes
    FROM issue_events_issueevent e CROSS JOIN generate_series(1, 1000)
    WHERE e.event_id = :'event'::uuid
    RETURNING issue_id, organization_id, event_id
), counted AS (
    SELECT issue_id, organization_id, count(*) AS total FROM added GROUP BY issue_id, organization_id
), rollup AS (
    UPDATE issue_events_issueindex i SET count = i.count + c.total FROM counted c
    WHERE i.issue_id = c.issue_id AND i.organization_id = c.organization_id
)
SELECT event_id FROM added ORDER BY event_id;
""", "-v", f"event={event['event']}").splitlines()
    assert len(rows) == 1000
    return [rows[0].replace("-", ""), rows[-1].replace("-", "")]


def merge_path(pair):
    return organization + "/issues/?" + urlencode([
        ("id", pair["source"]["issue"]), ("id", pair["target"]["issue"]),
    ])


def listings(pair):
    return dict((int(row["id"]), int(row["count"])) for row in request(merge_path(pair))[1])


def merge(pair):
    source, target = pair["source"]["issue"], pair["target"]["issue"]
    assert listings(pair) == {source: 1001, target: 1}
    assert request(merge_path(pair), {"merge": 1}) == (
        200, {"status": None, "status_details": None, "merge": 1, "assigned_to": None},
    )


def check_finished(pair, count=1002):
    target, source = pair["target"]["issue"], pair["source"]["issue"]
    seen = []
    for _ in range(100):
        result = listings(pair)
        if result not in seen:
            seen.append(result)
        if result == {target: count}:
            break
        assert result == {source: 1001, target: 1001}, seen
        time.sleep(0.08)
    assert result == {target: count}, seen
    for sample in [pair["source"]["event"], pair["target"]["event"], *pair["seeded"]]:
        event = request(project + f"/events/{sample}/")[1]
        assert event["eventID"] == sample and int(event["groupID"]) == target
        if sample == pair["source"]["event"]:
            assert event["id"] == pair["source"]["server_id"]
    hashes = request(organization + f"/issues/{target}/hashes/")[1]
    assert len(hashes) == 2
    print(json.dumps({"phase": phase, "states": seen, "source": source, "target": target,
                      "hashes": sorted(row["id"] for row in hashes)}, sort_keys=True))


def recur(pair, count=1003):
    event = capture(pair["source"]["marker"])
    assert event["issue"] == pair["target"]["issue"]
    check_finished(pair, count)
    print(json.dumps({"phase": phase, "recurrence": event, "count": count}, sort_keys=True))
    return event


def make_filtered_pair(side):
    source, target, excluded = [capture(f"filtered merge {side} {word}") for word in ("source", "dest", "excluded")]
    assert source["issue"] < target["issue"] < excluded["issue"]
    _, document = request(f"/api/0/issues/{excluded['issue']}/", {"status": "ignored"})
    assert document["status"] == "ignored"
    return {"source": source, "target": target, "excluded": excluded, "seeded": seed(source)}


def submit_filtered(pair):
    params = [("id", pair[name]["issue"]) for name in ("source", "target", "excluded")]
    params.append(("status", "unresolved"))
    assert listings(pair) == {pair["source"]["issue"]: 1001, pair["target"]["issue"]: 1}
    assert request(project + "/issues/?" + urlencode(params), {"merge": 1}) == (
        200, {"status": None, "status_details": None, "merge": 1, "assigned_to": None},
    )
    check_excluded(pair)


def check_excluded(pair):
    excluded = pair["excluded"]
    _, issue = request(f"/api/0/issues/{excluded['issue']}/")
    _, event = request(project + f"/events/{excluded['event']}/")
    assert issue["status"] == "ignored" and int(issue["count"]) == 1
    assert int(event["groupID"]) == excluded["issue"] and event["id"] == excluded["server_id"]


def read_filtered_task(pair, keyed):
    raw = psql("""
SELECT json_build_object('id', id, 'status', status, 'unique_key', unique_key,
                         'data', convert_from(data, 'UTF8')::jsonb)
FROM db_queuedtask WHERE queue = 'default' AND status = 'QUEUED'
    AND ((:'keyed' = 'true' AND unique_key = :'key')
      OR (:'keyed' = 'false' AND unique_key IS NULL
        AND strpos(encode(data, 'escape'), '{"func":"apps.issue_events.tasks.update_issues_task",') = 1));
""", "-v", f"keyed={str(keyed).lower()}", "-v", f"key=goodsentry:issue-merge:{project_id}")
    row = json.loads(raw)
    assert row["status"] == "QUEUED"
    assert row["data"]["kwargs"]["update_params"]["merge"] == pair["target"]["issue"]
    print(json.dumps(row, sort_keys=True))
    return row["id"]


if phase == "filtered-seed":
    pairs = {side: make_filtered_pair(side) for side in ("reference", "candidate")}
    proof.write_text(json.dumps(pairs))
    print(json.dumps(pairs, sort_keys=True))
elif phase.startswith("filtered-"):
    pairs = json.loads(proof.read_text())
    reference, candidate = pairs["reference"], pairs["candidate"]
    if phase == "filtered-queue":
        submit_filtered(reference)
        assert listings(reference) == {reference["source"]["issue"]: 1001, reference["target"]["issue"]: 1001}
        reference["task"] = read_filtered_task(reference, False)
    elif phase == "filtered-candidate":
        check_finished(reference)
        assert psql("SELECT count(*) FROM db_queuedtask WHERE id = :'id'::uuid;", "-v", f"id={reference['task']}") == "0"
        reference["candidate_event"] = recur(reference)
        check_excluded(reference)
    elif phase == "filtered-handoff":
        submit_filtered(candidate)
        assert listings(candidate) == {candidate["source"]["issue"]: 1001, candidate["target"]["issue"]: 1001}
        candidate["task"] = read_filtered_task(candidate, True)
    else:
        check_finished(reference, 1003)
        event = request(project + f"/events/{reference['candidate_event']['event']}/")[1]
        assert event["id"] == reference["candidate_event"]["server_id"]
        assert int(event["groupID"]) == reference["target"]["issue"]
        check_finished(candidate)
        assert psql("SELECT count(*) FROM db_queuedtask WHERE id = :'id'::uuid;", "-v", f"id={candidate['task']}") == "0"
        recur(candidate)
        check_excluded(reference)
        check_excluded(candidate)
    proof.write_text(json.dumps(pairs))
elif phase == "reverse-seed":
    source, target = [capture(f"reverse merge {word}") for word in ("source", "dest")]
    assert source["issue"] < target["issue"]
    pair = {"source": source, "target": target, "seeded": seed(source)}
    proof.write_text(json.dumps(pair))
    print(json.dumps(pair, sort_keys=True))
elif phase == "reverse-queue":
    pair = json.loads(proof.read_text())
    merge(pair)
    assert listings(pair) == {pair["source"]["issue"]: 1001, pair["target"]["issue"]: 1001}
    raw = psql("""
SELECT json_build_object('id', id, 'status', status, 'unique_key', unique_key,
                         'data', convert_from(data, 'UTF8')::jsonb)
FROM db_queuedtask
WHERE queue = 'default' AND status = 'QUEUED' AND unique_key IS NULL
  AND strpos(encode(data, 'escape'), '{"func":"apps.issue_events.tasks.update_issues_task",') = 1;
""")
    row = json.loads(raw)
    assert row["unique_key"] is None and row["status"] == "QUEUED"
    assert row["data"]["kwargs"]["update_params"]["merge"] == pair["target"]["issue"]
    pair["task"] = row["id"]
    proof.write_text(json.dumps(pair))
    print(json.dumps(row, sort_keys=True))
elif phase in ("reverse-candidate", "reverse-return"):
    pair = json.loads(proof.read_text())
    if phase == "reverse-candidate":
        check_finished(pair)
        remaining = psql("SELECT count(*) FROM db_queuedtask WHERE id = :'id'::uuid;", "-v", f"id={pair['task']}")
        assert remaining == "0"
        pair["candidate_event"] = recur(pair)
        proof.write_text(json.dumps(pair))
    else:
        check_finished(pair, 1003)
        candidate = pair["candidate_event"]
        event = request(project + f"/events/{candidate['event']}/")[1]
        assert event["id"] == candidate["server_id"] and int(event["groupID"]) == pair["target"]["issue"]
        recur(pair, 1004)
elif phase == "reference":
    pairs = {}
    for side in ("reference", "candidate", "handoff"):
        source, target = [capture(f"bounded merge {side} {word}") for word in ("source", "dest")]
        assert source["issue"] < target["issue"]
        pairs[side] = {"source": source, "target": target, "seeded": seed(source)}
    proof.write_text(json.dumps(pairs))
    merge(pairs[phase])
    check_finished(pairs[phase])
    recur(pairs[phase])
else:
    pairs = json.loads(proof.read_text())
    if phase == "candidate":
        merge(pairs[phase])
        check_finished(pairs[phase])
        recur(pairs[phase])
    elif phase == "handoff":
        merge(pairs[phase])
        print(json.dumps({"phase": phase, "reply": 200, "source": pairs[phase]["source"]["issue"],
                          "target": pairs[phase]["target"]["issue"]}))
    elif phase == "pending":
        row = psql("""
SELECT id::text || ' ' || status
FROM db_queuedtask WHERE queue = 'default' AND unique_key = :'key' AND status = 'QUEUED';
""", "-v", f"key=goodsentry:issue-merge:{project_id}")
        assert row.endswith(" QUEUED"), row
        print(json.dumps({"phase": phase, "queued": row.split()[0], "source": pairs["handoff"]["source"]["issue"],
                          "target": pairs["handoff"]["target"]["issue"]}))
    else:
        check_finished(pairs["candidate"], 1003)
        check_finished(pairs["handoff"])
        recur(pairs["handoff"])
