import json
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from session_check import Browser
from uptime_actor import reference_uptime_actor

assert len(sys.argv) in (4, 5)
phase, base, saved = sys.argv[1:4]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
database = sys.argv[4] if len(sys.argv) == 5 else ""
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
link_pattern = re.compile(r'<([^>]+)>; rel="(previous|next)"; results="(true|false)"')


def token(actor, scope):
    body = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "Monitor catalog fixture",
    })
    return {"Authorization": "Bearer " + body["token"]}


def path(organization=None):
    return f"/api/0/organizations/{organization or state['org']['slug']}/monitors/"


def page(route, authorization=None):
    with client.opener.open(Request(base + route, headers=authorization or state["read"]), timeout=8) as reply:
        rows = json.load(reply)
        hits = int(reply.headers["X-Hits"])
        assert int(reply.headers["X-Max-Hits"]) == 1000
        links = {}
        for target, direction, exists in link_pattern.findall(reply.headers["Link"]):
            if exists == "true":
                url = urlsplit(target)
                assert (url.scheme, url.hostname, url.port) == (origin.scheme, origin.hostname, origin.port)
                assert url.path == urlsplit(route).path and url.query
                links[direction] = url.path + "?" + url.query
            else:
                links[direction] = None
        assert set(links) == {"previous", "next"}
    return rows, hits, links


def create(actor, name, credential=None, active=False):
    info = {
        "monitorType": "GET" if active else "Heartbeat",
        "name": name, "interval": 86400, "timeout": None,
        "expectedStatus": 200 if active else None,
        "expectedBody": "Disposable service ready" if active else "",
    }
    if active:
        info["url"] = "http://127.0.0.1:18082/redirect"
    return actor.document(path(), 201, method="POST", payload=info, headers=credential)


