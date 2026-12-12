from contextlib import contextmanager
from datetime import datetime
import json
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import Request

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser
from uptime_actor import reference_uptime_actor

assert len(sys.argv) == 6
phase, base, saved, reference_run, database = sys.argv[1:]
assert phase in ("reference", "baseline", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
assert re.fullmatch(r"[a-f0-9]{64}", database)
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
first_bigint = 2147483700
admin_list = "/admin/uptime/statuspage/"


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Monitor bigint fixture", "scopes": [scope],
    })
    return {"Authorization": "Bearer " + reply["token"]}


def root():
    return f"/api/0/organizations/{state['org']['slug']}/"


def monitor_path(monitor):
    return root() + f"monitors/{monitor['id']}/"


def detail(monitor):
    return client.document(monitor_path(monitor), headers=state["read"])


def checks(monitor):
    collection = monitor_path(monitor) + "checks/"
    path = collection + "?limit=100"
    records = []
    for _ in range(10):
        with client.opener.open(Request(base + path, headers=state["read"]), timeout=8) as reply:
            assert reply.status == 200
            records.extend(json.load(reply))
            next_page = re.search(r'<([^>]+)>; rel="next"; results="true"', reply.headers["Link"])
        if next_page is None:
            return records
        target = urlsplit(next_page.group(1))
        assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
        assert target.path == collection and target.query
        path = target.path + "?" + target.query
    raise AssertionError("The disposable bigint monitor history exceeded its expected size.")


def local_postgres(sql):
    result = subprocess.run(["docker", "exec", database, "psql", "-XqAt", "-U", "postgres", "-d", "postgres",
                             "-v", "ON_ERROR_STOP=1", "-c", sql], capture_output=True, check=True, text=True, timeout=5)
    return result.stdout.strip()


@contextmanager
def use_bigint_identity_range(first_id):
    # The normal allocator resumes its own sequence before other fixtures run.
    previous, called = local_postgres("SELECT last_value, is_called FROM uptime_monitor_id_seq").split("|")
    previous = int(previous)
    assert previous < first_bigint and called in ("t", "f")
    assert int(local_postgres(
        f"SELECT setval(pg_get_serial_sequence('uptime_monitor','id'), {first_id}, false) "
        f"WHERE NOT EXISTS (SELECT 1 FROM uptime_monitor WHERE id >= {first_id})"
    )) == first_id
    try:
        yield
    finally:
        assert int(local_postgres(
            f"SELECT setval(pg_get_serial_sequence('uptime_monitor','id'), {previous}, "
            + ("true" if called == "t" else "false") + ")"
        )) == previous


def create(actor, name, *, active=False, interval=86400, credential=None):
    payload = {
        "monitorType": "GET" if active else "Heartbeat", "name": name, "interval": interval,
        "timeout": 2 if active else None, "expectedStatus": 200 if active else None,
        "expectedBody": "Disposable service ready" if active else "",
    }
    if active:
        payload["url"] = "http://127.0.0.1:18082/redirect"
    monitor = actor.document(root() + "monitors/", 201, method="POST", payload=payload, headers=credential)
    assert monitor["id"] >= first_bigint
    return monitor


def checkin(monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path.startswith(root() + "heartbeat_check/")
    try:
        reply = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original high-ID heartbeat URL rejected a regular check-in.") from None
    assert reply["is_up"] is True
    return {"isUp": True, "reason": None, "responseTime": None, "startCheck": reply["start_check"]}


def observe(monitor, rule):
    deadline = time.monotonic() + 25
    while time.monotonic() < deadline:
        current = detail(monitor)
        assert current["id"] == monitor["id"]
        if rule(current):
            return current
        time.sleep(0.32)
    raise AssertionError("The expected high-ID monitor history did not appear.")


def login_staff(candidate):
    actor = Browser(base)
    password = (Path(reference_run) / "admin-password").read_text().strip()
    if candidate:
        actor.request("/login", method="POST", form={"identity": "reference@example.com", "password": password})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST",
                      payload={"email": "reference@example.com", "password": password})
    return actor


def create_reference_monitor(owner, admin, identity, name, active=False):
    kind = "GET" if active else "Heartbeat"
    payload = {
        "name": name, "monitorType": kind, "interval": 5 if active else 86400, "timeout": 2 if active else None,
        "url": "http://127.0.0.1:18082/redirect" if active else "",
        "expectedStatus": 200 if active else None, "expectedBody": "Disposable service ready" if active else "",
    }
    # At this range pinned v7 commits the monitor then fails in its nested
    # history serializer. Inspect the created monitor through its normal admin.
    owner.request(root() + "monitors/", 500, method="POST", payload=payload)
    _, html = admin.request(f"/admin/uptime/monitor/{identity}/change/")
    assert name in html and identity >= first_bigint
    endpoint = None
    if not active:
        original_url = re.search(re.escape(base + root() + "heartbeat_check/") + r"[a-f0-9-]{36}/", html)
        assert original_url, "Pinned administrator did not show the original bigint heartbeat URL"
        endpoint = original_url.group(0)
    return {"id": identity, "name": name, "monitorType": kind, "heartbeatEndpoint": endpoint}


def await_reference_check(monitor):
    until = time.monotonic() + 25
    while time.monotonic() < until:
        history = checks(monitor)
        if history and history[0]["isUp"]:
            return history[0]
        time.sleep(0.31)
    raise AssertionError("The pinned worker did not check the bigint HTTP monitor")


def reference_catalog_limit(monitor):
    client.request(monitor_path(monitor), 500, headers=state["read"])
    client.request(root() + "monitors/", 500, headers=state["read"])
    client.request(root() + "status-pages/", 500, headers=state["read"])


