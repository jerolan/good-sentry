"""Exercise heartbeat transitions with a private SMTP receiver and real scheduler ticks."""
from datetime import datetime
from email import policy
from email.parser import Parser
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
saved = Path(scratch) / "catalog.json"
owner = Browser(base)
address = "reference@example.com"
password = (Path(run) / "admin-password").read_text().strip()
name = "Orchard heartbeat"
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
        if name in text:
            assert record["recipient"] == address
            assert base + link in text and endpoint not in text and "When:" in text
            subject = str(msg["Subject"])
            assert name in subject
            status = next(s for s in ("is down", "is back up") if s in subject and s in text)
            results.append(status)
    return sorted(results)


def expect(down, up):
    expected = sorted(["is down"] * down + ["is back up"] * up)
    for _ in range(25):
        found = messages()
        if found == expected:
            return
        time.sleep(.3)
    raise AssertionError(("HeartbeatMail", phase, expected, found))


def ping():
    try:
        assert Browser(base).document(endpoint, method="POST")["is_up"]
    except AssertionError:
        raise AssertionError("HeartbeatMail local check-in failed") from None


if phase == "reference":
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Orchard"})["slug"]
    root = f"/api/0/organizations/{org}/"
    owner.document(root + "teams/", 201, method="POST", payload={"slug": "crew"})
    project = owner.document(f"/api/0/teams/{org}/crew/projects/", 201, method="POST",
                             payload={"name": "Packing", "platform": "go"})
    path = f"/api/0/projects/{org}/{project['slug']}/"
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Heartbeat reader", "scopes": ["project:read", "event:read"]})["token"]
    dsn = owner.document(path + "keys/")[0]["dsn"]["public"]
    assert urlsplit(dsn).hostname == "127.0.0.1"
    event = subprocess.check_output([os.environ["SDK_FIXTURE"]], text=True, env={
        **os.environ, "SENTRY_DSN": dsn, "SENTRY_ENVIRONMENT": "orchard", "GOODSENTRY_FIXTURE_NO_RELEASE": "1",
    }).strip()
    for _ in range(50):
        environments = owner.document(root + "environments/")
        if environments:
            break
        time.sleep(.2)
    assert environments[0]["name"] == "orchard"
    for env in ("orchard", "other"):
        owner.document(path + "alerts/", 201, method="POST", payload={
            "name": "Watch " + env, "uptime": True, "quantity": 100, "timespanMinutes": 10,
            "environments": [env], "alertRecipients": [{"recipientType": "email", "tagsToAdd": []}]})
    monitor = owner.document(root + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": name, "project": str(project["id"]),
        "environmentID": environments[0]["id"], "interval": 9, "confirmationThreshold": 2,
        "url": "", "expectedBody": "", "expectedStatus": None, "timeout": None})
    state = {"token": token, "root": root, "path": path, "dsn": dsn, "event": event, "org": org, "monitor": monitor}
    saved.write_text(json.dumps(state))
else:
    state = json.loads(saved.read_text())
    monitor = state["monitor"]
reader = {"Authorization": "Bearer " + state["token"]}
assert Browser(base).document(state["path"] + "keys/", headers=reader)[0]["dsn"]["public"] == state["dsn"]
event = Browser(base).document(state["path"] + "events/" + state["event"] + "/", headers=reader)
assert event["eventID"] == state["event"] and {"key": "environment", "value": "orchard"} in event["tags"]
detail = state["root"] + "monitors/" + str(monitor["id"]) + "/"
link = "/" + state["org"] + "/uptime-monitors/" + str(monitor["id"])
url = urlsplit(monitor["heartbeatEndpoint"])
assert url.scheme + "://" + url.netloc == base
endpoint = url.path
assert owner.document(detail)["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]
count = {"reference": 0, "candidate": 1, "return": 2}[phase]
ping()
ping()
expect(count, count)
if phase != "return":
    deadline = time.monotonic() + 48
    first = False
    while time.monotonic() < deadline:
        doc = owner.document(detail)
        if doc["isUp"] is False:
            break
        if not doc["checks"][0]["isUp"] and not first:
            assert messages() == sorted(["is down", "is back up"] * count)
            first = True
        time.sleep(.4)
    assert first and doc["isUp"] is False
    print("HeartbeatMail", phase, "down", monitor["id"], state["event"], flush=True)
    expect(count + 1, count)
    confirmed = doc["checks"][0]["startCheck"]
    for _ in range(50):
        latest = owner.document(detail)["checks"][0]
        if latest["startCheck"] != confirmed:
            break
        time.sleep(.4)
    assert latest["startCheck"] != confirmed and not latest["isUp"]
    state[phase + "_down"] = confirmed
    saved.write_text(json.dumps(state))
    expect(count + 1, count)
    if phase == "candidate":
        page = owner.request(link)[1]
        assert name in page and "status-page-state-down" in page and "Down" in page
        assert "Packing" in page and "orchard" in page and endpoint not in page
        Browser(base).request(link, 401)
        owner.request("/not-this-organization/uptime-monitors/" + str(monitor["id"]), 404)
        assert "Notification settings" in page and "/profile/notifications" in page
        owner.request("/profile/notifications")
    ping()
    recovery = owner.document(detail)["checks"][0]["startCheck"]
    ping()
    expect(count + 1, count + 1)
    assert owner.document(detail)["isUp"] is True
    if phase == "candidate":
        page = owner.request(link)[1]
        state["last_recovery"] = recovery
        saved.write_text(json.dumps(state))
        assert name in page and "status-page-state-up" in page and "Up" in page
else:
    checks = owner.document(detail + "checks/?limit=100")
    history = {datetime.fromisoformat(row["startCheck"]): row["isUp"] for row in checks}
    for key in ("reference_down", "candidate_down", "last_recovery"):
        assert history[datetime.fromisoformat(state[key])] == (key == "last_recovery"), key
    expect(2, 2)
print("HeartbeatMail", phase, "verified", len(messages()), flush=True)
