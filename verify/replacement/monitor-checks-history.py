import json
import re
import sys
import time
from pathlib import Path
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request

from session_check import Browser, reference_signup

assert len(sys.argv) == 4
phase, origin, saved = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
endpoint = urlsplit(origin)
assert endpoint.scheme == "http" and endpoint.hostname == "127.0.0.1" and endpoint.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(origin)
target_url = "http://127.0.0.1:18081/README.txt"
link_pattern = re.compile(r'<([^>]+)>; rel="(previous|next)"; results="(true|false)"')


def credential(browser, scope):
    reply = browser.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "Monitor check history fixture",
    })
    return {"Authorization": "Bearer " + reply["token"]}


def org_root(organization=None):
    return f"/api/0/organizations/{organization or state['org']['slug']}/"


def monitor_path(monitor, organization=None):
    return org_root(organization) + f"monitors/{monitor}/"


def history_path(monitor=None):
    return monitor_path(monitor or state["active"]) + "checks/"


def page(path, authorization=None):
    with client.opener.open(Request(origin + path, headers=authorization or state["reader"]), timeout=8) as reply:
        assert reply.status == 200
        rows = json.load(reply)
        assert all(set(row) == {"isUp", "reason", "responseTime", "startCheck"} for row in rows)
        hits = int(reply.headers["X-Hits"])
        assert int(reply.headers["X-Max-Hits"]) == 1000
        links = {}
        for destination, relation, available in link_pattern.findall(reply.headers["Link"]):
            if available == "true":
                link = urlsplit(destination)
                assert (link.scheme, link.hostname, link.port) == (endpoint.scheme, endpoint.hostname, endpoint.port)
                assert link.path == urlsplit(path).path and parse_qs(link.query).get("cursor")
                links[relation] = link.path + "?" + link.query
            else:
                links[relation] = None
        assert set(links) == {"previous", "next"}
    return rows, hits, links


def read_history_until(predicate):
    deadline = time.monotonic() + 25
    while time.monotonic() < deadline:
        current = page(history_path())[0]
        if predicate(current):
            return current
        time.sleep(0.35)
    raise AssertionError("The disposable reference monitor did not write its expected HTTP checks.")


def filtered_history(route):
    # Saving the longer interval can enqueue one last check. Compare the
    # filters only if the complete history stayed fixed across both requests.
    for _ in range(3):
        before = page(route)[0]
        changed = page(route + "?is_change=true")[0]
        unchanged = page(route + "?is_change=false")[0]
        if before != page(route)[0]:
            continue
        assert changed and unchanged and all(entry not in unchanged for entry in changed)
        assert len(changed) + len(unchanged) == len(before)
        assert sorted(changed + unchanged, key=lambda row: row["startCheck"]) == sorted(
            before, key=lambda row: row["startCheck"]
        )
        return changed, unchanged
    raise AssertionError("Active HTTP history kept changing across filter reads.")


def eligible_reads():
    route = history_path()
    client.request(route, 401)
    client.request(route, 403, headers=state["writer"])
    for path, headers in (
        (route, state["outside"]),
        (monitor_path(state["foreign"]) + "checks/", state["reader"]),
        (monitor_path(999999999) + "checks/", state["reader"]),
        (monitor_path(state["active"], "unlisted-monitor-organization") + "checks/", state["reader"]),
    ):
        assert page(path, headers) == ([], 0, {"previous": None, "next": None})
    client.request(route + "?is_change=invalid", 422, headers=state["reader"])
    assert page(monitor_path(state["active"], state["org"]["id"]) + "checks/?is_change=true")[0] == page(route + "?is_change=true")[0]


def make_heartbeat(owner, organization, name):
    return owner.document(org_root(organization["slug"]) + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": name, "interval": 86400,
        "expectedStatus": None, "expectedBody": "", "timeout": None,
    })


