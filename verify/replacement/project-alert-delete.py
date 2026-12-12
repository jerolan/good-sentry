import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup


phase, base, scratch, *fixture_binary = sys.argv[1:]
origin = urlsplit(base)
assert (origin.scheme, origin.hostname) == ("http", "127.0.0.1") and origin.port
state_path = Path(scratch) / "catalog.json"
client = Browser(base)
slug = "alert-removal-project"


def setup(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    actor.document(f"/api/0/organizations/{org['slug']}/teams/", 201, method="POST", payload={"slug": "triage"})
    for project in (slug, "sibling-project"):
        actor.document(f"/api/0/teams/{org['slug']}/triage/projects/", 201, method="POST",
                       payload={"name": project, "slug": project, "platform": "go"})
    return org


def bearer(actor, scope):
    token = actor.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Disposable alert deletion", "scopes": [scope]})["token"]
    return {"Authorization": "Bearer " + token}


def route(org, suffix="alerts", project=slug):
    return f"/api/0/projects/{org}/{project}/{suffix}/"


def dsn(org, headers):
    return client.document(route(org, "keys"), headers=headers)[0]["dsn"]["public"]


def named_rule(actor, org, name, project=slug):
    return actor.document(route(org, project=project), 201, method="POST", payload={
        "name": name, "uptime": True, "alertRecipients": [{"recipientType": "email"}],
    })


def record_list(org, headers, project=slug):
    return client.document(route(org, project=project), headers=headers)


def delete(actor, org, rule, expected, headers=None, project=slug):
    path = route(org, f"alerts/{rule['id']}", project)
    return actor.request(path, expected, method="DELETE", headers=headers)


def login(credentials, side):
    actor = Browser(base)
    if side in ("candidate", "baseline"):
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


if phase == "seed":
    owner, owner_login = reference_signup(base, "alert-removal-owner@example.com")
    member, member_login = reference_signup(base, "alert-removal-member@example.com")
    outsider, _ = reference_signup(base, "alert-removal-outsider@example.com")
    org = setup(owner, "Alert Removal")
    other = setup(outsider, "Other Alert Removal")
    invite = owner.document(f"/api/0/organizations/{org['slug']}/members/", 201, method="POST",
                            payload={"email": member_login["email"], "orgRole": "member", "sendInvite": False})
    link = urlsplit(invite["inviteLink"])
    assert (link.scheme, link.netloc) == (origin.scheme, origin.netloc)
    try:
        joined = member.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The local member could not accept their invitation") from None
    assert joined["acceptInvite"]
    reader = bearer(owner, "project:read")
    events = bearer(owner, "event:read")
    original_dsn = dsn(org["slug"], reader)
    target = urlsplit(original_dsn)
    assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
    fixture = Path(__file__).resolve().parents[1] / "reference" / "fixture"
    command = fixture_binary or ["go", "run", "."]
    event = subprocess.check_output(command, cwd=fixture, text=True, env={
        **os.environ, "SENTRY_DSN": original_dsn, "SENTRY_ENVIRONMENT": "alert-removal-local",
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()
    issues = route(org["slug"], "issues")
    deadline = time.monotonic() + 25
    current = []
    while time.monotonic() < deadline:
        current = client.document(issues, headers=events)
        if current:
            break
        time.sleep(0.2)
    assert len(current) == 1 and len(event) == 32
    state = {"org": org, "other": other, "owner": owner_login, "member": member_login,
             "admin": bearer(owner, "project:admin"), "reader": reader,
             "writer": bearer(owner, "project:write"), "outsider": bearer(outsider, "project:admin"),
             "events": events, "dsn": original_dsn, "event": event, "issue": int(current[0]["id"]),
             "reference": named_rule(owner, org["slug"], "Reference deletes"),
             "candidate": named_rule(owner, org["slug"], "GoodSentry administrator deletes"),
             "candidate_session": named_rule(owner, org["slug"], "GoodSentry owner deletes"),
             "control": named_rule(owner, org["slug"], "Retained rule"),
             "sibling": named_rule(owner, org["slug"], "Sibling alert", "sibling-project"),
             "foreign": named_rule(outsider, other["slug"], "Foreign alert")}
    state_path.write_text(json.dumps(state))
    sys.exit()

state = json.loads(state_path.read_text())
org = state["org"]["slug"]
assert dsn(org, state["reader"]) == state["dsn"]
assert [int(issue["id"]) for issue in client.document(route(org, "issues"), headers=state["events"])] == [state["issue"]]
event = client.document(route(org, "events/" + state["event"]), headers=state["events"])
assert event["eventID"] == state["event"]
assert record_list(org, state["reader"], "sibling-project") == [state["sibling"]]
assert record_list(state["other"]["slug"], state["outsider"]) == [state["foreign"]]

if phase == "baseline":
    assert record_list(org, state["reader"]) == [state["control"], state["candidate_session"], state["candidate"]]
    status, _ = delete(client, org, state["candidate"], (401, 404, 405), state["admin"])
    assert record_list(org, state["reader"]) == [state["control"], state["candidate_session"], state["candidate"]]
    print(f"Exact baseline DELETE refused the authorized administrator with HTTP {status}.")
elif phase in ("reference", "candidate"):
    target = state[phase]
    expected_before = [state["control"], state["candidate_session"], state["candidate"]]
    if phase == "reference":
        expected_before.append(state["reference"])
    assert record_list(org, state["reader"]) == expected_before
    for headers in (state["reader"], state["writer"]):
        delete(client, org, target, 403, headers)
    delete(login(state["member"], phase), org, target, 403)
    delete(client, org, target, 404, state["outsider"])
    delete(client, org, target, 404, state["admin"], project="sibling-project")
    assert record_list(org, state["reader"]) == expected_before
    _, body = delete(client, state["org"]["id"], target, 204, state["admin"])
    assert not body
    delete(client, org, target, 404, state["admin"])
    if phase == "candidate":
        _, body = delete(login(state["owner"], phase), org, state["candidate_session"], 204)
        assert not body
        delete(client, org, state["candidate_session"], 404, state["admin"])
    assert record_list(org, state["reader"]) == ([state["control"], state["candidate_session"], state["candidate"]]
                                                       if phase == "reference" else [state["control"]])
    print(f"{phase} removed only the authorized alert rule and retained other project rules, issue, event and DSN.")
elif phase == "return":
    assert record_list(org, state["reader"]) == [state["control"]]
    for target in (state["reference"], state["candidate"], state["candidate_session"]):
        delete(client, org, target, 404, state["admin"])
    print("Returning GlitchTip retained scoped deletions from both apps and the original issue, event and DSN.")
