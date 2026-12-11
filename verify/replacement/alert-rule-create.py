import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup


phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(scratch) / "catalog.json"
browser = Browser(base)
project = "ordinary-alert-project"
full_payload = {
    "name": "Deployment errors",
    "timespanMinutes": 10,
    "quantity": 3,
    "uptime": False,
    "environments": [" release ", "", "test", "release"],
    "alertRecipients": [{"recipientType": "email", "tagsToAdd": ["environment"]}],
}
full_fields = {
    "name": "Deployment errors", "timespanMinutes": 10, "quantity": 3,
    "uptime": False, "environments": ["release", "test"],
}


def route(org, suffix="alerts"):
    return f"/api/0/projects/{org}/{project}/{suffix}/"


def organization(actor, name):
    doc = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    slug = doc["slug"]
    actor.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    actor.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST",
                   payload={"name": project, "slug": project, "platform": "go"})
    return doc


def token(actor, scope):
    doc = actor.document("/api/0/api-tokens/", 201, method="POST",
                         payload={"label": "Disposable rule creation", "scopes": [scope]})
    return {"Authorization": "Bearer " + doc["token"]}


def create(actor, path, payload, headers=None):
    return actor.document(path, 201, method="POST", headers=headers, payload=payload)


def dsn(org, headers):
    return browser.document(route(org, "keys"), headers=headers)[0]["dsn"]["public"]


def check_rule(document, fields, email=False):
    assert document["id"] > 0
    assert {key: value for key, value in document.items() if key not in ("id", "alertRecipients")} == fields
    recipients = document["alertRecipients"]
    if email:
        assert len(recipients) == 1 and recipients[0]["id"] > 0
        assert {key: value for key, value in recipients[0].items() if key != "id"} == {
            "recipientType": "email", "url": "", "config": {}, "tagsToAdd": ["environment"],
        }
    else:
        assert recipients == []


def signer(credentials):
    signed = Browser(base)
    if phase in ("baseline", "candidate"):
        signed.request("/login", method="POST",
                       form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        signed.request(SESSION_API, 401)
        signed.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return signed


def check_denials(path, state):
    for headers, status in ((state["reader"], 403), (state["outside"], 404)):
        browser.request(path, status, method="POST", headers=headers, payload={"name": "Denied"})
    member = signer(state["member"])
    member.request(path, 403, method="POST", payload={"name": "Denied for role"})
    organization_path = path.replace(f"/{project}/", "/unknown-project/")
    browser.request(organization_path, 404, method="POST", headers=state["writer"], payload={"name": "Missing"})
    browser.request(path, 422, method="POST", headers=state["writer"],
                    payload={"name": "Too many environments", "environments": ["local"] * 101})


if phase == "reference":
    owner, login = reference_signup(base, "alert-create-owner@example.com")
    outsider, _ = reference_signup(base, "alert-create-outsider@example.com")
    member, credentials = reference_signup(base, "alert-create-member@example.com")
    org = organization(owner, "Rules at project")
    pending = owner.document(f"/api/0/organizations/{org['slug']}/members/", 201, method="POST",
                             payload={"email": credentials["email"], "orgRole": "member", "sendInvite": False})
    link = urlsplit(pending["inviteLink"])
    assert (link.scheme, link.netloc) == (origin.scheme, origin.netloc)
    try:
        joined = member.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The local member could not accept its own invitation") from None
    assert joined["acceptInvite"] and joined["orgUser"]["id"] == pending["id"]
    other = organization(outsider, "Rules elsewhere")
    state = {"org": org, "other": other, "login": login, "member": credentials,
             "writer": token(owner, "project:write"), "admin": token(owner, "project:admin"),
             "reader": token(owner, "project:read"), "outside": token(outsider, "project:write")}
else:
    state = json.loads(state_path.read_text())
    owner = signer(state["login"])

org = state["org"]
if phase == "reference":
    state["dsn"] = dsn(org["slug"], state["reader"])
assert dsn(org["slug"], state["reader"]) == state["dsn"]
path = route(org["slug"])
outside_path = route(state["other"]["slug"])

if phase == "baseline":
    assert len(browser.document(path, headers=state["reader"])) == 2
    status, _ = browser.request(path, (401, 404, 405), method="POST", headers=state["writer"], payload=full_payload)
    print(f"Exact baseline POST returned HTTP {status} for an authorized writer.")
    assert len(browser.document(path, headers=state["reader"])) == 2
elif phase == "reference":
    check_denials(path, state)
    full = create(browser, route(org["id"]), full_payload, state["writer"])
    check_rule(full, full_fields, email=True)
    defaults = create(owner, path, {})
    check_rule(defaults, {"name": "", "timespanMinutes": None, "quantity": None,
                          "uptime": False, "environments": []})
    assert browser.document(path, headers=state["reader"]) == [defaults, full]
    assert browser.document(outside_path, headers=state["outside"]) == []
    state["reference"] = [defaults, full]
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip created standard email rules and defaulted empty fields.")
elif phase == "candidate":
    assert browser.document(path, headers=state["reader"]) == state["reference"]
    check_denials(path, state)
    full = create(browser, route(org["id"]), {**full_payload, "name": "Candidate release"}, state["writer"])
    check_rule(full, {**full_fields, "name": "Candidate release"}, email=True)
    default_fields = {"name": "Candidate monitor", "timespanMinutes": None, "quantity": None,
                      "uptime": True, "environments": []}
    defaults = create(owner, path, {"name": default_fields["name"], "uptime": True,
                                    "timespan_minutes": None, "quantity": None, "alert_recipients": []})
    check_rule(defaults, default_fields)
    admin = create(browser, path, {"name": "Candidate administrator"}, state["admin"])
    check_rule(admin, {"name": "Candidate administrator", "timespanMinutes": None, "quantity": None,
                       "uptime": False, "environments": []})
    state["candidate"] = [admin, defaults, full]
    assert browser.document(path, headers=state["reader"]) == state["candidate"] + state["reference"]
    assert browser.document(outside_path, headers=state["outside"]) == []
    state_path.write_text(json.dumps(state))
    print("GoodSentry read existing rules and created authorized rules with the original URL and DSN.")
elif phase == "return":
    assert browser.document(path, headers=state["reader"]) == state["candidate"] + state["reference"]
    assert browser.document(outside_path, headers=state["outside"]) == []
    print("Returning GlitchTip read the rules and recipients created by GoodSentry with the original URL and DSN.")
