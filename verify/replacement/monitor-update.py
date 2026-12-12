import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser
from uptime_actor import reference_uptime_actor

assert len(sys.argv) == 4
phase, base, saved = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
target_url = "http://127.0.0.1:18082/redirect"


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Monitor update fixture", "scopes": [scope],
    })
    return {"Authorization": "Bearer " + reply["token"]}


def actor_org(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    team = actor.document(f"/api/0/organizations/{org['slug']}/teams/", 201, method="POST", payload={"slug": "uptime"})
    project = actor.document(f"/api/0/teams/{org['slug']}/{team['slug']}/projects/", 201, method="POST",
                             payload={"name": f"{name} project", "platform": "go"})
    return org, project


def route(organization=None):
    return f"/api/0/organizations/{(organization or state['org'])['slug']}/monitors/"


def detail(monitor):
    return client.document(route() + f"{monitor['id']}/", headers=state["read"])


def payload(kind, title, **options):
    result = {
        "monitorType": kind, "name": title, "interval": 86400, "timeout": None,
        "expectedStatus": 200 if kind == "GET" else None,
        "expectedBody": "Disposable service ready" if kind == "GET" else "",
    }
    result["url"] = target_url if kind == "GET" else ""
    return {**result, **options}


def checkin(monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path.startswith(route().removesuffix("monitors/") + "heartbeat_check/")
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat URL rejected a regular check-in.") from None
    assert reply["is_up"] is True
    return {"isUp": True, "reason": None, "responseTime": None, "startCheck": reply["start_check"]}


def observe_state(monitor, up):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        record = detail(monitor)
        if record["isUp"] is up and record["checks"]:
            return record
        time.sleep(0.35)
    raise AssertionError("The expected state did not appear for the edited monitor.")


def same_identity(before, event):
    for field in ("id", "organizationID", "monitorType", "created", "endpointID", "heartbeatEndpoint"):
        assert event[field] == before[field], field


def verify_update(monitor, new, *, alias=False):
    fields = {"monitorType": "monitor_type", "expectedStatus": "expected_status",
              "expectedBody": "expected_body", "confirmationThreshold": "confirmation_threshold"}
    supplied = {fields.get(field, field): value for field, value in new.items()} if alias else new
    edited = client.document(route() + f"{monitor['id']}/", method="PUT", payload=supplied, headers=state["write"])
    same_identity(monitor, edited)
    for field in ("name", "interval", "timeout", "expectedStatus", "expectedBody"):
        assert edited[field] == new[field], field
    assert edited["confirmationThreshold"] == new.get("confirmationThreshold", 1)
    assert edited["url"] == new.get("url", "")
    assert edited["environmentID"] is None
    assert edited["projectID"] is None and edited["projectName"] is None
    assert edited["checks"] and all(set(item) == {"isUp", "reason", "startCheck"} for item in edited["checks"])
    assert all({name: value for name, value in previous.items() if name != "responseTime"} in edited["checks"]
               for previous in monitor["checks"])
    return edited


def deny_updates(monitor):
    target = route() + f"{monitor['id']}/"
    options = payload(monitor["monitorType"], "Forbidden fixture edit")
    client.request(target, 403, method="PUT", payload=options, headers=state["read"])
    client.request(target, 404, method="PUT", payload=options, headers=state["outside"])
    client.request(route() + f"{state['foreignMonitor']}/", 404, method="PUT", payload=options, headers=state["write"])
    if monitor["monitorType"] == "GET":
        client.request(target, 422, method="PUT", payload={**options, "url": ""},
                       headers=state["write"])
    current = detail(monitor)
    assert current["name"] == monitor["name"] and current["url"] == monitor["url"]


def edit_get(target, name):
    edited = verify_update(target, payload("GET", name, interval=5, expectedStatus=201,
                                           project=str(state["foreignProject"]["id"])), alias=True)
    down = observe_state(edited, False)
    same_identity(target, down)
    assert down["checks"][0]["reason"] == 2 and not down["checks"][0]["isUp"]
    assert any(old in down["checks"] for old in target["checks"])
    verify_update(target, payload("GET", name, expectedStatus=201,
                                  project=str(state["foreignProject"]["id"])))
    after = detail(target)
    assert after["expectedStatus"] == 201 and after["interval"] == 86400 and after["isUp"] is False
    return after


def edit_heartbeat(target, name):
    before = detail(target)
    edited = verify_update(target, payload("Heartbeat", name, interval=43200, timeout=15), alias=True)
    assert edited["isUp"] is True and edited["lastChange"] == before["lastChange"]
    new = checkin(edited)
    final = detail(edited)
    same_identity(before, final)
    assert final["checks"][0] == new and all(old in final["checks"] for old in before["checks"])
    return final


if phase == "reference":
    owner = reference_uptime_actor(base, "monitor-updates@example.test", "owner")
    outsider = reference_uptime_actor(base, "monitor-updates-other@example.test", "outsider")
    org, own = actor_org(owner, "Monitor Updates Fixture")
    foreign, foreign_project = actor_org(outsider, "Monitor Updates Other Fixture")
    foreign_monitor = outsider.document(route(foreign), 201, method="POST",
                                         payload=payload("Heartbeat", "Other heartbeat"))
    state.update({
        "org": org, "read": token(owner, "org:read"), "write": token(owner, "project:write"),
        "outside": token(outsider, "project:write"), "foreignMonitor": foreign_monitor["id"],
        "foreignProject": foreign_project,
    })
    start = {}
    for prefix in ("reference", "candidate"):
        heartbeat = owner.document(route(), 201, method="POST", payload=payload(
            "Heartbeat", prefix + " old heartbeat", project=str(own["id"]), confirmationThreshold=3,
        ))
        active = owner.document(route(), 201, method="POST", payload=payload(
            "GET", prefix + " old active monitor", project=str(own["id"]), confirmationThreshold=3,
        ))
        checkin(heartbeat)
        start[prefix] = {"heartbeat": detail(heartbeat), "active": observe_state(active, True)}
    state["start"] = start
    for monitor in start["reference"].values():
        deny_updates(monitor)
    state["reference"] = {
        "heartbeat": edit_heartbeat(start["reference"]["heartbeat"], "Reference changed heartbeat"),
        "active": edit_get(start["reference"]["active"], "Reference changed HTTP monitor"),
    }
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip updated existing heartbeat and GET settings while retaining identity and check history.")
elif phase == "baseline":
    monitor = state["start"]["candidate"]["heartbeat"]
    status, _ = client.request(route() + f"{monitor['id']}/", (401, 403, 404, 405),
                               method="PUT", payload=payload("Heartbeat", "Baseline scoped edit"),
                               headers=state["write"])
    print(f"Previous GoodSentry did not serve the existing monitor settings PUT. HTTP {status}.")
    sys.exit(3)
elif phase == "candidate":
    for record in state["reference"].values():
        current = detail(record)
        same_identity(record, current)
        assert current["name"] == record["name"] and all(old in current["checks"] for old in record["checks"])
    cold = state["start"]["candidate"]
    for monitor in cold.values():
        deny_updates(monitor)
    state["candidate"] = {
        "heartbeat": edit_heartbeat(cold["heartbeat"], "Candidate changed heartbeat"),
        "active": edit_get(cold["active"], "Candidate changed HTTP monitor"),
    }
    state_path.write_text(json.dumps(state))
    print("GoodSentry applied checked monitor settings and preserved the original heartbeat URL and history.")
else:
    for record in state["candidate"].values():
        current = detail(record)
        same_identity(record, current)
        assert current["name"] == record["name"] and all(old in current["checks"] for old in record["checks"])
    heartbeat = state["candidate"]["heartbeat"]
    check = checkin(heartbeat)
    assert detail(heartbeat)["checks"][0] == check
    print("Returning GlitchTip read both edited monitors and continued the original heartbeat URL.")
