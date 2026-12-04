from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser


phase, base, state_file, mode_directory, prior_state_file = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
state = {} if phase == "reference" else json.loads(saved.read_text())
modes = Path(mode_directory)
client = Browser(base)
post_response = {"expectedStatus": 202, "expectedBody": "Empty POST conversion ready"}
cleared_response = {"expectedStatus": None, "expectedBody": ""}
variants = {
    "to-post": {"from": "Ping", "to": "POST", "response": post_response},
    "echoed": {"from": "POST", "to": "Ping", "response": post_response},
    "cleared": {"from": "POST", "to": "Ping", "response": cleared_response},
}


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
            newer = after is None or datetime.fromisoformat(latest["startCheck"]) > datetime.fromisoformat(after["startCheck"])
            if newer and latest["isUp"] is True and latest["reason"] is None:
                assert isinstance(latest["responseTime"], int)
                return latest
        time.sleep(0.15)
    raise AssertionError(f"{expected['monitorType']} monitor {monitor['id']} did not record a successful check.")


def create(side, name, transition):
    kind = transition["from"]
    response = post_response if kind == "POST" else cleared_response
    options = {"monitorType": kind, "name": f"{side} Ping and POST {name}",
               "url": f"http://127.0.0.1:18082/ping-post/{side}/{name}",
               "interval": 86400, "timeout": 2, "confirmationThreshold": 1, **response}
    monitor = client.document(collection(), 201, method="POST", payload=options, headers=state["write"])
    return {"monitor": monitor, "options": options, "checks": [observe(monitor, options)]}


def convert(record, name, transition):
    verify(record)
    monitor = record["monitor"]
    options = {**record["options"], "monitorType": transition["to"], **transition["response"]}
    client.request(path(monitor), 403, method="PUT", payload=options, headers=state["read"])
    client.request(path(monitor), 404, method="PUT", payload=options, headers=state["outside"])
    for field in ("expectedStatus", "expectedBody"):
        missing = {key: value for key, value in options.items() if key != field}
        client.request(path(monitor), 422, method="PUT", payload=missing, headers=state["write"])
    if transition["to"] == "POST":
        client.request(path(monitor), 422, method="PUT",
                       payload={**options, "expectedStatus": None}, headers=state["write"])
    verify(record)
    updated = client.document(path(monitor), method="PUT", payload=options, headers=state["write"])
    check_settings(updated, monitor, options)
    before = record["checks"][0]
    after = observe(monitor, options, after=before)
    converted = {"monitor": monitor, "options": options, "checks": [before, after]}
    verify(converted)
    print(f"{phase} monitor {monitor['id']} accepted {transition['from']} to {transition['to']} "
          f"({name}), retaining check {before['startCheck']} and adding {after['startCheck']}.")
    return converted


if phase == "reference":
    prior = json.loads(Path(prior_state_file).read_text())
    state.update({key: prior[key] for key in ("org", "read", "write", "outside")})
    for side in ("reference", "candidate"):
        (modes / f"ping-post-{side}").write_text("initial\n")
        state[side] = {name: create(side, name, transition) for name, transition in variants.items()}
if phase != "return":
    if phase == "candidate":
        for record in state["reference"].values():
            verify(record)
    (modes / f"ping-post-{phase}").write_text("converted\n")
    for name, transition in variants.items():
        state[phase][name] = convert(state[phase][name], name, transition)
    saved.write_text(json.dumps(state))
else:
    for side in ("reference", "candidate"):
        for record in state[side].values():
            verify(record)
    print("Returning GlitchTip read all six Ping and POST conversions and their original and new checks.")
