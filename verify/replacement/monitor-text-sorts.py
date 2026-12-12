import base64
import json
from pathlib import Path
import re
import sys
import time
from urllib.parse import parse_qs, urlencode, urlsplit
from urllib.request import Request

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
link_pattern = re.compile(r'<([^>]+)>; rel="(previous|next)"; results="(true|false)"')
sorts = ("name", "-name", "project", "-project", "status", "-status")


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Monitor text sort fixture", "scopes": [scope],
    })
    return {"Authorization": "Bearer " + reply["token"]}


def route():
    return f"/api/0/organizations/{state['org']['slug']}/monitors/"


def request_path(sort, limit=None):
    params = {"sort": sort}
    if limit:
        params["limit"] = limit
    return route() + "?" + urlencode(params)


def page(path):
    with client.opener.open(Request(base + path, headers=state["read"]), timeout=8) as reply:
        rows = json.load(reply)
        assert int(reply.headers["X-Max-Hits"]) == 1000
        hits = int(reply.headers["X-Hits"])
        links = {}
        for target, relation, available in link_pattern.findall(reply.headers["Link"]):
            if available == "true":
                url = urlsplit(target)
                assert (url.scheme, url.hostname, url.port) == (origin.scheme, origin.hostname, origin.port)
                assert url.path == route() and url.query
                links[relation] = url.path + "?" + url.query
            else:
                links[relation] = None
        assert set(links) == {"previous", "next"}
    return rows, hits, links


def create(actor, name, project=None, active=False, credential=None):
    payload = {
        "monitorType": "GET" if active else "Heartbeat", "name": name, "interval": 86400,
        "timeout": 3 if active else None, "expectedStatus": 201 if active else None,
        "expectedBody": "",
    }
    if active:
        payload["url"] = "http://127.0.0.1:18082/redirect"
    if project:
        payload["project"] = str(project["id"])
    return actor.document(route(), 201, method="POST", payload=payload, headers=credential)


def checkin(monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path.startswith(route().removesuffix("monitors/") + "heartbeat_check/")
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat rejected its check-in.") from None
    assert reply["is_up"] is True
    return {"isUp": True, "reason": None, "startCheck": reply["start_check"]}


def sort_key(sort, monitor):
    key = sort.lstrip("-")
    if key == "name":
        value = monitor["name"]
    elif key == "project":
        value = monitor["projectName"] or ""
    else:
        value = "1" if monitor["isUp"] is None else ("2" if monitor["isUp"] else "0")
    return value, monitor["id"]


def check_sorts(monitors):
    links = {}
    for sort in sorts:
        expected = sorted(monitors, key=lambda item: sort_key(sort, item), reverse=sort.startswith("-"))
        expected_ids = [item["id"] for item in expected]
        listing, hits, _ = page(request_path(sort))
        assert [item["id"] for item in listing] == expected_ids and hits == len(expected_ids), (sort, expected_ids, [item["id"] for item in listing])

        current = request_path(sort, 1)
        forward = []
        forward_links = {}
        while current:
            rows, count, next_prev = page(current)
            assert len(rows) == 1 and count == hits, sort
            monitor = rows[0]["id"]
            assert monitor not in forward
            forward.append(monitor)
            forward_links[monitor] = next_prev
            current = next_prev["next"]
        assert forward == expected_ids, sort

        current = forward_links[forward[-1]]["previous"]
        backward = []
        while current:
            rows, count, next_prev = page(current)
            assert len(rows) == 1 and count == hits, sort
            monitor = rows[0]["id"]
            assert monitor not in backward
            backward.append(monitor)
            current = next_prev["previous"]
        assert backward == list(reversed(expected_ids[:-1])), sort
        first_link = forward_links[forward[0]]["next"]
        cursor = parse_qs(urlsplit(first_link).query)["cursor"][0]
        fields = parse_qs(base64.b64decode(cursor).decode())
        label, first_id = sort_key(sort, expected[0])
        assert fields["p"] == [f"{label}|{first_id:019d}"]
        links[sort] = {"url": first_link, "id": forward[1]}
    return links


def check_prior_cursors(cursors):
    for sort, expected in cursors.items():
        rows, _, _ = page(expected["url"])
        assert [record["id"] for record in rows] == [expected["id"]], sort


def current_monitors():
    return client.document(route(), headers=state["read"])


if phase == "reference":
    owner = reference_uptime_actor(base, "monitor-text-orders@example.test", "owner")
    org = owner.document("/api/0/organizations/", 201, method="POST",
                         payload={"name": "Monitor Text Orders Fixture"})
    team = owner.document(f"/api/0/organizations/{org['slug']}/teams/", 201, method="POST", payload={"slug": "uptime"})
    project_path = f"/api/0/teams/{org['slug']}/{team['slug']}/projects/"
    first = owner.document(project_path, 201, method="POST", payload={"name": "Alpha project", "platform": "go"})
    second = owner.document(project_path, 201, method="POST", payload={"name": "Zulu project", "platform": "go"})
    state.update({"org": org, "read": token(owner, "org:read"), "write": token(owner, "project:write")})
    up = create(owner, "Alpha", second)
    create(owner, "Alpha")
    create(owner, "Alphabet", first)
    down = create(owner, "Faulting disposable target", first, active=True)
    checkin(up)
    until = time.monotonic() + 25
    while time.monotonic() < until:
        rows = current_monitors()
        lookup = {row["id"]: row for row in rows}
        if lookup[down["id"]]["isUp"] is False:
            break
        time.sleep(0.3)
    else:
        raise AssertionError("Pinned GlitchTip did not record a down state from the local HTTP fixture.")
    assert lookup[up["id"]]["isUp"] is True
    assert any(item["isUp"] is None and item["projectName"] is None for item in rows)
    state.update({"reference": check_sorts(rows), "older": rows})
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip paginated name, project and status in both sort directions.")
elif phase == "baseline":
    status, _ = client.request(request_path("name"), (400, 401, 403, 404, 422), headers=state["read"])
    print(f"Previous GoodSentry did not support monitor sorting by name. HTTP {status}.")
    sys.exit(3)
elif phase == "candidate":
    rows = current_monitors()
    assert all(item in rows for item in state["older"])
    check_prior_cursors(state["reference"])
    check_sorts(rows)
    new = create(client, "New catalog monitor", credential=state["write"])
    state["new"], state["check"] = new["id"], checkin(new)
    rows = current_monitors()
    assert next(row for row in rows if row["id"] == state["new"])["checks"] == [state["check"]]
    state["candidate"] = check_sorts(rows)
    state_path.write_text(json.dumps(state))
    print("GoodSentry followed GlitchTip text cursors and included a new heartbeat in every sort.")
else:
    rows = current_monitors()
    assert next(row for row in rows if row["id"] == state["new"])["checks"] == [state["check"]]
    check_sorts(rows)
    check_prior_cursors(state["candidate"])
    print("Returning GlitchTip followed all GoodSentry text cursors and read the new heartbeat.")
