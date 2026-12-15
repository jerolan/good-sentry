"""Read actual deliveries only from the disposable Compose SMTP receiver."""
from email import policy
from email.parser import Parser
import html
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, SESSION_API

phase, base, scratch, run, smtp = sys.argv[1:]
assert urlsplit(base).hostname == "127.0.0.1"
state_file = Path(scratch) / "catalog.json"
owner = Browser(base)
address = "reference@example.com"
password = (Path(run) / "admin-password").read_text().strip()
if phase == "candidate":
    owner.request("/login", method="POST", form={"identity": address, "password": password})
else:
    owner.request(SESSION_API, 401)
    owner.request("/_allauth/browser/v1/auth/login", method="POST", payload={"email": address, "password": password})


def messages():
    raw = subprocess.check_output(["docker", "exec", smtp, "python3", "-c",
        'import pathlib; print(*(p.read_text() for p in pathlib.Path("/tmp/goodsentry-fixture-mail").glob("*.json")), sep=chr(10))'],
        text=True, timeout=10)
    results = []
    for line in raw.splitlines():
        if not line:
            continue
        record = json.loads(line)
        msg = Parser(policy=policy.default).parsestr(record["message"])
        text = msg.get_body(preferencelist=("plain",)).get_content()
        if "/issues/" in text:
            assert record["recipient"] == address
            results.append((str(msg["Subject"]), text))
    return results


def read(project, event):
    for _ in range(40):
        status, body = Browser(base).request(project["path"] + "events/" + event + "/", (200, 404), headers=reader)
        if status == 200:
            data = json.loads(body)
            assert data["eventID"] == event
            issue = str(data["groupID"])
            title = Browser(base).document("/api/0/issues/" + issue + "/", headers=reader)["title"]
            return {"id": issue, "title": title, "event": event}
        time.sleep(1)
    raise AssertionError("MailAlert missing event")


def emit(project, variant):
    event = subprocess.check_output([os.environ["SDK_FIXTURE"]], text=True, env={
        **os.environ, "SENTRY_DSN": project["dsn"], "SENTRY_ENVIRONMENT": "orchard",
        "GOODSENTRY_FIXTURE_VARIANT": variant, "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()
    return read(project, event)


prefs = "/api/0/users/me/notifications/"
if phase == "reference":
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Mail testing"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "crew"})
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "mail receipt", "scopes": ["event:read", "project:read"]})["token"]
    state = {"org": org, "token": token, "projects": [], "expected": []}
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "other"})
    for slug in ("subscribed", "muted", "unrelated"):
        team = "other" if slug == "unrelated" else "crew"
        app = owner.document(f"/api/0/teams/{org}/{team}/projects/", 201, method="POST",
                             payload={"name": slug, "slug": slug, "platform": "go"})
        path = f"/api/0/projects/{org}/{slug}/"
        dsn = owner.document(path + "keys/")[0]["dsn"]["public"]
        rule = owner.document(path + "alerts/", 201, method="POST", payload={
            "name": "Mail on errors", "quantity": 1, "timespanMinutes": 10, "environments": ["orchard"],
            "alertRecipients": [{"recipientType": "email", "tagsToAdd": ["environment"]}]})
        state["projects"].append({"id": str(app["id"]), "slug": slug, "path": path, "dsn": dsn, "rule": rule})
    owner.document(f"/api/0/organizations/{org}/members/me/teams/other/", method="DELETE")
    assert owner.document(f"/api/0/teams/{org}/other/members/") == [], "MailAlert team still has members"
else:
    state = json.loads(state_file.read_text())
reader = {"Authorization": "Bearer " + state["token"]}
active, muted, unrelated = state["projects"]
for project in state["projects"]:
    assert Browser(base).document(project["path"] + "keys/", headers=reader)[0]["dsn"]["public"] == project["dsn"]
    assert project["rule"] in Browser(base).document(project["path"] + "alerts/", headers=reader)
for record in state["expected"]:
    assert read(active, record["event"]) == record
if phase != "return":
    if phase == "reference":
        owner.request(prefs + "alerts/", 204, method="PUT", payload={muted["id"]: 0})
        variant = ""
    else:
        owner.request(prefs, method="PUT", payload={"subscribeByDefault": False})
        owner.request(prefs + "alerts/", 204, method="PUT", payload={active["id"]: 1})
        owner.request(prefs + "alerts/", 204, method="PUT", payload={muted["id"]: -1})
        variant = "search"
    owner.request(prefs + "alerts/", 204, method="PUT", payload={unrelated["id"]: 1})
    assert owner.document(prefs + "alerts/")[unrelated["id"]] == 1
    emit(unrelated, variant)
    emit(muted, variant)
    record = emit(active, variant)
    state["expected"].append(record)
    print("MailAlert", phase, "ingested", record["event"], record["id"], flush=True)
    for _ in range(60):
        if len(messages()) >= len(state["expected"]):
            break
        time.sleep(2)
else:
    assert emit(active, "search")["id"] == state["expected"][-1]["id"]
    time.sleep(65)
received = messages()
print("MailAlert", phase, "received", len(received), flush=True)
assert len(received) == len(state["expected"]), "MailAlert delivery count"
for record in state["expected"]:
    link = f"{base}/{state['org']}/issues/{record['id']}"
    matching = [(s, t) for s, t in received if link in t]
    assert len(matching) == 1, "MailAlert issue URL"
    subject, text = matching[0]
    assert active["slug"] in subject and record["title"] in subject, "MailAlert subject"
    assert record["title"] in text and active["slug"] in text, "MailAlert body"
    if phase == "candidate":
        page = html.unescape(owner.request(urlsplit(link).path)[1])
        assert "<h1>" + record["title"] + "</h1>" in page
state_file.write_text(json.dumps(state))
print("MailAlert", phase, "verified", len(received), flush=True)
