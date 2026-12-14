from datetime import datetime, timezone
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser


side, phase, base, state_file, accounts_file = sys.argv[1:]
assert side in ("reference", "candidate", "return")
assert phase in ("initial", "down", "recovered", "edit", "read")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
accounts = json.loads(Path(accounts_file).read_text())
state = {} if side == "reference" and phase == "initial" else json.loads(saved.read_text())
client = Browser(base)
target = "127.0.0.1:18082"
collection = f"/api/0/organizations/{accounts['org']['slug']}/monitors/"


def monitor_path(monitor):
    return collection + str(monitor["id"]) + "/"


def check_settings(row, monitor):
    for field in ("id", "created", "organizationID", "name", "monitorType", "url", "interval",
                  "expectedStatus", "expectedBody", "timeout", "confirmationThreshold",
                  "endpointID", "heartbeatEndpoint"):
        assert row[field] == monitor[field], field


def verify(record):
    monitor = record["monitor"]
    path = monitor_path(monitor)
    check_settings(client.document(path, headers=accounts["read"]), monitor)
    checks = client.document(path + "checks/?is_change=true&limit=100", headers=accounts["read"])
    assert [check for check in reversed(checks) if check in record["checks"]] == record["checks"]
    if record.get("edits"):
        recent = client.document(path + "checks/?limit=100", headers=accounts["read"])
        assert [check for check in reversed(recent) if check in record["edits"]] == record["edits"]


def observe(monitor, up, previous, *, require_change=False):
    expires = time.monotonic() + 20
    while time.monotonic() < expires:
        row = client.document(monitor_path(monitor), headers=accounts["read"])
        check_settings(row, monitor)
        if row["checks"] and row["isUp"] is up:
            checks = row["checks"]
            if require_change:
                checks = client.document(monitor_path(monitor) + "checks/?is_change=true&limit=100",
                                         headers=accounts["read"])
                if not checks:
                    time.sleep(0.18)
                    continue
            check = checks[0]
            newer = previous is None or datetime.fromisoformat(check["startCheck"]) > datetime.fromisoformat(previous["startCheck"])
            if newer and check["isUp"] is up:
                assert check["reason"] == (None if up else 0)
                if up:
                    assert isinstance(check["responseTime"], int)
                else:
                    assert check["responseTime"] is None
                return check
        time.sleep(0.18)
    raise AssertionError(f"Scheduled TCP check on the fixture did not reach isUp={up}.")


def edit_monitor(record):
    monitor = record["monitor"]
    path = monitor_path(monitor)
    fields = ("monitorType", "name", "url", "interval", "timeout", "confirmationThreshold",
              "expectedStatus", "expectedBody")
    edited = {**monitor, "name": monitor["name"] + " edited", "interval": 86400}
    options = {field: edited[field] for field in fields}
    options["url"] = "http://" + target
    client.request(path, 403, method="PUT", headers=accounts["read"], payload=options)
    verify(record)
    edits = []
    for operation in ("changed", "unchanged"):
        before = client.document(path, headers=accounts["read"])["checks"][0]
        requested = datetime.now(timezone.utc)
        started = time.monotonic()
        result = client.document(path, method="PUT", headers=accounts["write"], payload=options)
        check_settings(result, edited)
        if result["checks"] and datetime.fromisoformat(result["checks"][0]["startCheck"]) < requested:
            before = result["checks"][0]
        check = observe(edited, True, before)
        assert datetime.fromisoformat(check["startCheck"]) >= requested
        edits.append(check)
        print(f"{side} TCP Port {operation} save on monitor {monitor['id']}: new check {check['startCheck']} "
              f"within {time.monotonic() - started:.2f}s at interval 86400.")
    record.update(monitor=edited, edits=edits)
    verify(record)


def switch_protocols(record):
    original = record["monitor"]
    path = monitor_path(original)
    tcp = {key: original[key] for key in ("monitorType", "name", "url", "interval", "timeout",
                                          "confirmationThreshold", "expectedStatus", "expectedBody")}
    for kind, route, status, body in (
        ("GET", "/method-switch", 200, "Ready from GET"),
        ("POST", "/method-switch", 202, "Ready from empty POST"),
        ("Ping", "/ping-to-get", None, ""),
    ):
        http = {**tcp, "monitorType": kind, "url": "http://" + target + route,
                "expectedStatus": status, "expectedBody": body}
        for options in (http, tcp):
            client.request(path, 403, method="PUT", headers=accounts["read"], payload=options)
            client.request(path, 404, method="PUT", headers=accounts["outside"], payload=options)
            verify(record)
            before = client.document(path, headers=accounts["read"])["checks"][0]
            requested = datetime.now(timezone.utc)
            updated = client.document(path, method="PUT", payload=options, headers=accounts["write"])
            expected = {**original, **options}
            check_settings(updated, expected)
            check = observe(expected, True, before)
            assert datetime.fromisoformat(check["startCheck"]) >= requested
            record["monitor"] = expected
            record["edits"].append(check)
            verify(record)
    print(side, "active monitor conversions retained six checks", original["id"])


