import json
from datetime import datetime, timezone
from html.parser import HTMLParser
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) == 5, "Usage: status-page-read.py PHASE ORIGIN PRIVATE_STATE_PATH REFERENCE_RUN"
phase, base, saved, reference_run = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())


class VisibleText(HTMLParser):
    def __init__(self, body):
        super().__init__()
        self.hidden = False
        self.parts = []
        self.timestamps = []
        self.feed(body)

    def handle_starttag(self, tag, attrs):
        if tag in {"script", "style"}:
            self.hidden = True
        if tag == "time" and not self.hidden:
            self.timestamps.append(dict(attrs).get("datetime"))

    def handle_endtag(self, tag):
        if tag in {"script", "style"}:
            self.hidden = False

    def handle_data(self, text):
        if not self.hidden and text.strip():
            self.parts.append(" ".join(text.split()))


def sign_in(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def monitor_payload(name, interval=86400):
    return {"monitorType": "Heartbeat", "name": name, "interval": interval,
            "expectedStatus": None, "expectedBody": "", "timeout": None}


def report(monitor):
    uri = urlsplit(monitor["heartbeatEndpoint"])
    assert (uri.scheme, uri.hostname, uri.port) == (origin.scheme, origin.hostname, origin.port)
    try:
        Browser(base).request(uri.path, method="POST")
    except AssertionError:
        raise AssertionError("Pinned GlitchTip rejected the disposable check-in URL.") from None


def create_page(admin, org, name, slug, public, monitors):
    path = "/admin/uptime/statuspage/add/"
    _, page = admin.request(path)
    fields = AdminForm(page, "statuspage_form").fields
    fields.update({"organization": org["id"], "name": name, "slug": slug, "_save": "Save"})
    fields.pop("monitors", None)
    fields.pop("is_public", None)
    if public:
        fields["is_public"] = "on"
    form = list(fields.items()) + [("monitors", monitor["id"]) for monitor in monitors]
    admin.request(path, method="POST", form=form, headers={"Referer": base + path})


def page_path(slug):
    return f"/status-pages/{state['org']['slug']}/{slug}/"


def expect_view(actor, slug, name, monitors, *, candidate):
    _, body = actor.request(page_path(slug))
    parsed = VisibleText(body)
    page = parsed.parts
    assert name in page, "Missing status page name"
    expected = set(monitors)
    for monitor, status in monitors.items():
        assert page.count(monitor) == 1, "Missing or duplicate monitor"
        position = page.index(monitor)
        label = " ".join(page[position + 1:position + 4])
        assert status in label, "Missing expected monitor status"
        if status == "Down since":
            change = datetime.fromisoformat(state["down_since"]).astimezone(timezone.utc)
            if candidate:
                assert len(parsed.timestamps) == 1
                assert datetime.fromisoformat(parsed.timestamps[0]) == change
                assert change.strftime("%H:%M UTC") in label
            else:
                assert str(change.year) in label
                if change.minute:
                    assert change.strftime("%I:%M").lstrip("0") in label
    for monitor in state["monitor_names"]:
        if monitor not in expected:
            assert monitor not in page, "Unexpected monitor on status page"
    assert "heartbeat_check" not in body, "The viewer exposed a check-in capability"
    for key in state["endpoint_ids"]:
        assert key not in body, "The viewer exposed a check-in capability"


def verify(candidate):
    public = Browser(base)
    owner = sign_in(state["owner"], candidate)
    outsider = sign_in(state["outsider"], candidate)
    expect_view(public, "service-availability", "Service availability", {
        "Queue intake": "Service is working normally",
        "Read-only mirror": "Down since",
        "Worker & cache": "No status reported",
    }, candidate=candidate)
    expect_view(owner, "operator-availability", "Operator availability", {
        "Internal processor": "No status reported",
    }, candidate=candidate)
    public.request(page_path("operator-availability"), 404)
    outsider.request(page_path("operator-availability"), 404)
    public.request(page_path("unknown-status-page"), 404)


if phase == "reference":
    owner, owner_credentials = reference_signup(base, "status-owner@example.test")
    _, outsider_credentials = reference_signup(base, "status-outsider@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Status Page Fixture"})
    root = f"/api/0/organizations/{org['slug']}/monitors/"
    healthy = owner.document(root, 201, method="POST", payload=monitor_payload("Queue intake"))
    down = owner.document(root, 201, method="POST", payload=monitor_payload("Read-only mirror", 5))
    unknown = owner.document(root, 201, method="POST", payload=monitor_payload("Worker & cache"))
    hidden = owner.document(root, 201, method="POST", payload=monitor_payload("Internal processor"))
    report(healthy)
    deadline = time.monotonic() + 24
    while time.monotonic() < deadline:
        checked = owner.document(root + f"{down['id']}/")
        if checked["isUp"] is False:
            break
        time.sleep(0.25)
    else:
        raise AssertionError("Pinned GlitchTip did not record the local down status.")
    admin = sign_in({
        "email": "reference@example.com",
        "password": (Path(reference_run) / "admin-password").read_text().strip(),
    }, False)
    monitor_admin_path = f"/admin/uptime/monitor/{down['id']}/change/"
    _, monitor_form = admin.request(monitor_admin_path)
    fields = AdminForm(monitor_form, "monitor_form").fields
    fields.update({"interval": 86400, "_save": "Save"})
    form = [(field, choice) for field, raw in fields.items()
            for choice in (raw if isinstance(raw, list) else [raw])]
    admin.request(monitor_admin_path, method="POST", form=form, headers={"Referer": base + monitor_admin_path})
    pinned = owner.document(root + f"{down['id']}/")
    assert pinned["isUp"] is False and pinned["interval"] == 86400
    create_page(admin, org, "Service availability", "service-availability", True, (healthy, down, unknown))
    create_page(admin, org, "Operator availability", "operator-availability", False, (hidden,))
    state = {
        "org": org, "owner": owner_credentials, "outsider": outsider_credentials, "down_since": pinned["lastChange"],
        "monitor_names": [item["name"] for item in (healthy, down, unknown, hidden)],
        "endpoint_ids": [item["endpointID"] for item in (healthy, down, unknown, hidden)],
    }
    verify(False)
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip rendered existing public and membership-restricted status pages.")
elif phase == "baseline":
    code, _ = Browser(base).request(page_path("service-availability"), (401, 404, 405))
    print(f"Previous GoodSentry did not show the existing public status page. HTTP {code}.")
    sys.exit(3)
else:
    candidate = phase == "candidate"
    verify(candidate)
    print(("GoodSentry" if candidate else "Returning GlitchTip") +
          " rendered the shared status pages with the original monitor selection, states and visibility.")
