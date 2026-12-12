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
assert (origin.scheme, origin.hostname) == ("http", "127.0.0.1") and origin.port
state_path = Path(scratch) / "catalog.json"
client = Browser(base)
slug = "browser-alert-removal-project"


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


if phase == "reference":
    owner, owner_login = reference_signup(base, "browser-alert-removal-owner@example.com")
    member, member_login = reference_signup(base, "browser-alert-removal-member@example.com")
    outsider, outside_login = reference_signup(base, "browser-alert-removal-outsider@example.com")
    org = setup(owner, "Browser Alert Removal")
    other = setup(outsider, "Other Browser Alert Removal")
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
    command = ["go", "run", "."]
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
    state = {"org": org, "other": other, "owner": owner_login, "member": member_login, "outside_login": outside_login,
             "reader": reader, "outsider": bearer(outsider, "project:read"),
             "events": events, "dsn": original_dsn, "event": event, "issue": int(current[0]["id"]),
             "reference": named_rule(owner, org["slug"], "Reference removal fixture"),
             "candidate": named_rule(owner, org["slug"], ""),
             "control": named_rule(owner, org["slug"], "Retained rule"),
             "sibling": named_rule(owner, org["slug"], "Sibling alert", "sibling-project"),
             "foreign": named_rule(outsider, other["slug"], "Foreign alert")}
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
org = state["org"]["slug"]
assert dsn(org, state["reader"]) == state["dsn"]
assert [int(issue["id"]) for issue in client.document(route(org, "issues"), headers=state["events"])] == [state["issue"]]
event = client.document(route(org, "events/" + state["event"]), headers=state["events"])
assert event["eventID"] == state["event"]
assert record_list(org, state["reader"], "sibling-project") == [state["sibling"]]
assert record_list(state["other"]["slug"], state["outsider"]) == [state["foreign"]]

if phase == "reference":
    expected = [state["control"], state["candidate"], state["reference"]]
elif phase in ("baseline", "candidate"):
    expected = [state["control"], state["candidate"]]
else:
    expected = [state["control"]]
assert record_list(org, state["reader"]) == expected

assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alert-delete-browser.mjs")), phase, base, str(state_path)], check=True)

if phase in ("reference", "candidate"):
    expected.pop()
assert record_list(org, state["reader"]) == expected
assert record_list(org, state["reader"], "sibling-project") == [state["sibling"]]
assert record_list(state["other"]["slug"], state["outsider"]) == [state["foreign"]]
assert dsn(org, state["reader"]) == state["dsn"]
event = client.document(route(org, "events/" + state["event"]), headers=state["events"])
assert event["eventID"] == state["event"]
