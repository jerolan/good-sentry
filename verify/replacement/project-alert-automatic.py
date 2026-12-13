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
state_file = Path(scratch) / "catalog.json"
browser = Browser(base)
environment = "local-alert-evaluation"
threshold = int(os.environ["GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD"])
assert threshold in (1, 2)
expiry = os.environ["GOODSENTRY_AUTOMATIC_ALERT_EXPIRY"] == "enabled"
window = 3 if expiry else 10
batch = os.environ["GOODSENTRY_AUTOMATIC_ALERT_BATCH"] == "enabled"
receiver_path = {204: "/accepted", 503: "/unavailable"}[int(os.environ["GOODSENTRY_AUTOMATIC_ALERT_RESPONSE"])]


def collection(state, name):
    return f"/api/0/projects/{state['org']}/{state['project']}/{name}/"


def dsn(state):
    return browser.document(collection(state, "keys"), headers=state["reader"])[0]["dsn"]["public"]


def read_issue(state, event_id):
    path = collection(state, "events") + event_id + "/"
    for _ in range(30):
        status, body = browser.request(path, (200, 404), headers=state["reader"])
        if status == 200:
            break
        time.sleep(1)
    assert status == 200
    event = json.loads(body)
    assert event["eventID"] == event_id
    issue_id = int(event["groupID"])
    issue = browser.document(f"/api/0/issues/{issue_id}/", headers=state["reader"])
    return {"event": event_id, "id": issue_id, "title": issue["title"]}


def ingest(state, variant, env, text=""):
    event_id = subprocess.check_output([os.environ["GOODSENTRY_AUTOMATIC_ALERT_SDK"]], text=True, env={
        **os.environ, "SENTRY_DSN": state["dsn"], "GOODSENTRY_FIXTURE_VARIANT": variant,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1", "SENTRY_ENVIRONMENT": env,
        "GOODSENTRY_FIXTURE_TEXT_PROBE": text,
        "GOODSENTRY_FIXTURE_TAGS": json.dumps({"primary_tag": "alpha", "secondary_tag": "beta"}) if batch else "",
    }).strip()
    return read_issue(state, event_id)


if phase == "reference":
    owner, _ = reference_signup(base, "automatic-alert-owner@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Local automatic alerts"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "triage"})
    project = owner.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST", payload={
        "name": "automatic-generic-webhook", "slug": "automatic-generic-webhook", "platform": "go",
    })
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Automatic notification proof", "scopes": ["project:read", "event:read"],
    })["token"]
    state = {"org": org, "project": project["slug"], "reader": {"Authorization": "Bearer " + token}}
    if not owner.document(collection(state, "keys")):
        owner.document(collection(state, "keys"), 201, method="POST", payload={"name": "Automatic notification proof"})
    state["dsn"] = dsn(state)
    recipients = [{"recipientType": "webhook", "url": f"http://alert-receiver:8090{receiver_path}"}]
    if batch:
        recipients = [
            {"recipientType": "webhook", "url": "http://alert-receiver:8090/unavailable", "tagsToAdd": ["primary_tag"]},
            {"recipientType": "webhook", "url": "http://alert-receiver:8090/accepted", "tagsToAdd": ["secondary_tag"]},
        ]
    state["rule"] = owner.document(collection(state, "alerts"), 201, method="POST", payload={
        "name": "Automatically deliver one matching issue", "quantity": threshold, "timespanMinutes": window,
        "environments": [environment],
        "alertRecipients": recipients,
    })
    assert state["rule"]["timespanMinutes"] == window and state["rule"]["quantity"] == threshold
    if expiry:
        # Seed each issue once before the window. No database or clock adjustments.
        state["expired"] = {
            "old": ingest(state, "", environment),
            "protected": ingest(state, "search", environment),
            "new": ingest(state, "", environment, "automatic-webhook-replacement"),
        }
        assert len({record["id"] for record in state["expired"].values()}) == 3
        start = time.monotonic()
        print(f"Waiting for the three matching SDK events to leave the {window}-minute window.", flush=True)
        time.sleep(window * 60 + 5)
        assert time.monotonic() - start > window * 60
    state["excluded"] = ingest(state, "alternate" if threshold == 1 else "", "other-environment")
    state["old"] = ingest(state, "", environment)
    assert (state["excluded"]["id"] == state["old"]["id"]) == (threshold == 2)
    if threshold == 2:
        state["threshold_peer"] = ingest(state, "alternate", environment)
        assert state["threshold_peer"]["id"] != state["old"]["id"]
