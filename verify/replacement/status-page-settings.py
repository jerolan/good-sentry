import json
from pathlib import Path
import re
import sys
from urllib.parse import urlencode, urlsplit
from urllib.request import Request

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) == 5, "Usage: status-page-settings.py PHASE ORIGIN PRIVATE_STATE_PATH REFERENCE_RUN"
phase, base, saved, reference_run = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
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
