"""Exercise a pending project status update against a disposable local stack."""
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, reference_signup

phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
assert phase in ("reference", "queue", "produce", "candidate", "return")
path = Path(scratch) / "catalog.json"
client = Browser(base)
slug = "batch-status"


def capture(state, label):
    event_id = subprocess.check_output([os.environ["GOODSENTRY_STATUS_SDK"]], text=True, timeout=20, env={
        **os.environ, "SENTRY_DSN": state["dsn"], "GOODSENTRY_FIXTURE_TEXT_PROBE": label,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()
    for _ in range(80):
        code, body = client.request(state["root"] + "events/" + event_id + "/", (200, 404), headers=state["reader"])
        if code == 200:
            event = json.loads(body)
            assert event["eventID"] == event_id and label in event["title"]
            return str(event["groupID"]), event_id
        time.sleep(0.25)
    raise AssertionError("SDK event did not arrive")


def statuses():
    rows = client.document(state["root"] + "issues/?limit=100", headers=state["reader"])
    return {row["id"]: row["status"] for row in rows}


if phase == "reference":
    owner, _ = reference_signup(base, "batch-status-owner@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Status checks"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "triage"})
    owner.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST",
                   payload={"name": slug, "slug": slug, "platform": "go"})
    root = f"/api/0/projects/{org}/{slug}/"
    keys = owner.document(root + "keys/")
    if not keys:
        keys = [owner.document(root + "keys/", 201, method="POST", payload={"name": "Local test"})]
    state = {"root": root, "dsn": keys[0]["dsn"]["public"]}
    for role, scope in [("reader", "event:read"), ("writer", "event:write")]:
        token = owner.document("/api/0/api-tokens/", 201, method="POST",
                               payload={"label": role, "scopes": [scope, "project:read"]})["token"]
        state[role] = {"Authorization": "Bearer " + token}
    state["issues"] = dict(capture(state, "batch-item-" + str(i)) for i in range(51))
    print("Unique SDK issues", len(state["issues"]), flush=True)
    assert len(state["issues"]) == 51
    assert statuses() == dict.fromkeys(state["issues"], "unresolved")
    path.write_text(json.dumps(state))
else:
    state = json.loads(path.read_text())
    assert state["dsn"] == client.document(state["root"] + "keys/", headers=state["reader"])[0]["dsn"]["public"]
    if phase == "produce":
        for suffix, body in [("?environment=reference-test", "resolved"), ("?query=is:unresolved+orchard", "resolved"), ("", "ignored")]:
            client.request(state["root"] + "issues/" + suffix, 422, method="PUT",
                           payload={"status": body}, headers=state["writer"])
            assert statuses() == dict.fromkeys(state["issues"], "unresolved")
        client.request(state["root"] + "issues/", 403, method="PUT",
                       payload={"status": "resolved"}, headers=state["reader"])
        assert statuses() == dict.fromkeys(state["issues"], "unresolved")
    if phase in ("queue", "produce"):
        response = client.document(state["root"] + "issues/", method="PUT",
                                   payload={"status": "resolved"}, headers=state["writer"])
        assert response["status"] == "resolved"
        rows = statuses()
        assert list(rows.values()).count("resolved") == 50
        print("50 resolved and 1 pending", flush=True)
        assert set(rows) == state["issues"].keys()
        pending, = [key for key, value in rows.items() if value == "unresolved"]
        state["pending"] = pending
        reopened = next(key for key, value in rows.items() if value == "resolved")
        client.document(state["root"] + "issues/?id=" + reopened, method="PUT",
                        payload={"status": "unresolved"}, headers=state["writer"])
        rows[reopened] = "unresolved"
        assert statuses() == rows
        state["reopened"] = reopened
        path.write_text(json.dumps(state))
        print("Pending issue", pending, "SDK event", state["issues"][pending], flush=True)
    else:
        if "late" not in state:
            late, ident = capture(state, "after-cutover")
            assert int(late) > max(map(int, state["issues"]))
            state["late"] = [late, ident]
            path.write_text(json.dumps(state))
        late, ident = state["late"]
        expected = dict.fromkeys(state["issues"], "resolved")
        expected[late] = "unresolved"
        expected[state["reopened"]] = "unresolved"
        for _ in range(20):
            if statuses() == expected:
                break
            time.sleep(1)
        assert statuses() == expected, "unprocessed status continuation or wrong selection"
        for key in (state["pending"], state["reopened"], late):
            event_id = ident if key == late else state["issues"][key]
            detail = client.document(state["root"] + "events/" + event_id + "/", headers=state["reader"])
            assert detail["eventID"] == event_id and str(detail["groupID"]) == key
        print(phase, "verified pending resolution, retained reopened issue", state["reopened"],
              "and later unresolved event", ident, flush=True)
