import json
from datetime import datetime
from pathlib import Path
import re
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from session_check import Browser, reference_signup

assert len(sys.argv) == 4, "Usage: heartbeat-overdue.py PHASE ORIGIN PRIVATE_STATE_PATH"
phase, base, saved = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
interval = 8


def org_path(org):
    return f"/api/0/organizations/{org['slug']}/"


def monitor_detail(monitor=None):
    target = monitor or state["monitor"]
    return client.document(org_path(state["org"]) + f"monitors/{target['id']}/",
                           headers=state["reader"])


def checkin():
    monitor = state["monitor"]
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path == org_path(state["org"]) + "heartbeat_check/" + monitor["endpointID"] + "/"
    assert not endpoint.query and not endpoint.fragment
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat URL rejected a normal check-in.") from None
    assert reply["is_up"] is True and reply["reason"] is None
    return reply["start_check"]


def initial_up(check_time):
    document = monitor_detail()
    assert document["isUp"] is True
    assert document["checks"][0] == {
        "isUp": True, "reason": None, "responseTime": None, "startCheck": check_time,
    }
    assert datetime.fromisoformat(document["lastChange"]) == datetime.fromisoformat(check_time)
    return document


def failures_after(document, check_time):
    return [check for check in document["checks"]
            if datetime.fromisoformat(check["startCheck"]) > datetime.fromisoformat(check_time)]


def find_overdue(check_time, initial_change):
    first = None
    deadline = time.monotonic() + 4 * interval + 10
    while time.monotonic() < deadline:
        document = monitor_detail()
        failures = failures_after(document, check_time)
        for check in failures:
            assert check["isUp"] is False and check["reason"] is None and check["responseTime"] is None
        if len(failures) == 1:
            assert document["isUp"] is True and document["lastChange"] == initial_change
            first = failures[0]
        elif len(failures) >= 2:
            assert first is not None, "The first failed check was not observed before the threshold."
            assert failures[-1] == first and document["isUp"] is False
            assert document["lastChange"] != initial_change
            actual = datetime.fromisoformat(document["lastChange"])
            down = datetime.fromisoformat(failures[-2]["startCheck"])
            assert 0 <= (actual - down).total_seconds() < 0.0011
            return document
        time.sleep(0.22)
    raise AssertionError("The two scheduled overdue checks were not observed.")


def retain(history, monitor=None):
    target = monitor or state["monitor"]
    path = org_path(state["org"]) + f"monitors/{target['id']}/checks/"
    url = base + path + "?limit=100"
    seen = set()
    retained = []
    for _ in range(10):
        assert url not in seen, "History pagination repeated a cursor."
        seen.add(url)
        request = Request(url, headers=state["reader"])
        with client.opener.open(request, timeout=5) as response:
            assert response.status == 200
            checks = json.load(response)
            next_link = re.search(r'<([^>]+)>; rel="next"; results="true"', response.headers.get("Link", ""))
        retained.extend(check for check in checks if check in history)
        if retained == history:
            return
        if not next_link:
            break
        url = next_link.group(1)
        following = urlsplit(url)
        assert (following.scheme, following.netloc, following.path) == (origin.scheme, origin.netloc, path)
    assert retained == history, f"Expected {len(history)} retained checks, found {len(retained)}."


def create_never_checked(name):
    monitor = client.document(org_path(state["org"]) + "monitors/", 201, method="POST",
                              headers=state["writer"], payload={
        "monitorType": "Heartbeat", "name": name, "interval": interval,
        "expectedStatus": None, "expectedBody": "", "timeout": None,
    })
    assert monitor["isUp"] in (None, False) and not any(check["isUp"] for check in monitor["checks"])
    return monitor


def find_first_miss(monitor):
    deadline = time.monotonic() + 2 * interval + 5
    while time.monotonic() < deadline:
        document = monitor_detail(monitor)
        if document["checks"]:
            assert document["isUp"] is False and document["lastChange"]
            assert not any(check["isUp"] for check in document["checks"])
            return document
        time.sleep(0.22)
    raise AssertionError("The never-checked monitor did not record a first miss.")


if phase == "reference":
    owner, _ = reference_signup(base, "overdue-heartbeat@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Heartbeat Overdue Fixture"})
    token = owner.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"scopes": ["org:read"], "label": "Heartbeat overdue fixture reader"})["token"]
    monitor = owner.document(org_path(org) + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": "Overdue heartbeat reference", "interval": interval,
        "expectedStatus": None, "expectedBody": "", "timeout": None, "confirmationThreshold": 2,
    })
    writer = owner.document("/api/0/api-tokens/", 201, method="POST",
                            payload={"scopes": ["project:write"], "label": "Heartbeat overdue fixture creator"})["token"]
    state = {"org": org, "monitor": monitor, "reader": {"Authorization": "Bearer " + token},
             "writer": {"Authorization": "Bearer " + writer}}
    stamp = checkin()
    first = initial_up(stamp)
    cold = create_never_checked("Reference monitor without a check-in")
    state["reference"] = find_overdue(stamp, first["lastChange"])["checks"]
    state["reference_cold"] = {"monitor": cold, "checks": find_first_miss(cold)["checks"]}
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip kept the first missed heartbeat visible and marked it down after the second.")
elif phase == "baseline":
    stamp = checkin()
    first = initial_up(stamp)
    deadline = time.monotonic() + 3 * interval + 3
    while time.monotonic() < deadline:
        document = monitor_detail()
        assert document["isUp"] is True and document["lastChange"] == first["lastChange"]
        assert failures_after(document, stamp) == []
        time.sleep(0.5)
    print("Previous GoodSentry recorded the recovery ping but no scheduled overdue checks.")
    sys.exit(3)
elif phase == "candidate":
    document = monitor_detail()
    retain(state["reference"])
    assert document["isUp"] is False
    stamp = checkin()
    recovered = initial_up(stamp)
    retain(state["reference"])
    retain(state["reference_cold"]["checks"], state["reference_cold"]["monitor"])
    cold = create_never_checked("Candidate monitor without a check-in")
    result = find_overdue(stamp, recovered["lastChange"])
    state["candidate"] = result["checks"]
    state["candidate_cold"] = {"monitor": cold, "checks": find_first_miss(cold)["checks"]}
    state_path.write_text(json.dumps(state))
    print("GoodSentry recovered on the original heartbeat URL and confirmed the next overdue state after two checks.")
    print("GoodSentry recorded a missed check for a monitor that had never checked in.")
else:
    before = monitor_detail()
    retain(state["candidate"])
    assert before["isUp"] is False
    cold = state["candidate_cold"]
    retained_cold = monitor_detail(cold["monitor"])
    assert retained_cold["isUp"] is False
    retain(cold["checks"], cold["monitor"])
    initial_up(checkin())
    retain(state["candidate"])
    print("Returning GlitchTip read all overdue and recovery records and accepted a new recovery on the same URL.")
