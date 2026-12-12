from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser
from uptime_actor import reference_uptime_actor

assert len(sys.argv) == 5
phase, base, saved, mode_file = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
mode_path = Path(mode_file)
client = Browser(base)
target = "http://127.0.0.1:18082/ping"


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "HTTP Ping fixture",
    })
    return {"Authorization": "Bearer " + reply["token"]}


def root():
    return f"/api/0/organizations/{state['org']['slug']}/monitors/"


def path(monitor):
    return root() + f"{monitor['id']}/"


def detail(monitor):
    return client.document(path(monitor), headers=state["read"])


def report_mode(value):
    pending = mode_path.with_name("ping-next")
    pending.write_text(value + "\n")
    pending.replace(mode_path)


def payload(name, **edits):
    return {
        "monitorType": "Ping", "name": name, "url": target, "expectedStatus": None, "expectedBody": "",
        "interval": 5, "timeout": 2, "confirmationThreshold": 2, **edits,
    }


def check_fields(document, settings):
    assert document["id"] > 0 and document["organizationID"] == int(state["org"]["id"])
    assert document["endpointID"] is None and document["heartbeatEndpoint"] is None
    assert document["monitorType"] == "Ping"
    for field in ("name", "url", "expectedStatus", "expectedBody", "interval", "timeout", "confirmationThreshold"):
        assert document[field] == settings[field], field


def history(monitor, extra=""):
    return client.document(path(monitor) + "checks/" + extra, headers=state["read"])


def observe(monitor, predicate):
    until = time.monotonic() + 25
    while time.monotonic() < until:
        current = detail(monitor)
        if predicate(current):
            return current
        time.sleep(0.23)
    raise AssertionError("The disposable Ping worker did not reach the expected state.")


def after(checks, anchor):
    instant = datetime.fromisoformat(anchor)
    return [item for item in checks if datetime.fromisoformat(item["startCheck"]) > instant]


def check_timeout_and_recovery(monitor, settings):
    healthy = observe(monitor, lambda row: row["isUp"] is True and row["checks"])
    check_fields(healthy, settings)
    start = healthy["checks"][0]
    assert start["isUp"] is True and start["reason"] is None and start["responseTime"] is not None
    report_mode("slow")
    first = observe(monitor, lambda row: any(item["reason"] == 1 for item in after(row["checks"], start["startCheck"])))
    failed = [item for item in after(first["checks"], start["startCheck"]) if item["reason"] == 1]
    assert len(failed) == 1 and first["isUp"] is True
    assert failed[0]["isUp"] is False and failed[0]["responseTime"] is None
    down = observe(monitor, lambda row: row["isUp"] is False)
    assert all(item["responseTime"] is None for item in down["checks"][:2])
    assert down["checks"][0]["reason"] == 1 and down["checks"][0] in history(monitor, "?is_change=true")
    report_mode("available")
    recovered = observe(monitor, lambda row: row["isUp"] is True and row["checks"][0]["isUp"] is True)
    assert recovered["checks"][0]["responseTime"] is not None
    assert recovered["checks"][0] in history(monitor, "?is_change=true")

    changed = {**settings, "name": settings["name"] + " edited", "interval": 86400}
    edited = client.document(path(monitor), method="PUT", payload=changed, headers=state["write"])
    check_fields(edited, changed)
    assert edited["id"] == monitor["id"] and edited["created"] == monitor["created"]
    return {"monitor": edited, "settings": changed, "checks": history(monitor)}


if phase == "reference":
    report_mode("available")
    owner = reference_uptime_actor(base, "ping-monitor@example.test", "owner")
    outsider = reference_uptime_actor(base, "ping-monitor-other@example.test", "outsider")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "HTTP Ping Fixture"})
    state.update({"org": org, "read": token(owner, "org:read"), "write": token(owner, "project:write"),
                  "outside": token(outsider, "project:write")})
    option = payload("Pinned default Ping", expectedStatus=200, expectedBody="HEAD response has no body")
    defaulted = {field: value for field, value in option.items() if field != "monitorType"}
    client.request(root(), 403, method="POST", payload=defaulted, headers=state["read"])
    client.request(root(), 404, method="POST", payload=defaulted, headers=state["outside"])
    client.request(root(), 422, method="POST", payload={**defaulted, "url": ""}, headers=state["write"])
    monitor = client.document(root(), 201, method="POST", payload=defaulted, headers=state["write"])
    check_fields(monitor, option)
    state["reference"] = check_timeout_and_recovery(monitor, option)
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip defaulted to HTTP Ping, marked HEAD 503 up, and confirmed and recovered a timeout.")
elif phase == "baseline":
    code, _ = client.request(root(), (401, 403, 404, 405, 422), method="POST",
                             payload=payload("Previous Ping creation"), headers=state["write"])
    print(f"Previous GoodSentry rejected the ordinary HTTP Ping monitor. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    prior = state["reference"]
    check_fields(detail(prior["monitor"]), prior["settings"])
    assert all(check in history(prior["monitor"]) for check in prior["checks"])
    settings = payload("Candidate default Ping")
    defaulted = {field: value for field, value in settings.items() if field != "monitorType"}
    monitor = client.document(root(), 201, method="POST", payload=defaulted, headers=state["write"])
    check_fields(monitor, settings)
    explicit = payload("Candidate explicit Ping", interval=86400)
    other = client.document(root(), 201, method="POST", payload=explicit, headers=state["write"])
    check_fields(other, explicit)
    initial = observe(other, lambda row: row["isUp"] is True and row["checks"])
    state["explicit"] = {"monitor": other, "settings": explicit, "checks": initial["checks"]}
    state["candidate"] = check_timeout_and_recovery(monitor, settings)
    state_path.write_text(json.dumps(state))
    print("GoodSentry created, checked, recovered, and edited HTTP Ping while accepting a reachable HEAD 503.")
else:
    for group in ("reference", "candidate", "explicit"):
        prior = state[group]
        restored = detail(prior["monitor"])
        check_fields(restored, prior["settings"])
        assert restored["id"] == prior["monitor"]["id"] and restored["isUp"] is True
        assert all(check in history(prior["monitor"]) for check in prior["checks"])
    print("Returning GlitchTip read both edited Ping monitors and their timeout and recovery checks.")
