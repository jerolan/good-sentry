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
    owner, owner_login = reference_signup(base, "alert-form-owner@example.com")
    member, member_login = reference_signup(base, "alert-form-member@example.com")
    outsider, outside_login = reference_signup(base, "alert-form-outsider@example.com")
    group, other = setup(owner, "Browser alert form organization"), setup(outsider, "Other browser alert form")
    chosen = project(owner, group, "alert-form-app")
    other_project = project(outsider, other, "alert-form-app")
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
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    assert project_dsn(state["org"], state["project"], state["reader"]) == state["dsn"]


def rules(org, project, headers):
    return anonymous.document(f"/api/0/projects/{org['slug']}/{project['slug']}/alerts/", headers=headers)


if phase == "reference":
    assert rules(state["org"], state["project"], state["reader"]) == []
elif phase == "return":
    assert rules(state["org"], state["project"], state["reader"]) == state["candidate"] + state["reference"]
else:
    assert rules(state["org"], state["project"], state["reader"]) == state["reference"]

assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alert-create-browser.mjs")), phase, base, str(state_path)], check=True)

assert rules(state["other"], state["foreign"], state["other_reader"]) == []
if phase in ("reference", "candidate"):
    listed = rules(state["org"], state["project"], state["reader"])
    uptime, frequency = listed[:2]
    label = {"reference": "Reference", "candidate": "GoodSentry"}[phase]
    assert uptime["name"] == label + " uptime only" and uptime["uptime"] is True
    assert uptime["timespanMinutes"] is None and uptime["quantity"] is None and uptime["alertRecipients"] == []
    assert frequency["name"] == label + " case frequency" and frequency["uptime"] is False
    assert frequency["timespanMinutes"] == 10 and frequency["quantity"] == 3
    assert frequency["environments"] == ["production"] and uptime["environments"] == []
    email, = frequency["alertRecipients"]
    assert email["recipientType"] == "email" and email["url"] == "" and email["tagsToAdd"] == [] and email["config"] == {}
    if phase == "candidate":
        assert listed[2:] == state["reference"]
    else:
        assert len(listed) == 2
    state[phase] = listed[:2]
    state_path.write_text(json.dumps(state))
    print(f"{phase} browser-created rules retained their exact standard email and uptime settings.")
