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
settings = {
    "monitorType": "GET", "name": "Disposable immediate recheck",
    "url": "http://127.0.0.1:18082/immediate-recheck", "interval": 86400,
    "expectedStatus": 200, "expectedBody": "Ready from GET",
    "timeout": 2, "confirmationThreshold": 1,
}
mismatch = {**settings, "expectedStatus": 202}


def token(actor, scope):
    credential = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "Immediate recheck fixture",
    })
    return {"Authorization": "Bearer " + credential["token"]}


def collection():
    return f"/api/0/organizations/{state['organization']['slug']}/monitors/"


def path():
    return collection() + str(state["monitor"]["id"]) + "/"


def detail(expected):
    row = client.document(path(), headers=state["read"])
    assert row["id"] == state["monitor"]["id"] and row["created"] == state["monitor"]["created"]
    for name, value in expected.items():
        assert row[name] == value, name
    return row


def history():
    return client.document(path() + "checks/?limit=100", headers=state["read"])


def observe(expected, up, after=None):
    started = time.monotonic()
    latest = None
    while time.monotonic() - started < 12:
        row = detail(expected)
        if row["checks"]:
            latest = row["checks"][0]
            fresh = after is None or latest["startCheck"] != after["startCheck"]
            if fresh and latest["isUp"] is up and row["isUp"] is up and latest["reason"] == (None if up else 2):
                if after is not None:
                    elapsed = (datetime.fromisoformat(latest["startCheck"]) -
                               datetime.fromisoformat(after["startCheck"])).total_seconds()
                    assert 0 < elapsed < expected["interval"], elapsed
                return latest
        time.sleep(0.15)
    raise AssertionError(f"Expected isUp={up} after saving the monitor; latest check was {latest!r}.")


def save_and_observe(expected, up, after):
    started = time.monotonic()
    client.request(path(), method="PUT", payload=expected, headers=state["write"])
    latest = observe(expected, up, after)
    print(f"{phase} monitor {state['monitor']['id']} saved at interval {expected['interval']}s and "
          f"recorded isUp={up} at {latest['startCheck']} within {time.monotonic() - started:.2f}s")
    return latest


if phase == "reference":
    owner = reference_uptime_actor(base, "immediate-recheck@example.test", "owner")
    outsider = reference_uptime_actor(base, "immediate-recheck-other@example.test", "outsider")
    outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other Recheck Organization"})
    state.update(organization=owner.document("/api/0/organizations/", 201, method="POST",
                                             payload={"name": "Immediate Recheck Fixture"}),
                 read=token(owner, "org:read"), write=token(owner, "project:write"),
                 outside=token(outsider, "project:write"))
    state["monitor"] = client.document(collection(), 201, method="POST", payload=settings,
                                       headers=state["write"])
    first = observe(settings, True)
    changed = save_and_observe(mismatch, False, first)
    unchanged = save_and_observe(mismatch, False, changed)
    state["reference"] = [first, changed, unchanged]
    assert all(check in history() for check in state["reference"])
    saved.write_text(json.dumps(state))
elif phase == "candidate":
    detail(mismatch)
    previous = history()
    assert previous == state["reference"][::-1]
    client.request(path(), 403, method="PUT", payload=settings, headers=state["read"])
    client.request(path(), 404, method="PUT", payload=settings, headers=state["outside"])
    time.sleep(2.5)
    detail(mismatch)
    assert history() == previous
    changed = save_and_observe(settings, True, previous[0])
    unchanged = save_and_observe(settings, True, changed)
    state["candidate"] = [changed, unchanged]
    assert history() == (state["reference"] + state["candidate"])[::-1]
    saved.write_text(json.dumps(state))
else:
    detail(settings)
    assert history() == (state["reference"] + state["candidate"])[::-1]
    print(f"Returning GlitchTip read monitor {state['monitor']['id']} and all five checks after immediate rechecks.")
