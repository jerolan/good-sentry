from base64 import b64encode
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
anonymous = Browser(base)


def setup(actor, name):
    group = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    actor.document(f"/api/0/organizations/{group['slug']}/teams/", 201, method="POST", payload={"slug": "triage"})
    return group


def project(actor, group, slug):
    return actor.document(f"/api/0/teams/{group['slug']}/triage/projects/", 201, method="POST",
                          payload={"name": slug, "slug": slug, "platform": "go"})


def save_rule(actor, group, selected, rule):
    path = f"/api/0/projects/{group['slug']}/{selected['slug']}/alerts/"
    return actor.document(path, 201, method="POST", payload=rule)


def project_dsn(group, selected, headers):
    path = f"/api/0/projects/{group['slug']}/{selected['slug']}/keys/"
    return anonymous.document(path, headers=headers)[0]["dsn"]["public"]


if phase == "reference":
    owner, owner_login = reference_signup(base, "alert-browser-owner@example.com")
    member, member_login = reference_signup(base, "alert-browser-member@example.com")
    outsider, outside_login = reference_signup(base, "alert-browser-outsider@example.com")
    group, other = setup(owner, "Browser alert organization"), setup(outsider, "Other alert organization")
    chosen = project(owner, group, "shared-alert-app")
    empty = project(owner, group, "empty-alert-app")
    large = project(owner, group, "large-alert-app")
    foreign = project(outsider, other, "shared-alert-app")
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
    save_rule(owner, group, chosen, {"name": "Release events", "timespanMinutes": 10, "quantity": 3,
                                    "environments": ["production"], "alertRecipients": [{"recipientType": "email"}]})
    save_rule(owner, group, chosen, {"name": "Availability watch", "uptime": True})
    save_rule(outsider, other, foreign, {"name": "Independent alert"})
    for number in range(1, 202):
        save_rule(owner, group, large, {"name": f"Additional rule {number:03}"})
    token = owner.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Alert browser local DSN", "scopes": ["project:read"]})
    headers = {"Authorization": "Bearer " + token["token"]}
    state = {"owner": owner_login, "member": member_login, "outsider": outside_login, "project": chosen,
             "empty": empty, "large": large, "foreign": foreign, "org": group, "other": other, "reader": headers,
             "dsn": project_dsn(group, chosen, headers)}
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    assert project_dsn(state["org"], state["project"], state["reader"]) == state["dsn"]

if phase == "candidate":
    disposable = Path(os.environ["GOODSENTRY_TEST_REFERENCE_DIR"])
    assert disposable.parent == Path("/tmp") and disposable.name.startswith("goodsentry-ref.")
    key, = (line.split("=", 1)[1] for line in (disposable / "compose.env").read_text().splitlines()
            if line.startswith("REFERENCE_SECRET_KEY="))
    authorization = b64encode(f"replacement:{key}".encode()).decode()
    headers = {"Authorization": "Basic " + authorization}
    project_path = f"/projects/{state['project']['id']}"
    _, main = anonymous.request(project_path, headers=headers)
    assert f'href="{project_path}/alerts"' in main
    _, alerts = anonymous.request(project_path + "/alerts", headers=headers)
    assert "Release events" in alerts and "Independent alert" not in alerts
    print("The local legacy operator read the same project alert rules.")

assert os.environ.get("PLAYWRIGHT_CORE_PATH")
subprocess.run(["node", str(Path(__file__).with_name("project-alerts-browser.mjs")), phase, base, str(state_path)], check=True)
