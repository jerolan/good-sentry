from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser
from uptime_actor import reference_uptime_actor


phase, base, state_file, mode_file = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
mode_path = Path(mode_file)
state = {} if phase == "reference" else json.loads(saved.read_text())
browser = Browser(base)


def token(actor, permissions):
    response = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [permissions], "label": "HTTP POST fixture",
    })
    return {"Authorization": "Bearer " + response["token"]}


def collection():
    return "/api/0/organizations/" + state["org"]["slug"] + "/monitors/"


def monitor_path(monitor):
    return collection() + str(monitor["id"]) + "/"


def detail(monitor):
    return browser.document(monitor_path(monitor), headers=state["read"])


def history(monitor, query=""):
    return browser.document(monitor_path(monitor) + "checks/" + query, headers=state["read"])


def mode(value):
    next_path = mode_path.with_name("post-next")
    next_path.write_text(value + "\n")
    next_path.replace(mode_path)


def settings(name):
    return {
        "monitorType": "POST", "name": name, "url": "http://127.0.0.1:18082/post-redirect",
        "interval": 5, "timeout": 2, "confirmationThreshold": 2,
        "expectedStatus": 202, "expectedBody": "Ready from empty POST",
    }


def assert_settings(row, expected):
    assert row["id"] > 0 and row["organizationID"] == int(state["org"]["id"])
    assert row["endpointID"] is None and row["heartbeatEndpoint"] is None
    for key, value in expected.items():
        assert row[key] == value, key


def wait_for(monitor, condition):
    end = time.monotonic() + 28
    while time.monotonic() < end:
        current = detail(monitor)
        if condition(current):
            return current
        time.sleep(0.23)
    raise AssertionError("The disposable empty POST worker did not reach the expected state.")


def subsequent(checks, last):
    boundary = datetime.fromisoformat(last["startCheck"])
    return [check for check in checks if datetime.fromisoformat(check["startCheck"]) > boundary]


def observe(monitor, check_settings):
    healthy = wait_for(monitor, lambda row: row["isUp"] is True and row["checks"])
    assert_settings(healthy, check_settings)
    start = healthy["checks"][0]
    assert start["isUp"] is True and isinstance(start["responseTime"], int)
    assert start["reason"] is None

    mode("wrong-status")
    first = wait_for(monitor, lambda row: any(check["reason"] == 2 for check in subsequent(row["checks"], start)))
    first_failures = [check for check in subsequent(first["checks"], start) if check["reason"] == 2]
    assert len(first_failures) == 1 and first["isUp"] is True
    assert first_failures[0]["isUp"] is False and isinstance(first_failures[0]["responseTime"], int)
    down = wait_for(monitor, lambda row: row["isUp"] is False)
    down_check = down["checks"][0]
    assert down_check["reason"] == 2 and down_check in history(monitor, "?is_change=true")

    mode("wrong-body")
    wrong_body = wait_for(monitor, lambda row: any(check["reason"] == 3 for check in subsequent(row["checks"], down_check)))
    mismatch = next(check for check in subsequent(wrong_body["checks"], down_check) if check["reason"] == 3)
    assert wrong_body["isUp"] is False and mismatch["isUp"] is False
    assert isinstance(mismatch["responseTime"], int) and mismatch in history(monitor, "?is_change=false")

    mode("healthy")
    recovered = wait_for(monitor, lambda row: row["isUp"] is True and row["checks"][0]["isUp"] is True)
    assert recovered["checks"][0] in history(monitor, "?is_change=true")
    changed = {**check_settings, "name": check_settings["name"] + " edited", "interval": 86400}
    edited = browser.document(monitor_path(monitor), method="PUT", payload=changed, headers=state["write"])
    assert_settings(edited, changed)
    assert edited["id"] == monitor["id"] and edited["created"] == monitor["created"]
    return {"monitor": edited, "settings": changed, "checks": history(monitor)}


def verify_previous(entry):
    row = detail(entry["monitor"])
    assert_settings(row, entry["settings"])
    assert row["created"] == entry["monitor"]["created"] and row["isUp"] is True
    current_history = history(entry["monitor"])
    assert all(check in current_history for check in entry["checks"])


if phase == "reference":
    mode("healthy")
    owner = reference_uptime_actor(base, "http-post@example.test", "owner")
    stranger = reference_uptime_actor(base, "http-post-other@example.test", "outsider")
    organization = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "HTTP POST Fixture"})
    state.update(org=organization, read=token(owner, "org:read"), write=token(owner, "project:write"),
                 outside=token(stranger, "project:write"))
    expected = settings("Pinned empty POST check")
    browser.request(collection(), 403, method="POST", payload=expected, headers=state["read"])
    browser.request(collection(), 404, method="POST", payload=expected, headers=state["outside"])
    browser.request(collection(), 422, method="POST", payload={**expected, "expectedStatus": None}, headers=state["write"])
    row = browser.document(collection(), 201, method="POST", payload=expected, headers=state["write"])
    assert_settings(row, expected)
    state["reference"] = observe(row, expected)
    saved.write_text(json.dumps(state))
    print("Pinned GlitchTip sent empty HTTP POST, confirmed status and body failures, recovered, and saved an edit.")
elif phase == "baseline":
    actual, _ = browser.request(collection(), (422,), method="POST",
                                payload=settings("Previously unavailable POST check"), headers=state["write"])
    print(f"Previous GoodSentry did not accept the ordinary HTTP POST monitor. HTTP {actual}.")
    sys.exit(3)
elif phase == "candidate":
    verify_previous(state["reference"])
    mode("healthy")
    expected = settings("GoodSentry empty POST check")
    browser.request(collection(), 403, method="POST", payload=expected, headers=state["read"])
    browser.request(collection(), 404, method="POST", payload=expected, headers=state["outside"])
    browser.request(collection(), 422, method="POST", payload={**expected, "expectedStatus": None}, headers=state["write"])
    row = browser.document(collection(), 201, method="POST", payload=expected, headers=state["write"])
    assert_settings(row, expected)
    state["candidate"] = observe(row, expected)
    saved.write_text(json.dumps(state))
    print("GoodSentry sent empty HTTP POST, retained the method through redirect, and persisted checked settings and recovery.")
else:
    verify_previous(state["reference"])
    verify_previous(state["candidate"])
    print("Returning GlitchTip read both edited HTTP POST monitors and their original failure and recovery history.")
