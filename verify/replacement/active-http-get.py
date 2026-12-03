from datetime import datetime
import json
from pathlib import Path
import re
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from session_check import Browser, reference_signup


assert len(sys.argv) == 5
phase, base, state_file, mode_file = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(state_file)
mode_path = Path(mode_file)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
interval = 5


def org_path():
    return f"/api/0/organizations/{state['organization']['slug']}/"


def monitor_path():
    return org_path() + f"monitors/{state['monitor']['id']}/"


def current():
    return client.document(monitor_path(), headers=state["reader"])


def check_history(suffix=""):
    collection = monitor_path() + "checks/"
    path = collection + (suffix + "&limit=100" if suffix else "?limit=100")
    rows = []
    for _ in range(10):
        with client.opener.open(Request(base + path, headers=state["reader"]), timeout=8) as reply:
            assert reply.status == 200
            rows.extend(json.load(reply))
            onward = re.search(r'<([^>]+)>; rel="next"; results="true"', reply.headers["Link"])
        if onward is None:
            return rows
        target = urlsplit(onward.group(1))
        assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
        assert target.path == collection and target.query
        path = target.path + "?" + target.query
    raise AssertionError("The disposable uptime history exceeded its expected size.")


def set_result(mode):
    staged = mode_path.with_name("next")
    staged.write_text(mode + "\n")
    staged.replace(mode_path)


def only_after(document, timestamp):
    previous = datetime.fromisoformat(timestamp)
    return [check for check in document["checks"] if datetime.fromisoformat(check["startCheck"]) > previous]


def observe(predicate, timeout=30):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        document = current()
        if predicate(document):
            return document
        time.sleep(0.23)
    raise AssertionError("The expected scheduled GET result did not appear in the shared monitor detail.")


def assert_result(check, up, reason):
    assert check["isUp"] is up and check["reason"] == reason
    assert isinstance(check["responseTime"], int) and check["responseTime"] >= 0


def observe_failed_and_recovered():
    healthy = observe(lambda row: row["isUp"] is True and row["checks"] and row["checks"][0]["isUp"])
    check = healthy["checks"][0]
    assert_result(check, True, None)
    set_result("down")
    original = check["startCheck"]
    first = observe(lambda row: any(entry["reason"] == 2 for entry in only_after(row, original)))
    failures = [entry for entry in only_after(first, original) if entry["reason"] == 2]
    assert len(failures) == 1 and first["isUp"] is True and first["lastChange"] == healthy["lastChange"]
    assert_result(failures[0], False, 2)

    down = observe(lambda row: row["isUp"] is False)
    failures = [entry for entry in only_after(down, original) if entry["reason"] == 2]
    assert len(failures) >= 2
    assert_result(failures[-2], False, 2)
    assert failures[-1] in check_history("?is_change=false")
    assert failures[-2] in check_history("?is_change=true")
    assert down["lastChange"] != healthy["lastChange"]

    set_result("wrong-body")
    wrong_body = observe(lambda row: any(entry["reason"] == 3 for entry in only_after(row, failures[-2]["startCheck"])))
    assert wrong_body["isUp"] is False and wrong_body["lastChange"] == down["lastChange"]
    mismatch = next(entry for entry in only_after(wrong_body, failures[-2]["startCheck"]) if entry["reason"] == 3)
    assert_result(mismatch, False, 3)
    assert mismatch in check_history("?is_change=false")

    set_result("slow")
    timed_out = observe(lambda row: any(entry["reason"] == 1 for entry in only_after(row, mismatch["startCheck"])))
    deadline = next(entry for entry in only_after(timed_out, mismatch["startCheck"]) if entry["reason"] == 1)
    assert deadline["isUp"] is False and deadline["responseTime"] is None
    assert timed_out["isUp"] is False and deadline in check_history("?is_change=false")

    set_result("healthy")
    recovered = observe(lambda row: row["isUp"] is True and any(entry["isUp"] for entry in only_after(row, deadline["startCheck"])))
    recovery = next(entry for entry in only_after(recovered, deadline["startCheck"]) if entry["isUp"])
    assert_result(recovery, True, None)
    assert recovered["lastChange"] != down["lastChange"] and recovery in check_history("?is_change=true")
    return check_history()


if phase == "reference":
    owner, _ = reference_signup(base, "active-get@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST",
                         payload={"name": "Active HTTP Monitor Fixture"})
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["org:read"], "label": "Active GET fixture reader",
    })["token"]
    state.update({"organization": org, "reader": {"Authorization": "Bearer " + token}})
    state["monitor"] = owner.document(org_path() + "monitors/", 201, method="POST", payload={
        "monitorType": "GET", "name": "Disposable expected response monitor", "interval": interval,
        "url": "http://127.0.0.1:18082/redirect", "expectedStatus": 200, "expectedBody": "Disposable service ready",
        "timeout": 2, "confirmationThreshold": 2,
    })
    state["reference"] = observe_failed_and_recovered()
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip recorded active HTTP status, body and timeout failures, confirmed downtime, and recovery.")
elif phase == "baseline":
    original = current()["checks"][0]["startCheck"]
    until = time.monotonic() + (interval * 2 + 2)
    while time.monotonic() < until:
        row = current()
        assert only_after(row, original) == []
        time.sleep(0.45)
    print("Previous GoodSentry displayed the stored monitor without running scheduled HTTP checks.")
    sys.exit(3)
elif phase == "candidate":
    assert all(entry in check_history() for entry in state["reference"])
    state["candidate"] = observe_failed_and_recovered()
    assert all(entry in state["candidate"] for entry in state["reference"])
    state_path.write_text(json.dumps(state))
    print("GoodSentry ran existing HTTP checks, followed the local redirect, confirmed downtime, and recovered.")
else:
    restored = check_history()
    assert all(entry in restored for entry in state["candidate"])
    assert current()["isUp"] is True
    print("Returning GlitchTip read the new HTTP check history and recovered state on the original monitor.")
