import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import Browser, reference_signup


phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_file = Path(scratch) / "catalog.json"
browser = Browser(base)
project = "disposable-alert-receiver"


def grant(actor, scope):
    token = actor.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Local notification test", "scopes": [scope]})["token"]
    return {"Authorization": "Bearer " + token}


def collection(org, suffix="alerts"):
    return f"/api/0/projects/{org}/{project}/{suffix}/"


def setup(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    slug = org["slug"]
    actor.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    actor.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST",
                   payload={"name": project, "slug": project, "platform": "go"})
    return org


def create(owner, org, name, recipient):
    return owner.document(collection(org), 201, method="POST", payload={
        "name": name, "alertRecipients": [recipient],
    })


def endpoint(org, rule, recipient=None):
    path = f"{collection(org)}{rule['id']}/test/"
    if recipient is not None:
        path += f"?recipient_id={recipient}"
    return path


def dsn(state):
    return browser.document(collection(state["org"], "keys"), headers=state["reader"])[0]["dsn"]["public"]


if phase == "reference":
    owner, _ = reference_signup(base, "alert-receiver-owner@example.com")
    outsider, _ = reference_signup(base, "alert-receiver-outside@example.com")
    org = setup(owner, "Disposable receiver")["slug"]
    setup(outsider, "Isolated alert receiver")
    ok = create(owner, org, "Local receiver accepts", {
        "recipientType": "webhook", "url": "http://alert-receiver:8090/accepted",
    })
    fail = create(owner, org, "Local receiver returns 503", {
        "recipientType": "webhook", "url": "http://alert-receiver:8090/unavailable",
    })
    email = create(owner, org, "Email shown as skipped", {"recipientType": "email"})
    state = {"org": org, "writer": grant(owner, "project:write"), "reader": grant(owner, "project:read"),
             "outside": grant(outsider, "project:write"), "ok": ok, "fail": fail, "email": email}
    state["dsn"] = dsn(state)
    path = endpoint(org, ok, ok["alertRecipients"][0]["id"])
    browser.request(path, 403, headers=state["reader"], method="POST")
    browser.request(path, 404, headers=state["outside"], method="POST")
    assert browser.document(endpoint(org, ok, fail["alertRecipients"][0]["id"]),
                            headers=state["writer"], method="POST") == []
    assert browser.document(path, headers=state["writer"], method="POST") == [
        {"recipientType": "webhook", "status": "sent", "message": None},
    ]
    failure, = browser.document(endpoint(org, fail), headers=state["writer"], method="POST")
    assert failure == {"recipientType": "webhook", "status": "sent", "message": None}
    assert browser.document(endpoint(org, email), headers=state["writer"], method="POST") == [
        {"recipientType": "email", "status": "skipped", "message": None},
    ]
    state_file.write_text(json.dumps(state))
    print("Pinned reference attempted both authorized generic requests, reported sent for receiver HTTP 204 and 503, and skipped email.")
elif phase in ("protected", "return"):
    state = json.loads(state_file.read_text())
    assert dsn(state) == state["dsn"]
    rules = browser.document(collection(state["org"]), headers=state["reader"])
    assert rules == [state["email"], state["fail"], state["ok"]]
    if phase == "protected":
        result, = browser.document(endpoint(state["org"], state["ok"]),
                                   headers=state["writer"], method="POST")
        assert result["recipientType"] == "webhook" and result["status"] == "error" and result["message"]
        print("The ordinary candidate transport denied the private fixture destination.")
    else:
        print("Returning GlitchTip found the same saved rules and DSN after both manual delivery tests.")