else:
    state = json.loads(state_file.read_text())
    assert dsn(state) == state["dsn"]
    assert browser.document(collection(state, "alerts"), headers=state["reader"]) == [state["rule"]]
    assert read_issue(state, state["old"]["event"]) == state["old"]
    if phase == "threshold-reference":
        state["threshold_reference"] = ingest(state, "", environment)
        assert state["threshold_reference"]["id"] == state["old"]["id"]
        assert state["threshold_reference"]["event"] != state["old"]["event"]
    elif phase == "duplicate":
        repeat = ingest(state, "", environment)
        assert repeat["id"] == state["old"]["id"] and repeat["event"] != state["old"]["event"]
    elif phase == "baseline":
        state["new"] = ingest(state, "search", environment)
        assert state["new"]["id"] not in (state["old"]["id"], state["excluded"]["id"])
        if threshold == 2:
            state["threshold_baseline"] = ingest(state, "search", environment)
            assert state["threshold_baseline"]["id"] == state["new"]["id"]
            assert state["threshold_baseline"]["event"] != state["new"]["event"]
    elif phase == "protected":
        # Match the reference issue's environment sequence, including its expired seed.
        if threshold == 2:
            state["excluded_protected"] = ingest(state, "search", "other-environment")
        state["protected"] = ingest(state, "search", environment)
        assert state["protected"]["id"] not in (state["old"]["id"], state["excluded"]["id"])
        if threshold == 1:
            state["protected_peer"] = ingest(state, "", environment, "automatic-webhook-protected-peer")
            assert state["protected_peer"]["id"] not in (state["old"]["id"], state["excluded"]["id"], state["protected"]["id"])
        else:
            assert state["excluded_protected"]["id"] == state["protected"]["id"]
            state["threshold_candidate_peer"] = ingest(state, "", environment, "automatic-threshold-peer")
            assert state["threshold_candidate_peer"]["id"] not in (state["old"]["id"], state["protected"]["id"],
                                                                   state["threshold_peer"]["id"])
    elif phase == "threshold-protected":
        state["threshold_protected"] = ingest(state, "search", environment)
        assert state["threshold_protected"]["id"] == state["protected"]["id"]
        assert state["threshold_protected"]["event"] != state["protected"]["event"]

    elif phase == "receiver":
        # Match the reference issue's environment sequence, including its expired seed.
        if threshold == 2:
            state["excluded_new"] = ingest(state, "", "other-environment", "automatic-webhook-replacement")
        state["new"] = ingest(state, "", environment, "automatic-webhook-replacement")
        previous_issues = {record["id"] for key, record in state.items()
                           if key in ("old", "excluded", "protected", "protected_peer")}
        assert state["new"]["id"] not in previous_issues
        if threshold == 2:
            assert state["excluded_new"]["id"] == state["new"]["id"]
    elif phase == "threshold-receiver":
        state["threshold_new"] = ingest(state, "", environment, "automatic-webhook-replacement")
        assert state["threshold_new"]["id"] == state["new"]["id"]
        assert state["threshold_new"]["event"] != state["new"]["event"]
    elif phase == "after-response":
        record = state.get("new", state["old"])
        assert read_issue(state, record["event"]) == record
        print(f"Authenticated API retained SDK occurrence {record['event']} in issue {record['id']} after receiver response.")
    elif phase == "return":
        for label in ("excluded", "protected", "protected_peer", "new", "threshold_new", "threshold_peer", "threshold_candidate_peer"):
            if label in state:
                assert read_issue(state, state[label]["event"]) == state[label]


if expiry:
    for label, expired in state["expired"].items():
        if label not in state:
            continue
        current = state[label]
        assert expired["id"] == current["id"] and expired["event"] != current["event"]
        if phase == "return":
            assert read_issue(state, expired["event"]) == expired
            assert read_issue(state, current["event"]) == current
            second = state[{"old": "threshold_reference", "protected": "threshold_protected", "new": "threshold_new"}[label]]
            assert second["event"] != expired["event"]
            assert read_issue(state, second["event"]) == second
            print(f"Retained {label} issue {expired['id']}: expired {expired['event']}, recent {current['event']} and {second['event']}.")

state_file.write_text(json.dumps(state))
for label in ("excluded", "old", "threshold_reference", "threshold_baseline", "protected", "protected_peer", "threshold_protected", "new", "threshold_new"):
    if label in state:
        issue = state[label]
        print(f"{phase} {label} SDK occurrence {issue['event']} in issue {issue['id']}.")