def checkin(monitor):
    target = urlsplit(monitor["heartbeatEndpoint"])
    assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
    assert target.path.startswith(path().removesuffix("monitors/") + "heartbeat_check/")
    time.sleep(0.014)
    try:
        reply = client.document(target.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat rejected a normal check-in.") from None
    assert reply["is_up"] is True
    return {"isUp": True, "reason": None, "startCheck": reply["start_check"]}


def align_older_dates(monitors):
    # Set the two equal historical creation times only on the disposable
    # reference database. The catalog, cursor and later changes use HTTP.
    assert re.fullmatch(r"[a-f0-9]{64}", database), "Use the disposable reference database"
    ids = [record["id"] for record in monitors]
    assert all(isinstance(monitor_id, int) and monitor_id > 0 for monitor_id in ids)
    stamps = " ".join(f"WHEN {monitor_id} THEN {age}" for monitor_id, age in zip(ids, (4, 2, 2, 1)))
    selected = ",".join(str(monitor_id) for monitor_id in ids)
    query = ("UPDATE uptime_monitor SET created = statement_timestamp() "
             f"- make_interval(hours => CASE id {stamps} END) WHERE id IN ({selected})")
    subprocess.run(["docker", "exec", database, "psql", "-Xq", "-U", "postgres", "-d", "postgres",
                    "-v", "ON_ERROR_STOP=1", "-c", query], check=True, capture_output=True, timeout=5)


def verify_scope():
    client.request(path(), 401)
    client.request(path(), 403, headers=state["write"])
    for route, credential in ((path(), state["outside"]), (path("missing-monitor-catalog"), state["read"])):
        assert page(route, credential) == ([], 0, {"previous": None, "next": None})
    client.request(path() + "?sort=invalid", 422, headers=state["read"])


def ids(rows):
    return [row["id"] for row in rows]


def verify_orders(new=None):
    oldest, checked, quiet, active = [monitor["id"] for monitor in state["monitors"]]
    descending = ([new] if new is not None else []) + [active, checked, quiet, oldest]
    ascending = [oldest, checked, quiet, active] + ([new] if new is not None else [])
    default, hits, _ = page(path())
    assert ids(default) == descending and hits == len(descending)
    assert page(path(state["org"]["id"]) + "?sort=-created")[0] == default
    assert ids(page(path() + "?sort=created")[0]) == ascending
    results = {row["id"]: row for row in default}
    for monitor in state["monitors"]:
        row = results[monitor["id"]]
        for key in ("monitorType", "name", "heartbeatEndpoint", "endpointID"):
            assert row[key] == monitor[key]
    assert results[checked]["checks"] == state["checked"]
    assert results[quiet]["checks"] == []
    assert results[active]["checks"] and results[active]["checks"][0]["isUp"] is True
    for row in default:
        assert all(set(check) == {"isUp", "reason", "startCheck"} for check in row["checks"])
    assert results[checked]["created"] == results[quiet]["created"]
    return results


def walk(expected, sort=None):
    route = path() + "?limit=1" + ("&sort=" + sort if sort else "")
    forward = []
    links_by_monitor = {}
    while route:
        listed, hits, links = page(route)
        assert hits == len(expected) and len(listed) == 1
        monitor = listed[0]["id"]
        assert monitor not in forward, "The forward monitor cursor repeated a row"
        forward.append(monitor)
        links_by_monitor[monitor] = links
        route = links["next"]
    assert forward == expected

    route = links_by_monitor[forward[-1]]["previous"]
    backward = []
    while route:
        listed, hits, links = page(route)
        assert hits == len(expected) and len(listed) == 1
        monitor = listed[0]["id"]
        assert monitor not in backward, "The backward monitor cursor repeated a row"
        backward.append(monitor)
        route = links["previous"]
    assert backward == list(reversed(expected[:-1])), (sort, backward)
    return links_by_monitor


if phase == "reference":
    owner = reference_uptime_actor(base, "monitor-catalog@example.test", "owner")
    outside = reference_uptime_actor(base, "monitor-catalog-outside@example.test", "outsider")
    org = owner.document("/api/0/organizations/", 201, method="POST",
                         payload={"name": "Monitor Catalog Fixture"})
    state.update({"org": org, "read": token(owner, "org:read"), "write": token(owner, "project:write"),
                  "outside": token(outside, "org:read")})
    old, checked, quiet, active = (
        create(owner, "Older cover"), create(owner, "Tied checked"), create(owner, "Tied quiet"),
        create(owner, "Active HTTP monitor", active=True),
    )
    state["monitors"] = [old, checked, quiet, active]
    reserve = [checkin(checked) for _ in range(61)]
    state["checked"] = list(reversed(reserve[-60:]))
    align_older_dates(state["monitors"])
    until = time.monotonic() + 20
    while time.monotonic() < until:
        if client.document(path() + f"{active['id']}/", headers=state["read"])["isUp"] is True:
            break
        time.sleep(0.3)
    else:
        raise AssertionError("The pinned worker did not create the active monitor's history.")
    verify_scope()
    verify_orders()
    walk([active["id"], checked["id"], quiet["id"], old["id"]])
    asc = walk([old["id"], checked["id"], quiet["id"], active["id"]], "created")
    state["referenceAscendingTieNext"] = asc[checked["id"]]["next"]
    _, _, first = page(path() + "?limit=1")
    second, _, links = page(first["next"])
    assert ids(second) == [checked["id"]]
    assert ids(page(links["previous"])[0]) == [active["id"]]
    state["referenceTieNext"] = links["next"]
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip listed scoped monitors by creation, with tied dates and bounded nested history.")
elif phase == "baseline":
    code, _ = client.request(path(), (401, 403, 404, 405), headers=state["read"])
    print(f"Previous GoodSentry did not serve the authorized monitor catalog. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    verify_scope()
    verify_orders()
    checked, quiet = [monitor["id"] for monitor in state["monitors"][1:3]]
    assert ids(page(state["referenceTieNext"])[0]) == [quiet]
    assert ids(page(state["referenceAscendingTieNext"])[0]) == [quiet]
    new = create(client, "Candidate catalog heartbeat", state["write"])
    state["new"] = new["id"]
    state["newCheck"] = checkin(new)
    observed = verify_orders(state["new"])
    assert observed[state["new"]]["checks"] == [state["newCheck"]]
    expected = [state["new"]] + [state["monitors"][index]["id"] for index in (3, 1, 2, 0)]
    desc = walk(expected)
    asc = walk([state["monitors"][0]["id"], checked, quiet, state["monitors"][3]["id"], state["new"]], "created")
    state["candidateDescendingTieNext"] = desc[checked]["next"]
    state["candidateAscendingTiePrevious"] = asc[quiet]["previous"]
    _, _, first = page(path() + "?limit=1")
    second, _, links = page(first["next"])
    assert ids(second) == [state["monitors"][3]["id"]]
    assert ids(page(links["previous"])[0]) == [state["new"]]
    state["candidateNext"] = first["next"]
    state_path.write_text(json.dumps(state))
    print("GoodSentry listed the same creation order, followed the tied reference cursor, and included the new heartbeat.")
else:
    observed = verify_orders(state["new"])
    assert observed[state["new"]]["checks"] == [state["newCheck"]]
    assert ids(page(state["candidateNext"])[0]) == [state["monitors"][3]["id"]]
    assert ids(page(state["candidateDescendingTieNext"])[0]) == [state["monitors"][2]["id"]]
    assert ids(page(state["candidateAscendingTiePrevious"])[0]) == [state["monitors"][1]["id"]]
    print("Returning GlitchTip continued the GoodSentry catalog cursor and read the same new monitor.")