def checkin(record):
    monitor = record["monitor"]
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.netloc) == (origin.scheme, origin.netloc)
    assert endpoint.path == collection.removesuffix("monitors/") + "heartbeat_check/" + monitor["endpointID"] + "/"
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("Converted heartbeat rejected a check-in") from None
    assert reply["is_up"] is True
    check = {"isUp": True, "reason": None, "responseTime": None, "startCheck": reply["start_check"]}
    record["edits"].append(check)
    verify(record)


def switch_heartbeat():
    common = {"name": side + " converted heartbeat", "interval": 86400, "timeout": 2,
              "confirmationThreshold": 1, "expectedBody": "", "expectedStatus": None}
    heartbeat = {**common, "monitorType": "Heartbeat", "url": ""}
    active = [
        {**common, "monitorType": "GET", "url": "http://" + target + "/method-switch",
         "expectedStatus": 200, "expectedBody": "Ready from GET"},
        {**common, "monitorType": "POST", "url": "http://" + target + "/method-switch",
         "expectedStatus": 202, "expectedBody": "Ready from empty POST"},
        {**common, "monitorType": "Ping", "url": "http://" + target + "/ping-to-get"},
        {**common, "monitorType": "TCP Port", "url": target},
    ]
    initial = client.document(collection, 201, method="POST", payload=active[0], headers=accounts["write"])
    assert initial["endpointID"] is None and initial["heartbeatEndpoint"] is None
    path = monitor_path(initial)
    record = {"monitor": initial, "checks": [], "edits": [observe(initial, True, None)]}
    endpoint = None
    for options in [heartbeat, active[0], heartbeat, active[1], heartbeat, active[2], heartbeat, active[3], heartbeat]:
        client.request(path, 403, method="PUT", headers=accounts["read"], payload=options)
        client.request(path, 404, method="PUT", headers=accounts["outside"], payload=options)
        verify(record)
        updated = client.document(path, method="PUT", headers=accounts["write"], payload=options)
        if endpoint is None:
            endpoint = {key: updated[key] for key in ("endpointID", "heartbeatEndpoint")}
            assert all(endpoint.values())
        expected = {**initial, **options, **endpoint}
        check_settings(updated, expected)
        record["monitor"] = expected
        if options == heartbeat:
            checkin(record)
        else:
            record["edits"].append(observe(expected, True, record["edits"][-1]))
            verify(record)
    print(side, "heartbeat conversions verified nine changes and ten checks", initial["id"])
    return record


if side == "return":
    for key in ("reference", "candidate"):
        record = state[key]["heartbeat"]
        verify(record)
        checkin(record)
        assert len(record["edits"]) == 11
    print("return heartbeat conversions verified both original endpoints")
    assert phase == "read"
    verify(state["reference"])
    verify(state["candidate"])
    assert all(len(state[key]["edits"]) == 8 for key in ("reference", "candidate"))
    print("return active monitor conversions retained twelve checks")
    print("Returning GlitchTip read both TCP Port configurations and their original scheduled checks.")
elif phase == "edit":
    edit_monitor(state[side])
    switch_protocols(state[side])
    state[side]["heartbeat"] = switch_heartbeat()
    saved.write_text(json.dumps(state))
else:
    if phase == "initial":
        if side == "candidate":
            verify(state["reference"])
            verify(state["reference"]["heartbeat"])
        settings = {"monitorType": "TCP Port", "name": f"{side} TCP Port fixture",
                    "url": target if side == "reference" else "http://" + target,
                    "interval": 4, "timeout": 2, "confirmationThreshold": 1,
                    "expectedStatus": None, "expectedBody": ""}
        client.request(collection, 403, method="POST", payload=settings, headers=accounts["read"])
        client.request(collection, 404, method="POST", payload=settings, headers=accounts["outside"])
        monitor = client.document(collection, 201, method="POST", payload=settings, headers=accounts["write"])
        assert monitor["endpointID"] is None and monitor["heartbeatEndpoint"] is None
        assert monitor["organizationID"] == int(accounts["org"]["id"])
        for field, value in {**settings, "url": target}.items():
            assert monitor[field] == value, field
        state[side] = {"monitor": monitor, "checks": []}
    record = state[side]
    previous = record["checks"][-1] if record["checks"] else None
    check = observe(record["monitor"], phase != "down", previous, require_change=True)
    record["checks"].append(check)
    verify(record)
    saved.write_text(json.dumps(state))
    print(f"{side} TCP Port {phase}: monitor {record['monitor']['id']}, "
          f"isUp={check['isUp']}, reason={check['reason']}, check={check['startCheck']}.")
