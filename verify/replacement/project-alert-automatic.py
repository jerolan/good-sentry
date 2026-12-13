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
    state["rule"] = owner.document(collection(state, "alerts"), 201, method="POST", payload={
        "name": "Automatically deliver one matching issue", "quantity": 1, "timespanMinutes": 10,
        "environments": [environment],
        "alertRecipients": [{"recipientType": "webhook", "url": "http://alert-receiver:8090/accepted"}],
    })
    state["excluded"] = ingest(state, "alternate", "other-environment")
    state["old"] = ingest(state, "", environment)
    assert state["excluded"]["id"] != state["old"]["id"]
else:
    state = json.loads(state_file.read_text())
    assert dsn(state) == state["dsn"]
    assert browser.document(collection(state, "alerts"), headers=state["reader"]) == [state["rule"]]
    assert read_issue(state, state["old"]["event"]) == state["old"]
    if phase == "duplicate":
        repeat = ingest(state, "", environment)
        assert repeat["id"] == state["old"]["id"] and repeat["event"] != state["old"]["event"]
    elif phase == "baseline":
        state["new"] = ingest(state, "search", environment)
        assert state["new"]["id"] not in (state["old"]["id"], state["excluded"]["id"])
    elif phase == "protected":
        state["protected"] = ingest(state, "search", environment)
        assert state["protected"]["id"] not in (state["old"]["id"], state["excluded"]["id"])
        state["protected_peer"] = ingest(state, "", environment, "automatic-webhook-protected-peer")
        assert state["protected_peer"]["id"] not in (state["old"]["id"], state["excluded"]["id"], state["protected"]["id"])

    elif phase == "receiver":
        state["new"] = ingest(state, "", environment, "automatic-webhook-replacement")
        assert state["new"]["id"] not in (state["old"]["id"], state["excluded"]["id"],
                                      state["protected"]["id"], state["protected_peer"]["id"])
    elif phase == "return":
        for label in ("excluded", "protected", "protected_peer", "new"):
            assert read_issue(state, state[label]["event"]) == state[label]


state_file.write_text(json.dumps(state))
for label in ("excluded", "old", "protected", "protected_peer", "new"):
    if label in state:
        issue = state[label]
        print(f"{phase} {label} SDK occurrence {issue['event']} in issue {issue['id']}.")
