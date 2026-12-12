import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup
from uptime_actor import save_uptime_actors

assert len(sys.argv) == 4
phase, base, saved = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
target_url = "http://127.0.0.1:18082/redirect"


def token(browser, scope):
    body = browser.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "HTTP monitor creation fixture",
    })
    return {"Authorization": "Bearer " + body["token"]}


def seed_project(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    team = actor.document(f"/api/0/organizations/{org['slug']}/teams/", 201,
                          method="POST", payload={"slug": "uptime"})
    project = actor.document(f"/api/0/teams/{org['slug']}/{team['slug']}/projects/", 201,
                             method="POST", payload={"name": "Monitored project", "platform": "go"})
    return org, project


def root(numeric=False):
    org = state["org"]
    return f"/api/0/organizations/{org['id' if numeric else 'slug']}/monitors/"


def payload(name, **changes):
    return {
        "monitorType": "GET", "name": name, "url": target_url,
        "expectedStatus": 200, "expectedBody": "Disposable service ready",
        "interval": 86400, "timeout": None, **changes,
    }


def assert_config(document, supplied, project=None):
    assert document["id"] > 0 and document["organizationID"] == int(state["org"]["id"])
    assert document["monitorType"] == "GET" and document["created"].endswith("Z")
    assert document["endpointID"] is None and document["heartbeatEndpoint"] is None
    assert document["projectID"] == (str(project["id"]) if project else None)
    assert document["projectName"] == (project["name"] if project else None)
    assert document["environmentID"] is None and document["envName"] is None
    for field in ("name", "url", "expectedStatus", "expectedBody", "interval", "timeout"):
        assert document[field] == supplied[field], field
    assert document["confirmationThreshold"] == supplied.get("confirmationThreshold", 1)


def observe_check(document, supplied, project=None):
    path = root() + f"{document['id']}/"
    deadline = time.monotonic() + 25
    while time.monotonic() < deadline:
        existing = client.document(path, headers=state["read"])
        assert_config(existing, supplied, project)
        assert existing["created"] == document["created"]
        if existing["isUp"] is True:
            history = client.document(path + "checks/", headers=state["read"])
            assert history and history[0]["isUp"] and history[0]["reason"] is None
            assert isinstance(history[0]["responseTime"], int) and history[0]["responseTime"] >= 0
            return existing, history
        time.sleep(0.3)
    raise AssertionError("The worker did not check the newly created disposable monitor.")


def check_denials():
    sample = payload("Invalid local fixture")
    client.request(root(), 403, method="POST", payload=sample, headers=state["read"])
    client.request(root(), 404, method="POST", payload=sample, headers=state["outside"])
    for key, value in (("url", ""), ("expectedStatus", None), ("interval", 0)):
        client.request(root(), 422, method="POST", payload={**sample, key: value}, headers=state["write"])
    missing = {key: value for key, value in sample.items() if key not in ("expectedBody", "timeout")}
    client.request(root(), 422, method="POST", payload=missing, headers=state["write"])


def login(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


if phase == "reference":
    owner, credentials = reference_signup(base, "get-create@example.test")
    outsider, _ = reference_signup(base, "get-create-other@example.test")
    save_uptime_actors(base, owner, outsider)
    org, project = seed_project(owner, "HTTP GET Creation Fixture")
    _, foreign = seed_project(outsider, "HTTP GET Other Fixture")
    state.update({
        "org": org, "project": project, "foreign": foreign, "owner": credentials,
        "read": token(owner, "org:read"), "write": token(owner, "project:write"),
        "outside": token(outsider, "project:write"),
    })
    check_denials()
    supplied = payload("Reference GET monitor", project=str(project["id"]), confirmationThreshold=2, timeout=2)
    created = client.document(root(True), 201, method="POST", headers=state["write"], payload=supplied)
    assert_config(created, supplied, project)
    _, history = observe_check(created, supplied, project)
    state["reference"] = {"monitor": created, "supplied": supplied, "history": history}
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip created a scoped GET monitor with a null heartbeat endpoint and checked its local URL.")
elif phase == "baseline":
    code, _ = client.request(root(), (401, 403, 404, 405, 422), method="POST",
                             payload=payload("Baseline rejects HTTP GET"), headers=state["write"])
    print(f"Previous GoodSentry rejected a regular GET monitor creation. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    old = state["reference"]
    _, retained = observe_check(old["monitor"], old["supplied"], state["project"])
    assert all(entry in retained for entry in old["history"])
    check_denials()
    supplied = payload("Candidate GET monitor", project=str(state["foreign"]["id"]))
    actor = login(state["owner"], True)
    alias = {"monitorType": "monitor_type", "expectedStatus": "expected_status", "expectedBody": "expected_body"}
    wire = {alias.get(field, field): value for field, value in supplied.items()}
    created = actor.document(root(), 201, method="POST", payload=wire)
    assert_config(created, supplied)
    _, history = observe_check(created, supplied)
    state["candidate"] = {"monitor": created, "supplied": supplied, "history": history}
    state_path.write_text(json.dumps(state))
    print("GoodSentry created and checked a GET monitor without associating the foreign project.")
else:
    for source in ("reference", "candidate"):
        saved = state[source]
        project = state["project"] if source == "reference" else None
        _, retained = observe_check(saved["monitor"], saved["supplied"], project)
        assert all(entry in retained for entry in saved["history"])
    print("Returning GlitchTip read both GET monitor configurations and their stored checks on the same database.")
