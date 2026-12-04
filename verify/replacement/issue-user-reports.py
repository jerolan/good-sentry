"""Replay ordinary user reports against the two owners of one loopback fixture."""

import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from session_check import Browser


phase, origin, workdir = sys.argv[1:]
assert phase in {"reference", "candidate", "return"}
work = Path(workdir)
state = json.loads((work / "sdk.json").read_text())
proof_path = work / "reports-proof.json"
proof = json.loads(proof_path.read_text())
dsn = urlsplit(state["dsn"])
assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1"
assert origin == f"http://127.0.0.1:{dsn.port}"
browser = Browser(origin)
headers = {"Authorization": "Bearer " + state["token"]}
direct = f"/api/0/issues/{proof['issue']}/user-reports/"
scoped = f"/api/0/organizations/{state['org']}/issues/{proof['issue']}/user-reports/"


def reports(path):
    return browser.document(path, headers=headers)


def response(path):
    with browser.opener.open(Request(origin + path, headers=headers), timeout=5) as reply:
        return json.load(reply), reply.headers


def pagination(path, expected, previously_issued=None):
    first, meta = response(path + "?limit=1")
    assert first == expected[:1]
    assert int(meta["X-Hits"]) == len(expected)
    assert int(meta["X-Max-Hits"]) == 1000
    links = dict((direction, url) for url, direction in re.findall(
        r'<([^>]+)>; rel="(previous|next)"; results="true"', meta["Link"]
    ))
    next_url = urlsplit(links["next"])
    assert next_url.hostname == "127.0.0.1" and next_url.port == dsn.port
    following = next_url.path + "?" + next_url.query
    page, next_meta = response(previously_issued or following)
    assert page == expected[1:2]
    assert 'rel="previous"; results="true"' in next_meta["Link"]
    return following


expected = proof["reference_rows"]
if phase == "return":
    expected = [proof["candidate_row"], *expected]
assert reports(direct) == expected
assert reports(scoped) == expected

if phase == "reference":
    proof["reference_next"] = pagination(direct, expected)
    proof_path.write_text(json.dumps(proof))
elif phase == "candidate":
    pagination(direct, expected, proof["reference_next"])
    env = {**os.environ, "SENTRY_DSN": state["dsn"]}
    event = subprocess.check_output([work / "sdk"], text=True, env=env, timeout=25).strip()
    assert re.fullmatch(r"[a-f0-9]{32}", event)
    project = f"/api/0/projects/{state['org']}/synthetic-backend"
    for _ in range(25):
        try:
            document = reports(f"{project}/events/{event}/")
        except AssertionError:
            time.sleep(0.4)
        else:
            break
    else:
        raise AssertionError("The SDK occurrence did not become visible")
    assert str(document["groupID"]) == proof["issue"]
    subprocess.run(
        ["python3", "verify/fixtures/feedback_submit.py", "legacy", event, "candidate"],
        env=env, check=True, timeout=20,
    )
    current = reports(direct)
    assert current[1:] == expected
    report = current[0]
    assert report == {
        "id": report["id"], "eventID": event, "event": {"eventId": event},
        "dateCreated": report["dateCreated"], "user": None, "name": "Local Reporter",
        "email": "reporter@example.com", "comments": "goodsentry feedback candidate legacy",
    }
    assert report["id"] > expected[0]["id"]
    assert reports(scoped) == current
    pagination(direct, current)
    proof.update(candidate=event, candidate_row=report)
    proof_path.write_text(json.dumps(proof))
    expected = current
else:
    pagination(direct, expected)
    document = reports(f"/api/0/projects/{state['org']}/synthetic-backend/events/{proof['candidate']}/")
    assert str(document["groupID"]) == proof["issue"]

print(json.dumps({"phase": phase, "issue": proof["issue"], "report_ids": [r["id"] for r in expected],
                  "report_event_ids": [r["eventID"] for r in expected]}))