def set_page_monitors(admin, path, name, monitors, new=False):
    _, html = admin.request(path)
    fields = AdminForm(html, "statuspage_form").fields
    fields.update({"name": name, "is_public": "on", "_continue": "Save and continue editing"})
    if new:
        fields.update({"organization": state["org"]["id"], "slug": "large-monitor-page"})
    fields.pop("monitors", None)
    form = [(key, item) for key, value in fields.items()
            for item in (value if isinstance(value, list) else [value])]
    form.extend(("monitors", medium["id"]) for medium in monitors)
    url = base + path
    with admin.opener.open(Request(url, method="POST", data=urlencode(form).encode(), headers={
        "Referer": url, "Content-Type": "application/x-www-form-urlencoded",
    }), timeout=8) as reply:
        assert reply.status == 200
        returned = urlsplit(reply.geturl())
        assert (returned.scheme, returned.hostname, returned.port) == (origin.scheme, origin.hostname, origin.port)
    assert re.fullmatch(re.escape(admin_list) + r"\d+/change/", returned.path)
    return returned.path


def page_monitors(expected, reference=False, public_view=True):
    wanted = {monitor["id"] for monitor in expected}
    if reference:
        admin = login_staff(False)
        _, html = admin.request(state["admin"])
        selected = AdminForm(html, "statuspage_form").fields["monitors"]
        assert {int(monitor) for monitor in selected} == wanted
    else:
        pages = client.document(root() + "status-pages/", headers=state["read"])
        selected = next(page for page in pages if page["slug"] == "large-monitor-page")
        assert {monitor["id"] for monitor in selected["monitors"]} == wanted
    if public_view:
        _, view = client.request("/status-pages/" + state["org"]["slug"] + "/large-monitor-page/")
        for monitor in expected:
            assert monitor["name"] in view


def verify_catalog(monitors):
    expected = {monitor["id"] for monitor in monitors}
    listed = client.document(root() + "monitors/", headers=state["read"])
    assert expected.issubset({record["id"] for record in listed})
    for monitor in monitors:
        stored = detail(monitor)
        assert stored["id"] == monitor["id"] and stored["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]
        assert checks(monitor)


if phase == "reference":
    owner = reference_uptime_actor(base, "monitor-bigint@example.test", "owner")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Large Monitor ID Fixture"})
    state.update({"org": org, "read": token(owner, "org:read"), "write": token(owner, "project:write")})
    staff = login_staff(False)
    with use_bigint_identity_range(first_bigint):
        heartbeat = create_reference_monitor(owner, staff, first_bigint, "Large heartbeat")
        active = create_reference_monitor(owner, staff, first_bigint + 1, "Large HTTP probe", active=True)
    state.update({"heartbeat": heartbeat, "active": active, "oldHeartbeat": checkin(heartbeat)})
    assert state["oldHeartbeat"] in checks(heartbeat)
    state["oldActive"] = await_reference_check(active)
    state["admin"] = set_page_monitors(staff, admin_list + "add/", "Large monitor page",
                                       [heartbeat, active], new=True)
    page_monitors([heartbeat, active], reference=True, public_view=False)
    reference_catalog_limit(heartbeat)
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip used bigint monitor IDs in its admin, active worker, and dedicated history.")
elif phase == "baseline":
    heartbeat = state["heartbeat"]
    client.request(monitor_path(heartbeat), 404, headers=state["read"])
    assert client.document(monitor_path(heartbeat) + "checks/", headers=state["read"]) == []
    client.request(root() + "monitors/", 500, headers=state["read"])
    print("Previous GoodSentry hid a valid bigint monitor and failed to list the organization catalog.")
    sys.exit(3)
elif phase == "candidate":
    heartbeat, active = state["heartbeat"], state["active"]
    verify_catalog([heartbeat, active])
    page_monitors([heartbeat, active])
    assert state["oldHeartbeat"] in checks(heartbeat)
    state["newHeartbeat"] = checkin(heartbeat)
    assert state["newHeartbeat"] in checks(heartbeat)
    before = detail(active)["checks"][0]["startCheck"]
    current = observe(active, lambda doc: any(datetime.fromisoformat(entry["startCheck"]) >
                      datetime.fromisoformat(before) for entry in doc["checks"]))
    assert current["checks"][0]["isUp"] is True and state["oldActive"] in checks(active)
    state["newActive"] = current["checks"][0]

    with use_bigint_identity_range(first_bigint + 100):
        pending = create(client, "Large overdue heartbeat", interval=6, credential=state["write"])
    down = observe(pending, lambda doc: doc["isUp"] is False and doc["checks"])
    state["pending"] = down
    assert down["checks"][0]["isUp"] is False
    verify_catalog([heartbeat, active, pending])
    assert set_page_monitors(login_staff(True), state["admin"], "Bigint selection updated",
                             [active, pending]) == state["admin"]
    page_monitors([active, pending])
    state_path.write_text(json.dumps(state))
    print("GoodSentry retained bigint IDs through history, both workers, original check-in, and status page edits.")
else:
    heartbeat, active, pending = state["heartbeat"], state["active"], state["pending"]
    page_monitors([active, pending], reference=True)
    reference_catalog_limit(heartbeat)
    assert state["oldHeartbeat"] in checks(heartbeat) and state["newHeartbeat"] in checks(heartbeat)
    assert state["oldActive"] in checks(active) and state["newActive"] in checks(active)
    assert any(not entry["isUp"] for entry in checks(pending))
    print("Returning GlitchTip read bigint monitor records, new checks, and edited status selections.")
