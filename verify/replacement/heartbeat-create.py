import json
import os
from pathlib import Path
from subprocess import PIPE, run
import sys
import time
from urllib.parse import urlsplit
from uuid import UUID

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) == 5, "Usage: heartbeat-create.py PHASE URL PRIVATE_STATE_PATH SDK_FIXTURE"
phase, base, saved, fixture = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)


def organization_root(org, identifier="slug"):
    return f"/api/0/organizations/{org[identifier]}/"


def issue_token(actor, *scopes):
    data = actor.document("/api/0/api-tokens/", 201, method="POST",
                          payload={"scopes": list(scopes), "label": "Disposable heartbeat create fixture"})
    return {"Authorization": "Bearer " + data["token"]}


def candidate_session(credentials):
    actor = Browser(base)
    actor.request("/login", method="POST",
                  form={"identity": credentials["email"], "password": credentials["password"]})
    return actor


def seed_organization(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    root = organization_root(org)
    team = actor.document(root + "teams/", 201, method="POST", payload={"slug": "oncall"})
    project = actor.document(f"/api/0/teams/{org['slug']}/{team['slug']}/projects/", 201, method="POST",
                             payload={"name": "Monitored Worker", "platform": "go"})
    dsn = actor.document(f"/api/0/projects/{org['slug']}/{project['slug']}/keys/")[0]["dsn"]["public"]
    target = urlsplit(dsn)
    assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
    assert target.path == "/" + str(project["id"])
    capture = run([fixture], text=True, stdout=PIPE, stderr=PIPE, timeout=18, env={
        **os.environ, "SENTRY_DSN": dsn, "SENTRY_ENVIRONMENT": "heartbeat-test",
        "GOODSENTRY_FIXTURE_NO_RELEASE": "1",
    })
    assert capture.returncode == 0, "The official SDK fixture could not create a local event."
    for _ in range(50):
        environments = actor.document(root + "environments/?visibility=all")
        matches = [item for item in environments if item["name"] == "heartbeat-test"]
        if matches:
            assert len(matches) == 1
            return {"org": org, "project": project, "environment": matches[0]["id"]}
        time.sleep(0.2)
    raise AssertionError("The public environment catalog did not show the local SDK fixture.")


def payload(name, **updates):
    return {
        "monitorType": "Heartbeat", "name": name, "url": "", "expectedStatus": None,
        "expectedBody": "", "timeout": None, "interval": 420, **updates,
    }


def assert_monitor(document, org, supplied, project=None, environment=None):
    assert document["id"] > 0 and document["organizationID"] == int(org["id"])
    assert document["monitorType"] == "Heartbeat"
    assert document["created"].endswith("Z")
    assert document["projectID"] == (str(project["id"]) if project else None)
    assert document["projectName"] == (project["name"] if project else None)
    assert document["environmentID"] == environment and document["envName"] is None
    for name in ("name", "url", "expectedStatus", "expectedBody", "timeout", "interval"):
        assert document[name] == supplied[name], name
    assert document["confirmationThreshold"] == supplied.get("confirmationThreshold", 1)
    assert document["checks"] == [] and document["isUp"] is None and document["lastChange"] is None
    endpoint = urlsplit(document["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    key = document["endpointID"]
    assert UUID(key).version == 4 and endpoint.path == organization_root(org) + "heartbeat_check/" + key + "/"
    assert not endpoint.query and not endpoint.fragment


def read(org, id):
    return client.document(organization_root(org) + f"monitors/{id}/", headers=state["read"])


def assert_stored_monitor(org, monitor):
    current = read(org, monitor["id"])
    assert current.keys() == monitor.keys(), "Stored monitor fields changed"
    differences = sorted(field for field in monitor if current[field] != monitor[field])
    assert not differences, f"Stored monitor differs in {', '.join(differences)}"


def create(org, supplied, credential, *, identifier="slug", actor=client):
    return actor.document(organization_root(org, identifier) + "monitors/", 201,
                          method="POST", payload=supplied, headers=credential)


def assert_denials(org):
    path = organization_root(org) + "monitors/"
    supplied = payload("Must not create this monitor")
    client.request(path, 403, method="POST", payload=supplied)
    client.request(path, 403, method="POST", payload=supplied,
                   headers={"Authorization": "Bearer " + "0" * 64})
    for scope in ("org_read", "project_read", "project_admin"):
        error = client.document(path, 403, method="POST", payload=supplied, headers=state[scope])
        assert error == {"detail": "Permission denied. This endpoint requires one of ['project:write']; "
                                   "your token grants none of them."}, scope
    error = client.document(path, 404, method="POST", payload=supplied, headers=state["outside_write"])
    assert error == {"detail": "Organization not found."}
    for field, value, error_type in (
        ("interval", 0, "greater_than_equal"),
        ("interval", 86401, "less_than_equal"),
        ("timeout", 61, "less_than_equal"),
        ("confirmationThreshold", 101, "less_than_equal"),
    ):
        error = client.document(path, 422, method="POST", payload={**supplied, field: value}, headers=state["write"])
        details = error["detail"]
        assert isinstance(details, list) and len(details) == 1, field
        assert details[0]["type"] == error_type and details[0]["loc"][-1] == field, field


def all_creates(data, foreign, session):
    org, project, environment = data["org"], data["project"], data["environment"]
    # The reference worker may mark a short-interval heartbeat overdue while the full replay runs.
    creation_interval = 86400
    associated = payload("Associated heartbeat", project=str(project["id"]),
                         environmentID=environment, interval=creation_interval, timeout=20, confirmationThreshold=3)
    outside = payload("Unassociated heartbeat", project=str(foreign["project"]["id"]),
                      environmentID=foreign["environment"], interval=creation_interval)
    first = create(org, associated, state["write"], identifier="id")
    python_fields = {"monitorType": "monitor_type", "environmentID": "environment_id",
                     "expectedStatus": "expected_status", "expectedBody": "expected_body"}
    python_payload = {python_fields.get(name, name): value for name, value in outside.items() if name != "url"}
    second = create(org, python_payload, None, actor=session)
    assert_monitor(first, org, associated, project, environment)
    assert_monitor(second, org, outside)
    assert first["id"] != second["id"] and first["endpointID"] != second["endpointID"]
    for monitor in (first, second):
        assert_stored_monitor(org, monitor)
    return [first, second]


def report(org, monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path == organization_root(org) + "heartbeat_check/" + monitor["endpointID"] + "/"
    try:
        client.document(endpoint.path, 200, method="POST", payload={})
    except AssertionError:
        raise AssertionError("Pinned GlitchTip could not use the original local heartbeat URL.") from None
    current = read(org, monitor["id"])
    assert current["isUp"] is True and len(current["checks"]) == 1
    assert current["endpointID"] == monitor["endpointID"] and current["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]


if phase == "reference":
    owner, credentials = reference_signup(base, "monitor-creation@example.test")
    outsider, _ = reference_signup(base, "monitor-creation-other@example.test")
    state.update({
        "account": credentials, "own": seed_organization(owner, "Monitor Creation Fixture"),
        "foreign": seed_organization(outsider, "Unrelated Monitor Fixture"),
        "read": issue_token(owner, "org:read"), "write": issue_token(owner, "project:write"),
        "org_read": issue_token(owner, "org:read"), "project_read": issue_token(owner, "project:read"),
        "project_admin": issue_token(owner, "project:admin"),
        "outside_write": issue_token(outsider, "project:write"),
    })
    assert_denials(state["own"]["org"])
    state["reference"] = all_creates(state["own"], state["foreign"], owner)
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip created heartbeat monitors through bearer and session credentials.")
elif phase == "baseline":
    org = state["own"]["org"]
    code, _ = client.request(organization_root(org) + "monitors/", (401, 404, 405),
                             method="POST", payload=payload("Missing creation route"), headers=state["write"])
    print(f"GoodSentry baseline did not accept authorized heartbeat creation. HTTP {code}.")
    sys.exit(3)
else:
    org = state["own"]["org"]
    for monitor in state["reference"]:
        assert_stored_monitor(org, monitor)
    if phase == "candidate":
        assert_denials(org)
        state["candidate"] = all_creates(state["own"], state["foreign"], candidate_session(state["account"]))
        assert not {item["id"] for item in state["reference"]} & {item["id"] for item in state["candidate"]}
        state_path.write_text(json.dumps(state))
        print("GoodSentry created heartbeat monitors in the original organization and retained the older monitors.")
    else:
        for monitor in state["candidate"]:
            assert_stored_monitor(org, monitor)
            report(org, monitor)
        print("Pinned GlitchTip read newly created heartbeat monitors and accepted their original check-in URLs.")
