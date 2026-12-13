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
    state = {"owner": owner_login, "member": member_login,
             "org": org, "project": project, "reader": {"Authorization": "Bearer " + reader}}
    if not owner.document(collection(state, "keys")):
        owner.document(collection(state, "keys"), 201, method="POST", payload={"name": "Browser webhook test"})
    state["dsn"] = dsn(state)
    state["email"] = owner.document(collection(state), 201, method="POST", payload={
        "name": "Retained email rule", "alertRecipients": [{"recipientType": "email"}],
    })
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    assert dsn(state) == state["dsn"]
    existing = browser.document(collection(state), headers=state["reader"])
    expected = [state["referenceGroup"], state["reference"], state["email"]]
    if phase == "return":
        expected[:0] = [state["candidateGroup"], state["candidate"]]
    assert existing == expected

assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alert-webhook-create-browser.mjs")),
                phase, base, str(state_path)], check=True)

if phase in ("reference", "candidate"):
    rows = browser.document(collection(state), headers=state["reader"])
    expected = [state["email"]] if phase == "reference" else [state["referenceGroup"], state["reference"], state["email"]]
    group, created, *originals = rows
    assert group["name"] == f"{phase} browser group"
    recipients = group["alertRecipients"]
    ids = [item["id"] for item in recipients]
    assert len(set(ids)) == 3 and min(ids) > 0
    assert [(item["recipientType"], item["url"]) for item in recipients] == [
        ("email", ""), ("webhook", "https://webhook.invalid/incoming"), ("webhook", "https://second.invalid/notify"),
    ]
    state[phase + "Group"] = group
    print(f"{phase} API retained browser rule {group['id']} with recipients {ids}.")
    assert originals == expected
    assert created["name"] == f"{phase} browser webhook rule"
    assert created["quantity"] == 2 and created["timespanMinutes"] == 10
    recipient, = created["alertRecipients"]
    assert recipient["recipientType"] == "webhook"
    assert recipient["url"] == "https://webhook.invalid/incoming"
    assert isinstance(recipient["id"], int)
    state[phase] = created
    state_path.write_text(json.dumps(state))
    print(f"{phase} API read one browser-created generic webhook and its original email control.")
