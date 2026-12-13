import json
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import urlsplit

from session_check import Browser, reference_signup

phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(scratch) / "catalog.json"
browser = Browser(base)


def collection(state, suffix="alerts"):
    org, slug = state["org"]["slug"], state["project"]["slug"]
    return f"/api/0/projects/{org}/{slug}/{suffix}/"


def dsn(state):
    return browser.document(collection(state, "keys"), headers=state["reader"])[0]["dsn"]["public"]


if phase == "reference":
    owner, owner_login = reference_signup(base, "browser-webhook-owner@example.com")
    member, member_login = reference_signup(base, "browser-webhook-member@example.com")
    _, other_login = reference_signup(base, "browser-webhook-outsider@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Browser webhook group"})
    slug = org["slug"]
    owner.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    project = owner.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST", payload={
        "name": "browser-webhook-alert", "slug": "browser-webhook-alert", "platform": "go",
    })
    invite = owner.document(f"/api/0/organizations/{slug}/members/", 201, method="POST", payload={
        "email": member_login["email"], "orgRole": "member", "sendInvite": False, "teamRoles": [{"teamSlug": "triage"}],
    })
    link = urlsplit(invite["inviteLink"])
    assert (link.scheme, link.netloc) == (origin.scheme, origin.netloc)
    try:
        accepted = member.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The local member failed to accept its own invitation") from None
    assert accepted["orgUser"]["id"] == invite["id"] and accepted["acceptInvite"]
    reader = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Browser webhook local DSN", "scopes": ["project:read"],
    })["token"]
    state = {"owner": owner_login, "member": member_login, "outsider": other_login,
             "org": org, "project": project, "reader": {"Authorization": "Bearer " + reader}}
    if not owner.document(collection(state, "keys")):
        owner.document(collection(state, "keys"), 201, method="POST", payload={"name": "Browser webhook test"})
    state["dsn"] = dsn(state)
    recipients = [{"recipientType": "webhook", "url": "http://alert-receiver:8090/accepted"}]
    if os.environ.get("GOODSENTRY_TEST_WEBHOOK_GROUP") == "enabled":
        recipients = [{"recipientType": "webhook", "url": "http://alert-receiver:8090/unavailable"},
                      {"recipientType": "email"}, *recipients]
    state["rule"] = owner.document(collection(state), 201, method="POST", payload={
        "name": "Saved browser webhook", "alertRecipients": recipients,
    })
    assert [item["url"] for item in state["rule"]["alertRecipients"]] == [item.get("url", "") for item in recipients]
    state["email"] = owner.document(collection(state), 201, method="POST", payload={
        "name": "Retained email rule", "alertRecipients": [{"recipientType": "email"}],
    })
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    assert dsn(state) == state["dsn"]
    assert browser.document(collection(state), headers=state["reader"]) == [state["email"], state["rule"]]

assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alert-webhook-browser.mjs")),
                phase, base, str(state_path)], check=True)
