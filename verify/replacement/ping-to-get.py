from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser
from uptime_actor import reference_uptime_actor


phase, base, state_file = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
state = {} if phase == "reference" else json.loads(saved.read_text())
client = Browser(base)


def token(actor, scope):
    response = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "Ping to GET fixture",
    })
    return {"Authorization": "Bearer " + response["token"]}


def collection():
    return f"/api/0/organizations/{state['org']['slug']}/monitors/"


def path(monitor):
    return collection() + str(monitor["id"]) + "/"


def settings(name):
    return {
        "monitorType": "Ping", "name": name, "url": "http://127.0.0.1:18082/ping-to-get",
        "interval": 86400, "timeout": 2, "confirmationThreshold": 1,
        "expectedStatus": None, "expectedBody": "",
    }


def check_settings(row, original, expected):
    assert row["id"] == original["id"] and row["created"] == original["created"]
    assert row["organizationID"] == int(state["org"]["id"])
    assert row["endpointID"] is None and row["heartbeatEndpoint"] is None
    for field, value in expected.items():
        assert row[field] == value, field


def detail(monitor):
    return client.document(path(monitor), headers=state["read"])


def history(monitor):
    return client.document(path(monitor) + "checks/?limit=100", headers=state["read"])


def observe(monitor, expected, after=None):
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        row = detail(monitor)
        check_settings(row, monitor, expected)
        if row["checks"] and row["isUp"] is True:
            latest = row["checks"][0]
            if latest["isUp"] is True and latest["reason"] is None:
                if after is None or datetime.fromisoformat(latest["startCheck"]) > datetime.fromisoformat(after["startCheck"]):
                    assert isinstance(latest["responseTime"], int)
                    return latest
        time.sleep(0.15)
    raise AssertionError(f"{expected['monitorType']} monitor {monitor['id']} did not record a successful check.")


def create(name):
    options = settings(name)
    monitor = client.document(collection(), 201, method="POST", payload=options, headers=state["write"])
    check_settings(monitor, monitor, options)
    return {"monitor": monitor, "options": options, "checks": [observe(monitor, options)]}


def verify(record):
    check_settings(detail(record["monitor"]), record["monitor"], record["options"])
    assert history(record["monitor"]) == record["checks"][::-1]


def convert(record):
    verify(record)
    monitor = record["monitor"]
    options = {**record["options"], "monitorType": "GET",
               "expectedStatus": 200, "expectedBody": "GET conversion ready"}
    client.request(path(monitor), 403, method="PUT", payload=options, headers=state["read"])
    client.request(path(monitor), 404, method="PUT", payload=options, headers=state["outside"])
    verify(record)
    updated = client.document(path(monitor), method="PUT", payload=options, headers=state["write"])
    check_settings(updated, monitor, options)
    first = record["checks"][0]
    second = observe(monitor, options, after=first)
    converted = {"monitor": monitor, "options": options, "checks": [first, second]}
    verify(converted)
    print(f"{phase} converted monitor {monitor['id']} from Ping to GET; "
          f"retained HEAD check {first['startCheck']} and added GET check {second['startCheck']}.")
    return converted


if phase == "reference":
    owner = reference_uptime_actor(base, "ping-to-get@example.test", "owner")
    outsider = reference_uptime_actor(base, "ping-to-get-other@example.test", "outsider")
    outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other Ping To Get"})
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Ping To Get Fixture"})
    state.update(org=org, read=token(owner, "org:read"), write=token(owner, "project:write"),
                 outside=token(outsider, "project:write"))
    state["reference"] = convert(create("Reference Ping to GET"))
    state["candidate"] = create("Candidate Ping to GET")
    saved.write_text(json.dumps(state))
elif phase == "candidate":
    verify(state["reference"])
    state["candidate"] = convert(state["candidate"])
    saved.write_text(json.dumps(state))
else:
    verify(state["reference"])
    verify(state["candidate"])
    print("Returning GlitchTip read both converted Ping-to-GET monitors and their original and new checks.")
