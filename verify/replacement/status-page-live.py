import json
from datetime import datetime, timezone
from html.parser import HTMLParser
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

from reference_admin import AdminForm
from session_check import ACCOUNT_API, SESSION_API, Browser


phase, base, state_file, reference_run, mode_file, accounts_file = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
saved = Path(state_file)
mode = Path(mode_file)
accounts = json.loads(Path(accounts_file).read_text())
state = {} if phase == "reference" else json.loads(saved.read_text())
client = Browser(base)
published = ("live-service-status", "Live service status")
private = ("unpublished-operations-fixture", "Unpublished operations fixture")
healthy = "Service is working normally"
down = "Down since"


class VisibleText(HTMLParser):
    def __init__(self, body):
        super().__init__()
        self.hidden = False
        self.parts = []
        self.timestamps = []
        self.feed(body)

    def handle_starttag(self, tag, attrs):
        if tag in ("script", "style", "head"):
            self.hidden = True
        if tag == "time" and not self.hidden:
            self.timestamps.append(dict(attrs)["datetime"])

    def handle_endtag(self, tag):
        if tag in ("script", "style", "head"):
            self.hidden = False

    def handle_data(self, text):
        if not self.hidden and text.strip():
            self.parts.append(" ".join(text.split()))


def login(credentials):
    actor = Browser(base)
    if phase == "candidate":
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def root():
    return f"/api/0/organizations/{state['org']['slug']}/"


def page_path(page):
    return f"/status-pages/{state['org']['slug']}/{page[0]}/"


def publish(page, monitors, is_public):
    admin = login({"email": "reference@example.com",
                   "password": (Path(reference_run) / "admin-password").read_text().strip()})
    path = "/admin/uptime/statuspage/add/"
    _, document = admin.request(path)
    fields = AdminForm(document, "statuspage_form").fields
    fields.update(organization=state["org"]["id"], name=page[1], slug=page[0], _save="Save")
    fields.pop("monitors", None)
    fields.pop("is_public", None)
    if is_public:
        fields["is_public"] = "on"
    form = list(fields.items()) + [("monitors", monitor["id"]) for monitor in monitors]
    admin.request(path, method="POST", form=form, headers={"Referer": base + path})


def make_monitor(kind, name, interval, **settings):
    return client.document(root() + "monitors/", 201, method="POST", headers=accounts["write"], payload={
        "monitorType": kind, "name": name, "interval": interval, "expectedStatus": None,
        "expectedBody": "", "timeout": None, **settings,
    })


def monitor_path(monitor):
    return root() + f"monitors/{monitor['id']}/"


def detail(monitor):
    return client.document(monitor_path(monitor), headers=accounts["read"])


def history(monitor):
    return client.document(monitor_path(monitor) + "checks/?limit=100", headers=accounts["read"])


def checkin():
    endpoint = urlsplit(state["heartbeat"]["heartbeatEndpoint"])
    assert endpoint.netloc == origin.netloc and endpoint.scheme == origin.scheme
    assert endpoint.path == root() + f"heartbeat_check/{state['heartbeat']['endpointID']}/"
    assert not endpoint.query and not endpoint.fragment
    try:
        receipt = client.document(endpoint.path, method="POST")
    except AssertionError:
        raise AssertionError("The original disposable heartbeat URL rejected a regular check-in.") from None
    assert receipt["is_up"] is True and receipt["reason"] is None


def observe(monitor, up, after=None, reason=None):
    deadline = time.monotonic() + 25
    while time.monotonic() < deadline:
        row = detail(monitor)
        assert row["id"] == monitor["id"] and row["created"] == monitor["created"]
        if row["isUp"] is up and row["checks"]:
            check = row["checks"][0]
            fresh = after is None or datetime.fromisoformat(check["startCheck"]) > datetime.fromisoformat(after)
            if fresh and check["isUp"] is up and check["reason"] == reason:
                return row
        time.sleep(0.20)
    raise AssertionError(f"Monitor {monitor['name']} never reached the required live state isUp={up}.")


def visible_status(actor):
    _, body = actor.request(page_path(published))
    public_exclusions(body)
    page = VisibleText(body)
    assert published[1] in page.parts
    statuses = {}
    for monitor in (state["http"], state["heartbeat"]):
        name = monitor["name"]
        assert page.parts.count(name) == 1
        position = page.parts.index(name)
        statuses[name] = " ".join(page.parts[position + 1:position + 4])
    assert sum(part.startswith((healthy, down, "No status reported")) for part in page.parts) == 2
    return page, statuses


def public_exclusions(body):
    assert private[1] not in body and private[0] not in body and state["hidden"]["name"] not in body
    assert state["heartbeat"]["endpointID"] not in body and state["hidden"]["endpointID"] not in body
    assert "heartbeat_check" not in body and state["http"]["url"] not in body


