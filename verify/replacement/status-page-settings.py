from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import re
import select
import subprocess
import sys
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import Request

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) in (5, 6), "Usage: status-page-settings.py PHASE ORIGIN PRIVATE_STATE_PATH REFERENCE_RUN [DB_CONTAINER]"
phase, base, saved, reference_run = sys.argv[1:5]
assert phase in {"reference", "baseline", "concurrent-baseline", "candidate", "return"}
database = sys.argv[5] if len(sys.argv) == 6 else ""
if phase in {"candidate", "concurrent-baseline"}:
    assert re.fullmatch(r"[a-f0-9]{64}", database), "Provide the disposable reference database container"
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)
admin_list = "/admin/uptime/statuspage/"
admin_change_match = re.compile(r"/admin/uptime/statuspage/(\d+)/change/$")


def login(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST", form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def operator(candidate):
    return login({
        "email": "reference@example.com",
        "password": (Path(reference_run) / "admin-password").read_text().strip(),
    }, candidate)


def root():
    return f"/api/0/organizations/{state['org']['slug']}/"


def page_path(slug):
    return f"/status-pages/{state['org']['slug']}/{slug}/"


def data_for_admin(actor, path, name, public, monitor_ids, slug=None):
    _, page = actor.request(path)
    fields = AdminForm(page, "statuspage_form").fields
    fields.update({"name": name, "_continue": "Save and continue editing"})
    fields.pop("is_public", None)
    fields.pop("monitors", None)
    if public:
        fields["is_public"] = "on"
    if slug is not None:
        fields.update({"organization": state["org"]["id"], "slug": slug})
    form = [(name, choice) for name, value in fields.items()
            for choice in (value if isinstance(value, list) else [value])]
    form.extend(("monitors", item) for item in monitor_ids)
    return form


def save_admin(actor, path, form):
    url = base + path
    request = Request(url, method="POST", data=urlencode(form).encode(), headers={
        "Referer": url, "Content-Type": "application/x-www-form-urlencoded",
    })
    with actor.opener.open(request, timeout=8) as reply:
        target = urlsplit(reply.geturl())
        assert (target.scheme, target.hostname, target.port) == (origin.scheme, origin.hostname, origin.port)
        assert reply.status == 200
    assert admin_change_match.fullmatch(target.path), "Saving the page did not return to its editor"
    return target.path


def create_admin_page(actor, name, slug, monitor):
    path = admin_list + "add/"
    result = save_admin(actor, path, data_for_admin(actor, path, name, False, [monitor["id"]], slug=slug))
    return {"name": name, "slug": slug, "admin": result, "id": int(admin_change_match.fullmatch(result).group(1))}


def make_monitor(owner, name):
    return owner.document(root() + "monitors/", 201, method="POST", payload={
        "monitorType": "Heartbeat", "name": name, "interval": 86400,
        "expectedStatus": None, "expectedBody": "", "timeout": None,
    })


def get_page(owner, slug):
    pages = [item for item in owner.document(root() + "status-pages/") if item["slug"] == slug]
    assert len(pages) == 1
    return pages[0]


def visibility(owner, target, public, expected, name=None):
    data = get_page(owner, target["slug"])
    assert data["name"] == (name or target["name"]) and data["isPublic"] is public
    selected = {item["name"] for item in data["monitors"]}
    assert selected == set(expected), "The saved monitor selection was different"
    if public:
        _, html = client.request(page_path(target["slug"]))
        for monitor in state["monitors"]:
            assert (monitor["name"] in html) is (monitor["name"] in selected)
        assert "heartbeat_check" not in html
    else:
        client.request(page_path(target["slug"]), 404)


def check_concurrent_saves(first_admin, second_admin, owner, target):
    # Hold only this disposable page so both HTTP saves reach PostgreSQL
    # before either can change its selection.
    psql = ["docker", "exec", "-i", database, "psql", "-XqAt", "-U", "postgres",
            "-d", "postgres", "-v", "ON_ERROR_STOP=1"]
    healthy, waiting = state["monitors"][1:]
    editor = target["admin"]
    submissions = [
        (first_admin, "Published from the first editor", healthy),
        (second_admin, "Published from the second editor", waiting),
    ]
    requests = [(actor, data_for_admin(actor, editor, title, True, [monitor["id"]]))
                for actor, title, monitor in submissions]
    blocker = subprocess.Popen(psql, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                               stderr=subprocess.DEVNULL, text=True, bufsize=1)
    try:
        blocker.stdin.write(
            f"BEGIN; SELECT pg_backend_pid(), id FROM uptime_statuspage WHERE id={target['id']} FOR UPDATE;\n"
        )
        blocker.stdin.flush()
        readable, _, _ = select.select([blocker.stdout], [], [], 3)
        assert readable, "Could not lock the fixture page"
        holder, locked_page = map(int, blocker.stdout.readline().strip().split("|"))
        assert locked_page == target["id"]
        with ThreadPoolExecutor(max_workers=2) as pool:
            pending = [pool.submit(save_admin, actor, editor, form) for actor, form in requests]
            try:
                deadline = time.monotonic() + 4
                waiting_query = (
                    f"WITH RECURSIVE waiting(pid) AS (VALUES ({holder}) UNION "
                    "SELECT a.pid FROM waiting w JOIN pg_stat_activity a "
                    "ON w.pid = ANY(pg_blocking_pids(a.pid)) "
                    "WHERE a.datname = current_database()) "
                    "SELECT count(*) - 1 FROM waiting"
                )
                while time.monotonic() < deadline:
                    for reply in pending:
                        if reply.done():
                            reply.result()
                            raise AssertionError("A staff save completed before the fixture lock was released.")
                    result = subprocess.run(psql + ["-c", waiting_query], check=True,
                                            capture_output=True, text=True, timeout=2)
                    if int(result.stdout) == len(submissions):
                        break
                    time.sleep(0.1)
                else:
                    raise AssertionError("Both staff saves did not reach the same fixture page lock.")
            finally:
                blocker.stdin.write("COMMIT;\n")
                blocker.stdin.flush()
            assert all(reply.result() == editor for reply in pending)
    finally:
        blocker.stdin.close()
        assert blocker.wait(timeout=5) == 0
        blocker.stdout.close()

    latest = get_page(owner, target["slug"])
    selection = {monitor["name"] for monitor in latest["monitors"]}
    complete = any(latest["name"] == title and selection == {monitor["name"]}
                   for _, title, monitor in submissions)
    if phase == "concurrent-baseline":
        assert not complete and selection == {healthy["name"], waiting["name"]}, (
            "The previous revision did not reproduce a mixed selection."
        )
        print("Previous GoodSentry combined monitor selections from two concurrent staff saves.")
        sys.exit(3)
    assert complete and latest["isPublic"] is True, "A concurrent save left a mixed monitor selection."
    print("GoodSentry kept one complete status page selection after two concurrent staff saves.")


if phase == "reference":
    owner, credentials = reference_signup(base, "status-settings@example.test")
    state["owner"] = credentials
    state["org"] = owner.document("/api/0/organizations/", 201, method="POST",
                                  payload={"name": "Status Settings Fixture"})
    old, healthy, waiting = [make_monitor(owner, name)
                             for name in ("Former display", "Healthy worker", "Waiting reporter")]
    state["monitors"] = [old, healthy, waiting]
    endpoint = urlsplit(healthy["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (origin.scheme, origin.hostname, origin.port)
    try:
        client.request(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("Pinned GlitchTip rejected the disposable heartbeat.") from None
    admin = operator(False)
    reference = create_admin_page(admin, "Reference page", "reference-page", old)
    candidate = create_admin_page(admin, "Candidate page", "candidate-page", old)
    visibility(owner, reference, False, [old["name"]])
    visibility(owner, candidate, False, [old["name"]])
    clear = data_for_admin(admin, reference["admin"], reference["name"], False, [])
    assert save_admin(admin, reference["admin"], clear) == reference["admin"]
    visibility(owner, reference, False, [])
    name = "Reference public state"
    form = data_for_admin(admin, reference["admin"], name, True, [healthy["id"], waiting["id"]])
    assert save_admin(admin, reference["admin"], form) == reference["admin"]
    visibility(owner, reference, True, [healthy["name"], waiting["name"]], name)
    state.update({"reference": reference, "candidate": candidate})
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip changed page visibility, selected monitors and title at the original URL.")
elif phase == "baseline":
    code, _ = operator(True).request(state["candidate"]["admin"], (401, 403, 404, 405))
    print(f"Previous GoodSentry did not serve the existing status page editor. HTTP {code}.")
    sys.exit(3)
elif phase == "concurrent-baseline":
    owner = login(state["owner"], True)
    check_concurrent_saves(operator(True), operator(True), owner, state["candidate"])
elif phase == "candidate":
    owner = login(state["owner"], True)
    target = state["candidate"]
    old, healthy, waiting = state["monitors"]
    visibility(owner, target, False, [old["name"]])
    owner.request(target["admin"], (403, 404))
    owner.request(target["admin"], (403, 404), method="POST",
                  form={"name": "Nonstaff cannot edit", "is_public": "on", "monitors": healthy["id"]})
    visibility(owner, target, False, [old["name"]])
    admin = operator(True)
    _, listing = admin.request(admin_list)
    assert target["admin"] in listing
    invalid = data_for_admin(admin, target["admin"], "Invalid local selection", True, [999999999])
    admin.request(target["admin"], 422, method="POST", form=invalid)
    visibility(owner, target, False, [old["name"]])
    clear = data_for_admin(admin, target["admin"], target["name"], False, [])
    assert save_admin(admin, target["admin"], clear) == target["admin"]
    visibility(owner, target, False, [])
    check_concurrent_saves(admin, operator(True), owner, target)
    name = "Candidate public state"
    form = data_for_admin(admin, target["admin"], name, True, [healthy["id"], waiting["id"]])
    assert save_admin(admin, target["admin"], form) == target["admin"]
    visibility(owner, target, True, [healthy["name"], waiting["name"]], name)
    print("GoodSentry published the existing page with its new monitor selection at the original URL.")
else:
    owner = login(state["owner"], False)
    target = state["candidate"]
    old, healthy, waiting = state["monitors"]
    visibility(owner, target, True, [healthy["name"], waiting["name"]], "Candidate public state")
    admin = operator(False)
    form = data_for_admin(admin, target["admin"], "Candidate members-only state", False, [waiting["id"]])
    assert save_admin(admin, target["admin"], form) == target["admin"]
    visibility(owner, target, False, [waiting["name"]], "Candidate members-only state")
    print("Returning GlitchTip served the new selection, then restored members-only visibility on that same page.")
