import json
from datetime import datetime
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit
from uuid import UUID, uuid4

from session_check import Browser, reference_signup

assert len(sys.argv) == 4, "Usage: heartbeat-checkin.py PHASE ORIGIN PRIVATE_STATE_PATH"
phase, base, saved = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)


def org_path(org):
    return f"/api/0/organizations/{org['slug']}/"


def make_monitor(owner, org, name):
    return owner.document(org_path(org) + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": name, "interval": 86400,
        "timeout": None, "expectedStatus": None, "expectedBody": "",
    })


def checkin_path(org, monitor):
    target = urlsplit(monitor["heartbeatEndpoint"])
    assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
    endpoint = monitor["endpointID"]
    assert UUID(endpoint).version == 4 and target.path == org_path(org) + "heartbeat_check/" + endpoint + "/"
    assert not target.query and not target.fragment
    return target.path


def post(org, monitor, *, body=False):
    time.sleep(0.02)
    path = checkin_path(org, monitor)
    try:
        reply = client.document(path, method="POST", payload={} if body else None)
    except AssertionError:
        raise AssertionError("An ordinary local heartbeat check-in did not return HTTP 200.") from None
    assert reply.keys() == {"is_up", "reason", "start_check"}
    assert reply["is_up"] is True and reply["reason"] is None
    timestamp = datetime.fromisoformat(reply["start_check"])
    assert timestamp.utcoffset().total_seconds() == 0
    return {"isUp": True, "reason": None, "responseTime": None, "startCheck": reply["start_check"]}


def detail(org, monitor):
    return client.document(org_path(org) + f"monitors/{monitor['id']}/", headers=state["reader"])


def check_history(org, monitor, history):
    current = detail(org, monitor)
    assert current["id"] == monitor["id"] and current["name"] == monitor["name"]
    assert current["endpointID"] == monitor["endpointID"] and current["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]
    assert current["checks"] == list(reversed(history))
    assert current["isUp"] is (True if history else None)
    if history:
        assert datetime.fromisoformat(current["lastChange"]) == datetime.fromisoformat(history[0]["startCheck"])
    else:
        assert current["lastChange"] is None


def verify_unknown(org):
    route = org_path(org) + "heartbeat_check/" + str(uuid4()) + "/"
    client.request(route, 404, method="POST")


def advance(org, key, count):
    monitor = state["monitors"][key]
    checks = state["checks"][key]
    check_history(org, monitor, checks)
    for i in range(count):
        item = post(org, monitor, body=i % 2 == 1)
        if checks:
            assert datetime.fromisoformat(item["startCheck"]) > datetime.fromisoformat(checks[-1]["startCheck"])
        checks.append(item)
        check_history(org, monitor, checks)


if phase == "reference":
    owner, _ = reference_signup(base, "heartbeat-checkin@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Heartbeat Checkin Fixture"})
    assert org["slug"] == "heartbeat-checkin-fixture"
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["org:read"], "label": "Heartbeat check-in fixture reader",
    })["token"]
    state = {
        "org": org, "reader": {"Authorization": "Bearer " + token},
        "monitors": {key: make_monitor(owner, org, f"Fixture heartbeat {key}") for key in ("active", "waiting")},
        "checks": {"active": [], "waiting": []},
    }
    verify_unknown(org)
    advance(org, "active", 2)
    check_history(org, state["monitors"]["waiting"], [])
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip stored the first and repeated heartbeat checks and exposed the same transition time.")
elif phase == "baseline":
    route = checkin_path(state["org"], state["monitors"]["waiting"])
    try:
        code, _ = client.request(route, (401, 404, 405), method="POST")
    except AssertionError:
        raise AssertionError("The previous GoodSentry check-in response did not match the expected red outcome.") from None
    print(f"Previous GoodSentry lacked the ordinary heartbeat check-in route. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    org = state["org"]
    verify_unknown(org)
    advance(org, "active", 2)
    advance(org, "waiting", 2)
    state_path.write_text(json.dumps(state))
    print("GoodSentry wrote checks at the unchanged heartbeat URLs and preserved the first transition times.")
else:
    org = state["org"]
    verify_unknown(org)
    advance(org, "active", 1)
    advance(org, "waiting", 1)
    print("Pinned GlitchTip read the GoodSentry checks and continued both original heartbeat URLs.")
