import json
from pathlib import Path
import re
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) == 5, "Usage: status-page-catalog.py PHASE ORIGIN PRIVATE_STATE_PATH REFERENCE_RUN"
phase, base, saved, reference_run = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
link_pattern = re.compile(r'<([^>]+)>; rel="(previous|next)"; results="(true|false)"')


def login(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST", form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def token(actor, *scopes):
    body = actor.document("/api/0/api-tokens/", 201, method="POST",
                          payload={"scopes": list(scopes), "label": "Status catalog fixture"})
    return {"Authorization": "Bearer " + body["token"]}


def root(numeric=False):
    org = state["org"]
    return f"/api/0/organizations/{org['id' if numeric else 'slug']}/"


def page(actor, path, authorization=None):
    with actor.opener.open(Request(base + path, headers=authorization or {}), timeout=8) as reply:
        assert reply.status == 200
        rows = json.load(reply)
        # The pinned prefetch leaves the order of selected monitors to PostgreSQL.
        for row in rows:
            row["monitors"].sort(key=lambda monitor: monitor["id"])
        hits = int(reply.headers["X-Hits"])
        assert int(reply.headers["X-Max-Hits"]) == 1000
        links = {}
        for target, relation, available in link_pattern.findall(reply.headers["Link"]):
            if available == "true":
                link = urlsplit(target)
                assert (link.scheme, link.hostname, link.port) == (origin.scheme, origin.hostname, origin.port)
                assert link.path == urlsplit(path).path
                links[relation] = link.path + "?" + link.query
            else:
                links[relation] = None
        assert set(links) == {"previous", "next"}
    return rows, hits, links


def slugs(rows):
    return [row["slug"] for row in rows]


def report(monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path.startswith(root() + "heartbeat_check/")
    time.sleep(0.015)
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original local heartbeat URL rejected an ordinary check-in.") from None
    assert reply["is_up"] is True
    return {"isUp": True, "reason": None, "startCheck": reply["start_check"]}


def make_monitor(owner, name):
    return owner.document(root() + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": name, "interval": 86400,
        "timeout": None, "expectedStatus": None, "expectedBody": "",
    })


def link_page(admin, page_name, slug, monitors):
    path = "/admin/uptime/statuspage/add/"
    _, body = admin.request(path)
    fields = AdminForm(body, "statuspage_form").fields
    fields.update({"organization": state["org"]["id"], "name": page_name, "slug": slug, "_save": "Save"})
    fields.pop("is_public", None)
    fields.pop("monitors", None)
    form = list(fields.items()) + [("monitors", item["id"]) for item in monitors]
    admin.request(path, method="POST", form=form, headers={"Referer": base + path})


def denial():
    route = root() + "status-pages/"
    client.request(route, 401)
    for key in ("write", "admin"):
        client.request(route, 403, headers=state[key])
    rows, hits, links = page(client, route, state["outside"])
    assert rows == [] and hits == 0 and not links["next"] and not links["previous"]


if phase == "reference":
    owner, credentials = reference_signup(base, "status-catalog@example.test")
    outsider, _ = reference_signup(base, "status-catalog-other@example.test")
    state = {
        "owner": credentials, "read": token(owner, "org:read"), "write": token(owner, "project:write"),
        "admin": token(owner, "org:admin"), "outside": token(outsider, "org:read"),
    }
    state["org"] = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Status Catalog Fixture"})
    route = root() + "status-pages/"
    old = owner.document(route, 201, method="POST", payload={"name": "Older public", "isPublic": True})
    active = make_monitor(owner, "Status catalog active")
    quiet = make_monitor(owner, "Status catalog waiting")
    checks = [report(active) for _ in range(61)]
    admin = login({"email": "reference@example.com",
                   "password": (Path(reference_run) / "admin-password").read_text().strip()}, False)
    link_page(admin, "Private selected monitors", "private-selected-monitors", (active, quiet))
    newest = owner.document(route, 201, method="POST", payload={"name": "Newest public", "isPublic": True})
    denial()
    rows, total, links = page(client, route + "?limit=2", state["read"])
    expected_order = [newest["slug"], "private-selected-monitors", old["slug"]]
    assert slugs(rows) == expected_order[:2], slugs(rows)
    assert total == 3 and links["next"] and not links["previous"]
    rest, total, back = page(client, links["next"], state["read"])
    assert slugs(rest) == expected_order[2:] and total == 3 and back["previous"] and not back["next"]
    first_again, _, _ = page(client, back["previous"], state["read"])
    assert first_again == rows
    assert page(client, root(True) + "status-pages/", state["read"])[0] == rows + rest
    assert page(owner, route)[0] == rows + rest
    selected = rows[1]
    assert not selected["isPublic"]
    monitors = {m["name"]: m for m in selected["monitors"]}
    assert set(monitors) == {active["name"], quiet["name"]}
    assert monitors[active["name"]]["checks"] == checks[-60:][::-1]
    assert monitors[quiet["name"]]["checks"] == [] and monitors[quiet["name"]]["isUp"] is None
    state.update({"docs": rows + rest, "next": links["next"], "active": active})
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip listed public and private status pages, monitor checks and both catalog cursor directions.")
elif phase == "baseline":
    code, _ = client.request(root() + "status-pages/", (401, 404, 405), headers=state["read"])
    print(f"Previous GoodSentry did not serve the authorized status page catalog. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    route = root() + "status-pages/"
    owner = login(state["owner"], True)
    denial()
    rows, hits, links = page(client, route + "?limit=2", state["read"])
    assert rows == state["docs"][:2] and hits == len(state["docs"])
    assert page(client, state["next"], state["read"])[0] == state["docs"][2:]
    own_next, hits, own_links = page(client, links["next"], state["read"])
    assert own_next == state["docs"][2:] and hits == len(state["docs"]) and own_links["previous"]
    assert page(client, own_links["previous"], state["read"])[0] == rows
    assert page(owner, route)[0] == state["docs"]
    state["go_next"] = links["next"]
    new_check = report(state["active"])
    new = client.document(route, 201, method="POST", payload={"name": "Candidate public", "isPublic": True}, headers=state["write"])
    current, total, _ = page(client, route, state["read"])
    assert current[0] == new and total == 4
    old_monitors = {monitor["id"]: monitor for monitor in state["docs"][1]["monitors"]}
    active_id = state["active"]["id"]
    for monitor in current[2]["monitors"]:
        expected = old_monitors[monitor["id"]].copy()
        if monitor["id"] == active_id:
            expected["checks"] = ([new_check] + expected["checks"])[:60]
        assert monitor == expected
    assert {monitor["id"] for monitor in current[2]["monitors"]} == set(old_monitors)
    state["docs"][1]["monitors"] = current[2]["monitors"]
    assert current == [new] + state["docs"]
    state["new"] = new
    state_path.write_text(json.dumps(state))
    print("GoodSentry continued the reference catalog cursor and listed the new page and heartbeat check.")
else:
    route = root() + "status-pages/"
    rows, hits, _ = page(client, route, state["read"])
    assert rows == [state["new"]] + state["docs"] and hits == 4
    assert page(client, state["go_next"], state["read"])[0] == state["docs"][2:]
    print("Returning GlitchTip continued the GoodSentry catalog cursor and listed the same new page and monitor history.")
