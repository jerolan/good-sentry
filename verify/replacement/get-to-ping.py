from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, reference_signup


phase, base, state_file, mode_file = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
state = {} if phase == "reference" else json.loads(saved.read_text())
mode = Path(mode_file)
client = Browser(base)
variants = {"echoed": {"expectedStatus": 200, "expectedBody": "Reference GET body"},
            "cleared": {"expectedStatus": None, "expectedBody": ""}}


def token(actor, scope):
    response = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "GET to Ping fixture",
    })
    return {"Authorization": "Bearer " + response["token"]}


def collection():
    return f"/api/0/organizations/{state['org']['slug']}/monitors/"


def path(monitor):
    return collection() + str(monitor["id"]) + "/"


def detail(monitor):
    return client.document(path(monitor), headers=state["read"])


def history(monitor):
    return client.document(path(monitor) + "checks/?limit=100", headers=state["read"])


def check_settings(row, monitor, expected):
    assert row["id"] == monitor["id"] and row["created"] == monitor["created"]
    assert row["organizationID"] == int(state["org"]["id"])
    assert row["endpointID"] is None and row["heartbeatEndpoint"] is None
    for field, value in expected.items():
        assert row[field] == value, field


def verify(record):
    monitor = record["monitor"]
    check_settings(detail(monitor), monitor, record["options"])
    assert history(monitor) == record["checks"][::-1]


def observe(monitor, expected, after=None):
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        row = detail(monitor)
        check_settings(row, monitor, expected)
        if row["isUp"] is True and row["checks"]:
            latest = row["checks"][0]
            if latest["isUp"] is True and latest["reason"] is None:
                if after is None or datetime.fromisoformat(latest["startCheck"]) > datetime.fromisoformat(after["startCheck"]):
                    assert isinstance(latest["responseTime"], int)
                    return latest
        time.sleep(0.15)
    raise AssertionError(f"{expected['monitorType']} monitor {monitor['id']} did not record a successful check.")


def create(name):
    settings = {"monitorType": "GET", "name": name, "url": "http://127.0.0.1:18082/get-to-ping",
                "interval": 86400, "timeout": 2, "confirmationThreshold": 1, **variants["echoed"]}
    monitor = client.document(collection(), 201, method="POST", payload=settings, headers=state["write"])
    return {"monitor": monitor, "options": settings, "checks": [observe(monitor, settings)]}


def convert(record, variant):
    verify(record)
    monitor = record["monitor"]
    settings = {**record["options"], "monitorType": "Ping", **variants[variant]}
    client.request(path(monitor), 403, method="PUT", payload=settings, headers=state["read"])
    client.request(path(monitor), 404, method="PUT", payload=settings, headers=state["outside"])
    for field in ("expectedStatus", "expectedBody"):
        missing = {key: value for key, value in settings.items() if key != field}
        client.request(path(monitor), 422, method="PUT", payload=missing, headers=state["write"])
    verify(record)
    updated = client.document(path(monitor), method="PUT", payload=settings, headers=state["write"])
    check_settings(updated, monitor, settings)
    first = record["checks"][0]
    second = observe(monitor, settings, after=first)
    converted = {"monitor": monitor, "options": settings, "checks": [first, second]}
    verify(converted)
    print(f"{phase} converted monitor {monitor['id']} from GET to Ping ({variant}); "
          f"retained GET check {first['startCheck']} and added HEAD check {second['startCheck']}.")
    return converted


if phase == "reference":
    mode.write_text("get\n")
    owner, _ = reference_signup(base, "get-to-ping@example.test")
    outsider, _ = reference_signup(base, "get-to-ping-other@example.test")
    outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other GET To Ping"})
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "GET To Ping Fixture"})
    state.update(org=org, read=token(owner, "org:read"), write=token(owner, "project:write"),
                 outside=token(outsider, "project:write"))
    for side in ("reference", "candidate"):
        state[side] = {variant: create(f"{side} {variant} GET to Ping") for variant in variants}
    mode.write_text("head-only\n")
    state["reference"] = {variant: convert(record, variant) for variant, record in state["reference"].items()}
    saved.write_text(json.dumps(state))
elif phase == "candidate":
    for record in state["reference"].values():
        verify(record)
    state["candidate"] = {variant: convert(record, variant) for variant, record in state["candidate"].items()}
    saved.write_text(json.dumps(state))
else:
    for side in ("reference", "candidate"):
        for record in state[side].values():
            verify(record)
    print("Returning GlitchTip read all four GET-to-Ping conversions and both checks on each monitor.")