def check_boundaries():
    anonymous, owner, outsider = Browser(base), login(accounts["owner"]), login(accounts["outsider"])
    outsider.request(page_path(published))
    # Warm the member view first, then confirm that its URL still denies other readers.
    _, body = owner.request(page_path(private))
    assert private[1] in body and state["hidden"]["name"] in body
    assert state["hidden"]["endpointID"] not in body and "heartbeat_check" not in body
    for actor in (anonymous, outsider):
        _, rejected = actor.request(page_path(private), 404)
        assert private[1] not in rejected and state["hidden"]["name"] not in rejected


def wait_page(http_up, heartbeat_up, down_rows=(), keep_heartbeat=False):
    wanted = {state["http"]["name"]: healthy if http_up else down,
              state["heartbeat"]["name"]: healthy if heartbeat_up else down}
    deadline = time.monotonic() + 68
    last_ping = 0
    while time.monotonic() < deadline:
        if keep_heartbeat and time.monotonic() - last_ping >= 3:
            checkin()
            last_ping = time.monotonic()
        parsed, actual = visible_status(client)
        if all(actual[name].startswith(label) for name, label in wanted.items()):
            changes = [datetime.fromisoformat(row["lastChange"]).astimezone(timezone.utc) for row in down_rows]
            if phase == "candidate":
                assert sorted(datetime.fromisoformat(value) for value in parsed.timestamps) == sorted(changes)
                for row, change in zip(down_rows, changes):
                    assert change.strftime("%H:%M UTC") in actual[row["name"]]
            else:
                for row, change in zip(down_rows, changes):
                    label = actual[row["name"]]
                    assert str(change.year) in label
                    if change.minute:
                        assert change.strftime("%I:%M").lstrip("0") in label
            print(f"{phase} published page HTTP={'up' if http_up else 'down'}, "
                  f"heartbeat={'up' if heartbeat_up else 'down'}")
            return
        time.sleep(0.7)
    raise AssertionError(f"Published page did not reach {wanted}; last observed {actual}.")


def save_monitor(monitor, **edits):
    fields = ("monitorType", "name", "url", "interval", "expectedStatus", "expectedBody", "timeout", "confirmationThreshold")
    options = {field: monitor[field] for field in fields}
    options.update(edits)
    updated = client.document(monitor_path(monitor), method="PUT", payload=options, headers=accounts["write"])
    assert updated["id"] == monitor["id"] and updated["created"] == monitor["created"]
    assert updated["heartbeatEndpoint"] == monitor["heartbeatEndpoint"]
    assert updated["interval"] == options["interval"]


def exercise():
    mode.write_text("healthy\n")
    http, heartbeat = state["http"], state["heartbeat"]
    save_monitor(heartbeat, interval=8)
    checkin()
    before_http = observe(http, True)["checks"][0]
    before_heartbeat = observe(heartbeat, True)["checks"][0]
    mode.write_text("down\n")
    save_monitor(http)
    http_down = observe(http, False, before_http["startCheck"], reason=2)
    heartbeat_down = observe(heartbeat, False, before_heartbeat["startCheck"])
    wait_page(False, False, (http_down, heartbeat_down))
    mode.write_text("healthy\n")
    save_monitor(http)
    http_up = observe(http, True, http_down["checks"][0]["startCheck"])
    wait_page(True, False, (heartbeat_down,))
    checkin()
    heartbeat_up = observe(heartbeat, True, heartbeat_down["checks"][0]["startCheck"])
    wait_page(True, True, keep_heartbeat=True)
    save_monitor(heartbeat, interval=86400)
    checkin()
    return {
        "http": [before_http, http_down["checks"][0], http_up["checks"][0]],
        "heartbeat": [before_heartbeat, heartbeat_down["checks"][0], heartbeat_up["checks"][0]],
    }


def verify_history(checks):
    for kind, expected in checks.items():
        completed = history(state[kind])
        assert [check for check in reversed(completed) if check in expected] == expected


if phase == "reference":
    mode.write_text("healthy\n")
    state["org"] = login(accounts["owner"]).document(
        "/api/0/organizations/", 201, method="POST", payload={"name": "Live Status Fixture"})
    state["http"] = make_monitor("GET", "Published HTTP component", 86400,
                                 url="http://127.0.0.1:18082/status-page-live",
                                 expectedStatus=200, expectedBody="Published HTTP service ready", timeout=2)
    state["heartbeat"] = make_monitor("Heartbeat", "Published heartbeat component", 86400)
    state["hidden"] = make_monitor("Heartbeat", "Unpublished worker component", 86400)
    publish(published, (state["http"], state["heartbeat"]), True)
    publish(private, (state["hidden"],), False)
    check_boundaries()
    state["reference"] = exercise()
    verify_history(state["reference"])
    saved.write_text(json.dumps(state))
elif phase == "candidate":
    check_boundaries()
    verify_history(state["reference"])
    state["candidate"] = exercise()
    verify_history(state["candidate"])
    saved.write_text(json.dumps(state))
else:
    check_boundaries()
    verify_history(state["reference"])
    verify_history(state["candidate"])
    wait_page(True, True, keep_heartbeat=True)
    print("Returning GlitchTip read both phases' histories and the original published page.")
