import json
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit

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
page_slug = "monitor-removal-fixture-page"


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": [scope], "label": "Disposable monitor removal fixture",
    })
    return {"Authorization": "Bearer " + reply["token"]}


def api(org=None):
    return f"/api/0/organizations/{(org or state['org'])['slug']}/"


def monitor_path(monitor):
    return api() + f"monitors/{monitor['id']}/"


def create(actor, name, org=None, active=False):
    fields = {
        "monitorType": "GET" if active else "Heartbeat", "name": name, "interval": 86400,
        "timeout": 2 if active else None, "expectedStatus": 200 if active else None,
        "expectedBody": "Disposable service ready" if active else "",
    }
    if active:
        fields["url"] = "http://127.0.0.1:18082/redirect"
    return actor.document(api(org) + "monitors/", 201, method="POST", payload=fields)


def checks(monitor):
    return client.document(monitor_path(monitor) + "checks/", headers=state["reader"])


def heartbeat_url(monitor):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    assert endpoint.path.startswith(api() + "heartbeat_check/")
    return endpoint.path


def checkin(monitor, expected=200):
    try:
        client.request(heartbeat_url(monitor), expected, method="POST")
    except AssertionError:
        raise AssertionError("The disposable heartbeat URL returned the wrong status.") from None


def admin_create_page(monitors):
    path = "/admin/uptime/statuspage/add/"
    admin = Browser(base)
    password = (Path(reference_run) / "admin-password").read_text().strip()
    admin.request(SESSION_API, 401)
    admin.request(ACCOUNT_API + "/login", method="POST",
                  payload={"email": "reference@example.com", "password": password})
    _, html = admin.request(path)
    fields = AdminForm(html, "statuspage_form").fields
    fields.update({"name": "Monitor removal fixture page", "slug": page_slug,
                   "organization": state["org"]["id"], "is_public": "on", "_save": "Save"})
    fields.pop("monitors", None)
    form = [(key, value) for key, value in fields.items()] + [("monitors", item["id"]) for item in monitors]
    admin.request(path, 200, method="POST", form=form, headers={"Referer": base + path})


def page_selection():
    pages = client.document(api() + "status-pages/", headers=state["reader"])
    page = next(item for item in pages if item["slug"] == page_slug)
    return {monitor["id"] for monitor in page["monitors"]}


def hourly_count():
    org_id = int(state["org"]["id"])
    assert org_id > 0
    query = f"SELECT COALESCE(sum(count),0) FROM uptime_uptimecheckhourlystatistic WHERE organization_id={org_id}"
    probe = subprocess.run(["docker", "exec", database, "psql", "-XqAt", "-U", "postgres", "-d", "postgres",
                            "-v", "ON_ERROR_STOP=1", "-c", query], capture_output=True, text=True, check=True, timeout=5)
    return int(probe.stdout.strip())


def check_cascade_contract():
    sql = (
        "SELECT conrelid::regclass::text, confdeltype FROM pg_constraint "
        "WHERE confrelid='uptime_monitor'::regclass AND contype='f' AND conparentid=0"
    )
    reply = subprocess.run(["docker", "exec", database, "psql", "-XqAt", "-U", "postgres", "-d", "postgres",
                            "-v", "ON_ERROR_STOP=1", "-c", sql], capture_output=True, check=True, text=True, timeout=5)
    links = dict(row.split("|") for row in reply.stdout.splitlines())
    assert links["uptime_monitorcheck"] == "c"
    assert links["uptime_statuspage_monitors"] in ("a", "r")
    print("The shared v7 schema cascaded check history and required explicit status-page link removal.")


def retained(monitor):
    data = client.document(monitor_path(monitor), headers=state["reader"])
    assert data["id"] == monitor["id"]
    assert data["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]
    assert checks(monitor) == state["retainedChecks"]


def verify_removed(monitor):
    client.request(monitor_path(monitor), 404, headers=state["reader"])
    assert checks(monitor) == []
    assert monitor["id"] not in page_selection()
    if monitor["monitorType"] == "Heartbeat":
        checkin(monitor, 404)


def delete(monitor):
    before = hourly_count()
    status, body = client.request(monitor_path(monitor), 204, method="DELETE", headers=state["writer"])
    assert status == 204 and body == ""
    client.request(monitor_path(monitor), 404, method="DELETE", headers=state["writer"])
    assert hourly_count() == before
    verify_removed(monitor)


def deny(monitor):
    path = monitor_path(monitor)
    client.request(path, 403, method="DELETE", headers=state["reader"])
    client.request(path, 404, method="DELETE", headers=state["outsider"])
    client.request(monitor_path(state["foreign"]), 404, method="DELETE", headers=state["writer"])
    assert checks(monitor)


if phase == "reference":
    check_cascade_contract()
    owner = reference_uptime_actor(base, "monitor-removal@example.test", "owner")
    other = reference_uptime_actor(base, "monitor-removal-other@example.test", "outsider")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Monitor Removal Fixture"})
    foreign_org = other.document("/api/0/organizations/", 201, method="POST",
                                 payload={"name": "Monitor Removal Other Fixture"})
    state.update({
        "org": org, "reader": token(owner, "org:read"), "writer": token(owner, "project:write"),
        "outsider": token(other, "project:write"), "foreign": create(other, "Other organization monitor", foreign_org),
    })
    ref = create(owner, "Reference removed heartbeat")
    candidate = create(owner, "Candidate removed heartbeat")
    keep = create(owner, "Retained heartbeat")
    active = create(owner, "Candidate removed HTTP monitor", active=True)
    for monitor in (ref, candidate, keep):
        checkin(monitor)
    deadline = time.monotonic() + 22
    while time.monotonic() < deadline:
        if checks(active):
            break
        time.sleep(0.25)
    else:
        raise AssertionError("The pinned HTTP worker did not check the disposable deletion fixture.")
    assert checks(active)[0]["isUp"] is True
    admin_create_page([ref, candidate, keep, active])
    assert page_selection() == {monitor["id"] for monitor in (ref, candidate, keep, active)}
    state.update({"ref": ref, "candidate": candidate, "keep": keep, "active": active, "retainedChecks": checks(keep)})
    deny(ref)
    delete(ref)
    retained(keep)
    state["hourly"] = hourly_count()
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip removed a checked monitor, its history and its status-page link while preserving hourly counts.")
elif phase == "baseline":
    code, _ = client.request(monitor_path(state["candidate"]), (401, 403, 404, 405),
                             method="DELETE", headers=state["writer"])
    assert checks(state["candidate"])
    print(f"Previous GoodSentry did not remove the disposable monitor. HTTP {code}.")
    sys.exit(3)
elif phase == "candidate":
    verify_removed(state["ref"])
    retained(state["keep"])
    deny(state["candidate"])
    delete(state["candidate"])
    deny(state["active"])
    delete(state["active"])
    retained(state["keep"])
    assert page_selection() == {state["keep"]["id"]}
    assert hourly_count() == state["hourly"]
    print("GoodSentry removed the checked heartbeat and GET monitor and preserved the sibling and historical totals.")
else:
    for name in ("ref", "candidate", "active"):
        verify_removed(state[name])
    retained(state["keep"])
    assert page_selection() == {state["keep"]["id"]}
    assert hourly_count() == state["hourly"]
    _, body = client.request("/status-pages/" + state["org"]["slug"] + "/" + page_slug + "/")
    assert state["keep"]["name"] in body
    for name in ("ref", "candidate", "active"):
        assert state[name]["name"] not in body
    print("Returning GlitchTip read the retained monitor, page selection, and the same historical totals.")
