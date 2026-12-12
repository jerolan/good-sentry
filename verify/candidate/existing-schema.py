"""Exercise one existing database through the public SDK, API and portal."""
import html
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, reference_signup


phase, base, scratch, fixture = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(scratch) / "state.json"
anonymous = Browser(base)
message = "goodsentry reference: synthetic backend exception"
frame = "captureSyntheticException"


def project_path(item, suffix):
    return f"/api/0/projects/{item['org']}/{item['slug']}/{suffix}/"


def seed(name, slug):
    owner, credentials = reference_signup(base, slug + "@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": name})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "triage"})
    project = owner.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST",
                             payload={"name": name, "slug": slug, "platform": "go"})
    item = {"org": org, "slug": slug, "id": project["id"],
            "credentials": credentials, "rule": name + " alert"}
    owner.document(project_path(item, "alerts"), 201, method="POST",
                   payload={"name": item["rule"], "timespanMinutes": 10, "quantity": 100})
    token = owner.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Disposable existing schema smoke",
                                    "scopes": ["event:read", "project:read"]})
    item["headers"] = {"Authorization": "Bearer " + token["token"]}
    item["dsn"] = read_dsn(item)
    item["events"] = []
    return item


def read_dsn(item):
    return anonymous.document(project_path(item, "keys"), headers=item["headers"])[0]["dsn"]["public"]


def capture(item):
    event_id = subprocess.check_output([fixture], text=True, env={
        **os.environ, "SENTRY_DSN": item["dsn"], "SENTRY_ENVIRONMENT": "existing-schema-smoke",
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()
    assert re.fullmatch(r"[0-9a-f]{32}", event_id)
    item["events"].append(event_id)


def inspect_event(item, event_id):
    path = project_path(item, f"events/{event_id}")
    for _ in range(25):
        status, body = anonymous.request(path, (200, 404), headers=item["headers"])
        if status == 200:
            break
        time.sleep(1)
    assert status == 200
    document = json.loads(body)
    assert document["eventID"] == event_id
    assert any(
        exception["value"] == message and any(
            row.get("function", "").split(".")[-1] == frame
            for row in (exception.get("stacktrace") or {}).get("frames", [])
        )
        for entry in document["entries"] if entry["type"] == "exception"
        for exception in entry["data"]["values"]
    )
    print(f"{phase} {item['slug']} event {event_id} contains the exact exception and frame.")


def inspect(item, other, *, portal):
    assert read_dsn(item) == item["dsn"]
    for event_id in item["events"]:
        inspect_event(item, event_id)
        anonymous.request(project_path(other, f"events/{event_id}"), 404, headers=item["headers"])
        anonymous.request(project_path(item, f"events/{event_id}"), 404, headers=other["headers"])
    if portal:
        owner = Browser(base)
        credentials = item["credentials"]
        owner.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
        root = f"/projects/{item['id']}"
        _, page = owner.request(root)
        assert item["dsn"] in html.unescape(page)
        assert f'href="{root}/alerts"' in page
        _, alerts = owner.request(root + "/alerts")
        assert item["rule"] in alerts
        assert other["rule"] not in alerts
        owner.request(f"/projects/{other['id']}/alerts", 404)


if phase == "reference":
    first, second = seed("Startup Primary", "startup-primary"), seed("Startup Control", "startup-control")
elif phase in ("candidate", "restart", "return"):
    first, second = json.loads(state_path.read_text())
else:
    raise ValueError("Unknown smoke phase")

if phase in ("reference", "candidate"):
    for item in (first, second):
        assert read_dsn(item) == item["dsn"]
        capture(item)
    assert len(set(first["events"] + second["events"])) == 2 * len(first["events"])
    state_path.write_text(json.dumps([first, second]))

inspect(first, second, portal=phase in ("candidate", "restart"))
inspect(second, first, portal=phase in ("candidate", "restart"))
