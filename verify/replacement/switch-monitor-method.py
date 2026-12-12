from datetime import datetime
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser
from uptime_actor import reference_uptime_actor


phase, base, state_file = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
state = {} if phase == "reference" else json.loads(saved.read_text())
browser = Browser(base)


def token(actor, scope):
    response = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "HTTP method conversion fixture",
    })
    return {"Authorization": "Bearer " + response["token"]}


def collection():
    return "/api/0/organizations/" + state["org"]["slug"] + "/monitors/"


def monitor_path():
    return collection() + str(state["monitor"]["id"]) + "/"


def settings(method, interval=2):
    return {
        "monitorType": method, "name": "Disposable method conversion",
        "url": "http://127.0.0.1:18082/method-switch", "interval": interval,
        "expectedStatus": 200 if method == "GET" else 202,
        "expectedBody": "Ready from GET" if method == "GET" else "Ready from empty POST",
        "timeout": 2, "confirmationThreshold": 1,
    }


def check_settings(row, expected):
    assert row["id"] == state["monitor"]["id"] and row["created"] == state["monitor"]["created"]
    assert row["organizationID"] == int(state["org"]["id"])
    assert row["endpointID"] is None and row["heartbeatEndpoint"] is None
    for name, value in expected.items():
        assert row[name] == value, name


def detail():
    return browser.document(monitor_path(), headers=state["read"])


def history():
    return browser.document(monitor_path() + "checks/?limit=100", headers=state["read"])


def observe(expected, afterward=None):
    end = time.monotonic() + 22
    successful_state = None
    while time.monotonic() < end:
        row = detail()
        check_settings(row, expected)
        checks = row["checks"]
        if checks:
            latest = checks[0]
            instant = datetime.fromisoformat(latest["startCheck"])
            if afterward is None or instant > datetime.fromisoformat(afterward["startCheck"]):
                if latest["isUp"] is True and latest["reason"] is None:
                    if row["isUp"] is True and isinstance(latest["responseTime"], int):
                        if successful_state is not None:
                            print(f"{phase} monitor status converged after {successful_state}.")
                        return latest
                    # History may be visible before the monitor's summary reflects it.
                    successful_state = (row["isUp"], type(latest["responseTime"]).__name__)
        time.sleep(0.18)
    raise AssertionError(f"The disposable monitor did not check the saved HTTP method. "
                         f"Successful check summary state: {successful_state}.")


def update(options):
    updated = browser.document(monitor_path(), method="PUT", payload=options, headers=state["write"])
    check_settings(updated, options)
    return updated


if phase == "reference":
    owner = reference_uptime_actor(base, "monitor-method@example.test", "owner")
    outsider = reference_uptime_actor(base, "monitor-method-other@example.test", "outsider")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Monitor Method Fixture"})
    outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other Monitor Organization"})
    state.update(org=org, read=token(owner, "org:read"), write=token(owner, "project:write"),
                 outside=token(outsider, "project:write"))
    get = settings("GET", 86400)
    state["monitor"] = browser.document(collection(), 201, method="POST", payload=get, headers=state["write"])
    first = observe(get)
    post = settings("POST", 86400)
    browser.request(monitor_path(), 403, method="PUT", payload=post, headers=state["read"])
    browser.request(monitor_path(), 404, method="PUT", payload=post, headers=state["outside"])
    update(post)
    second = observe(post, afterward=first)
    state["pinned"] = {"settings": post, "checks": [first, second]}
    published = history()
    assert all(check in published for check in state["pinned"]["checks"])
    saved.write_text(json.dumps(state))
    print("Pinned GlitchTip switched GET to POST on the original monitor and retained both successful checks.")
elif phase == "baseline":
    result, _ = browser.request(monitor_path(), 422, method="PUT", payload=settings("GET"), headers=state["write"])
    check_settings(detail(), state["pinned"]["settings"])
    print(f"Previous GoodSentry rejected the ordinary switch from POST to GET. HTTP {result}.")
    sys.exit(3)
elif phase == "candidate":
    check_settings(detail(), state["pinned"]["settings"])
    get = settings("GET")
    browser.request(monitor_path(), 403, method="PUT", payload=get, headers=state["read"])
    browser.request(monitor_path(), 404, method="PUT", payload=get, headers=state["outside"])
    check_settings(detail(), state["pinned"]["settings"])
    previous = history()
    assert all(check in previous for check in state["pinned"]["checks"])
    edited_get = update(get)
    get_check = observe(get, afterward=edited_get["checks"][0])
    post = settings("POST")
    edited_post = update(post)
    post_check = observe(post, afterward=edited_post["checks"][0])
    frozen = settings("POST", 86400)
    update(frozen)
    state["candidate"] = {"settings": frozen, "checks": [get_check, post_check]}
    saved.write_text(json.dumps(state))
    print("GoodSentry switched POST to GET and back, recording both methods on the same monitor.")
else:
    check_settings(detail(), state["candidate"]["settings"])
    all_checks = history()
    for tranche in ("pinned", "candidate"):
        assert all(check in all_checks for check in state[tranche]["checks"])
    print("Returning GlitchTip read the same edited HTTP method and the checks from both applications.")
