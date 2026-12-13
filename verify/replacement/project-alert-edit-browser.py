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
state_path = Path(scratch) / "catalog.json"
anonymous = Browser(base)


def setup(actor, name):
    group = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    actor.document(f"/api/0/organizations/{group['slug']}/teams/", 201, method="POST", payload={"slug": "triage"})
    return group


def project(actor, group, slug):
    return actor.document(f"/api/0/teams/{group['slug']}/triage/projects/", 201, method="POST",
                          payload={"name": slug, "slug": slug, "platform": "go"})


def project_dsn(group, selected, headers):
    path = f"/api/0/projects/{group['slug']}/{selected['slug']}/keys/"
    return anonymous.document(path, headers=headers)[0]["dsn"]["public"]


if phase == "reference":
    owner, owner_login = reference_signup(base, "alert-edit-browser-owner@example.com")
    member, member_login = reference_signup(base, "alert-edit-browser-member@example.com")
    outsider, outside_login = reference_signup(base, "alert-edit-browser-outsider@example.com")
    group, other = setup(owner, "Browser alert edit organization"), setup(outsider, "Other browser alert edit")
    chosen = project(owner, group, "alert-edit-app")
    other_project = project(outsider, other, "alert-edit-app")
    invite = owner.document(f"/api/0/organizations/{group['slug']}/members/", 201, method="POST",
                            payload={"email": member_login["email"], "orgRole": "member", "sendInvite": False,
                                     "teamRoles": [{"teamSlug": "triage"}]})
    link = urlsplit(invite["inviteLink"])
    assert (link.scheme, link.netloc) == (origin.scheme, origin.netloc)
    try:
        joined = member.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The local member failed to accept its own invitation") from None
    assert joined["orgUser"]["id"] == invite["id"] and joined["acceptInvite"]
    tokens = [
        actor.document("/api/0/api-tokens/", 201, method="POST",
                       payload={"label": "Local browser alert form", "scopes": ["project:read"]})["token"]
        for actor in (owner, outsider)
    ]
    reader, other_reader = ({"Authorization": "Bearer " + value} for value in tokens)
    state = {"owner": owner_login, "member": member_login, "outsider": outside_login, "project": chosen,
             "org": group, "other": other, "foreign": other_project, "reader": reader, "other_reader": other_reader,
             "dsn": project_dsn(group, chosen, reader)}
    target = urlsplit(state["dsn"])
    assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
    fixture = Path("verify/reference/fixture").resolve()
    subprocess.run(["go", "run", "."], cwd=fixture, check=True, stdout=subprocess.DEVNULL,
                   env={**os.environ, "SENTRY_DSN": state["dsn"], "SENTRY_ENVIRONMENT": "production",
                        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1"})
    deadline = time.monotonic() + 20
    environments = f"/api/0/projects/{group['slug']}/{chosen['slug']}/environments/"
    while time.monotonic() < deadline:
        if any(item["name"] == "production" for item in anonymous.document(environments, headers=reader)):
            break
        time.sleep(0.2)
    else:
        raise AssertionError("The production environment from the local Go SDK event did not appear")
    collection = f"/api/0/projects/{group['slug']}/{chosen['slug']}/alerts/"
    state["primary"] = owner.document(collection, 201, method="POST", payload={
        "name": "Stored rule", "timespanMinutes": 10, "quantity": 3,
        "environments": ["production", "retired"],
        "alertRecipients": [{"recipientType": "email", "tagsToAdd": ["environment"]}],
    })
    state["secondary"] = owner.document(collection, 201, method="POST", payload={
        "name": "Stored availability rule", "uptime": True, "quantity": 0, "timespanMinutes": 5,
    })
    for key in ("reference_hook", "candidate_hook"):
        state[key] = owner.document(collection, 201, method="POST", payload={
            "name": f"Existing {key} rule", "timespanMinutes": 10, "quantity": 20,
            "alertRecipients": [{"recipientType": "webhook", "url": f"https://webhook.invalid/{key}",
                                 "tagsToAdd": ["release"]}],
        })
        assert state[key]["alertRecipients"][0]["tagsToAdd"] == ["release"]
    for key in ("reference_group", "candidate_group"):
        state[key] = owner.document(collection, 201, method="POST", payload={
            "name": f"Existing {key}", "timespanMinutes": 10, "quantity": 20,
            "alertRecipients": [
                {"recipientType": "webhook", "url": "https://webhook.invalid/stable", "tagsToAdd": ["release"]},
                {"recipientType": "email", "tagsToAdd": ["environment"]},
                {"recipientType": "webhook", "url": "https://webhook.invalid/old", "tagsToAdd": ["environment"]},
            ],
        })
    state["unsupported"] = owner.document(collection, 201, method="POST", payload={
        "name": "Chat recipients", "timespanMinutes": 10, "quantity": 20,
        "alertRecipients": [{"recipientType": "slack", "url": "https://webhook.invalid/other"},
                            {"recipientType": "email"}],
    })
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    assert project_dsn(state["org"], state["project"], state["reader"]) == state["dsn"]


def rules(org, project, headers):
    return anonymous.document(f"/api/0/projects/{org['slug']}/{project['slug']}/alerts/", headers=headers)


def current_rule(rule_id):
    items = rules(state["org"], state["project"], state["reader"])
    return next(item for item in items if item["id"] == rule_id)


primary, secondary, unsupported = (state[key] for key in ("primary", "secondary", "unsupported"))
if phase in ("baseline", "candidate"):
    assert current_rule(primary["id"]) == state["reference"]
elif phase == "return":
    assert current_rule(primary["id"]) == state["candidate"]
    assert current_rule(secondary["id"]) == state["second_candidate"]
assert current_rule(unsupported["id"]) == unsupported

key = "reference_hook" if phase == "reference" else "candidate_hook"
webhook = state[key]
for hook in (state["reference_hook"], state["candidate_hook"]):
    assert current_rule(hook["id"]) == hook
group_key = "reference_group" if phase == "reference" else "candidate_group"
for label in ("reference_group", "candidate_group"):
    assert current_rule(state[label]["id"]) == state[label]
state["group"] = state[group_key]
state["webhook"] = webhook
state_path.write_text(json.dumps(state))
assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alert-edit-browser.mjs")), phase, base, str(state_path)], check=True)

if phase in ("reference", "candidate"):
    before = state[group_key]
    first, email, old = before["alertRecipients"]
    updated = current_rule(before["id"])
    new = updated["alertRecipients"][-1]
    assert old["id"] != new["id"]
    assert updated == {**before, "alertRecipients": [first, email, {
        **old, "id": new["id"], "url": f"https://webhook.invalid/group-{phase}", "tagsToAdd": [],
    }]}
    print(f"{phase} retained group recipients {first['id']}, {email['id']} and replaced {old['id']} with {new['id']}.")
    state[group_key] = updated
    state_path.write_text(json.dumps(state))
else:
    assert current_rule(state[group_key]["id"]) == state[group_key]
assert rules(state["other"], state["foreign"], state["other_reader"]) == []
assert current_rule(unsupported["id"]) == unsupported
if phase == "reference":
    current = current_rule(primary["id"])
    assert current == {**primary, "name": "Reference edited rule", "quantity": 4}
    assert current_rule(secondary["id"]) == secondary
    state["reference"] = current
    state_path.write_text(json.dumps(state))
elif phase == "candidate":
    current = current_rule(primary["id"])
    assert current == {**primary, "name": "GoodSentry edited rule", "quantity": 6, "uptime": True}
    current_secondary = current_rule(secondary["id"])
    recipients = current_secondary["alertRecipients"]
    assert len(recipients) == 1 and recipients[0]["id"] != primary["alertRecipients"][0]["id"]
    assert current_secondary == {**secondary, "name": "GoodSentry edited availability", "quantity": 1, "alertRecipients": [
        {"id": recipients[0]["id"], "recipientType": "email", "url": "", "config": {}, "tagsToAdd": []}]}
    state["candidate"], state["second_candidate"] = current, current_secondary
    state_path.write_text(json.dumps(state))
    print("GoodSentry kept the existing email ID and tags, and saved an email on the second rule.")

if phase in ("reference", "candidate"):
    updated = current_rule(webhook["id"])
    previous, = webhook["alertRecipients"]
    recipient, = updated["alertRecipients"]
    assert recipient["id"] != previous["id"]
    assert updated == {**webhook, "alertRecipients": [
        {**previous, "id": recipient["id"], "tagsToAdd": [], "url": f"https://webhook.invalid/{phase}"}
    ]}
    state[key] = updated
    state_path.write_text(json.dumps(state))
    print(f"{phase} API verified webhook rule {updated['id']}, recipient {previous['id']} -> {recipient['id']} and reset destination tags.")
else:
    assert current_rule(webhook["id"]) == webhook
for hook in (state["reference_hook"], state["candidate_hook"]):
    assert current_rule(hook["id"]) == hook