def checkin(monitor=None):
    heartbeat = urlsplit((monitor or state["heartbeat"])["heartbeatEndpoint"])
    assert (heartbeat.scheme, heartbeat.hostname, heartbeat.port) == (endpoint.scheme, endpoint.hostname, endpoint.port)
    try:
        reply = client.document(heartbeat.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat rejected a regular check-in.") from None
    assert reply["is_up"] is True and reply["reason"] is None
    return {"isUp": True, "reason": None, "responseTime": None, "startCheck": reply["start_check"]}


if phase == "reference":
    owner, _ = reference_signup(origin, "checks-history@example.test")
    outsider, _ = reference_signup(origin, "checks-history-other@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Monitor Checks Fixture"})
    other = outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other Checks Fixture"})
    foreign = make_heartbeat(outsider, other, "Other heartbeat")
    state.update({
        "org": org, "reader": credential(owner, "org:read"), "writer": credential(owner, "project:write"),
        "outside": credential(outsider, "org:read"), "heartbeat": make_heartbeat(owner, org, "Original heartbeat"),
        "foreign": foreign["id"],
    })
    foreign_check = checkin(foreign)
    foreign_path = monitor_path(foreign["id"], other["slug"]) + "checks/"
    assert page(foreign_path, state["outside"])[0] == [foreign_check]
    active_settings = {
        "monitorType": "GET", "name": "Disposable active HTTP monitor", "url": target_url,
        "expectedStatus": 200, "expectedBody": "Monitor fixture is ready.",
        "interval": 5, "timeout": 2, "confirmationThreshold": 2,
    }
    active = owner.document(org_root() + "monitors/", 201, method="POST", payload=active_settings)
    state["active"] = active["id"]
    rows = read_history_until(lambda records: len(records) >= 3 and all(entry["isUp"] for entry in records))
    assert all(entry["reason"] is None and entry["responseTime"] >= 0 for entry in rows)
    active_settings["interval"] = 86400
    owner.document(monitor_path(active["id"]), method="PUT", payload=active_settings)
    saved_check = checkin()
    assert page(history_path(state["heartbeat"]["id"]))[0] == [saved_check]
    state["oldHeartbeat"] = saved_check
    eligible_reads()
    route = history_path()
    changed, unchanged = filtered_history(route)
    state["changed"] = changed
    state["common"] = unchanged[-1]
    first, _, first_links = page(route + "?limit=1")
    second, _, second_links = page(first_links["next"])
    assert first != second and page(second_links["previous"])[0] == first
    state["referenceNext"] = first_links["next"]
    state["referenceSecond"] = second
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip listed active HTTP check response times, filtered changes, and paginated its history.")
elif phase == "baseline":
    code, _ = client.request(history_path(), (401, 403, 404, 405), headers=state["reader"])
    print(f"Previous GoodSentry did not serve the dedicated monitor history. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    eligible_reads()
    route = history_path()
    rows = page(route)[0]
    assert all(entry in rows for entry in state["changed"]) and state["common"] in rows
    assert page(route + "?is_change=true")[0] == state["changed"]
    assert state["common"] in page(route + "?is_change=false")[0]
    assert page(state["referenceNext"])[0] == state["referenceSecond"]
    first, _, links = page(route + "?limit=1")
    second, _, backwards = page(links["next"])
    assert second != first and page(backwards["previous"])[0] == first
    state["candidateNext"] = links["next"]
    state["candidateSecond"] = second
    assert page(history_path(state["heartbeat"]["id"]))[0] == [state["oldHeartbeat"]]
    state["newHeartbeat"] = checkin()
    assert page(history_path(state["heartbeat"]["id"]))[0] == [state["newHeartbeat"], state["oldHeartbeat"]]
    state_path.write_text(json.dumps(state))
    print("GoodSentry listed shared active HTTP checks, followed the reference cursor, and recorded a new heartbeat.")
else:
    assert page(state["candidateNext"])[0] == state["candidateSecond"]
    retained = page(history_path() + "?is_change=true")[0]
    assert all(entry in retained for entry in state["changed"])
    assert page(history_path(state["heartbeat"]["id"]))[0] == [state["newHeartbeat"], state["oldHeartbeat"]]
    print("Returning GlitchTip followed the GoodSentry history cursor and listed both heartbeat records.")
