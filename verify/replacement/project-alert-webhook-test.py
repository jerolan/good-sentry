import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, reference_signup


phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_file = Path(scratch) / "catalog.json"
browser = Browser(base)
project = "disposable-alert-receiver"


def grant(actor, *scopes):
    token = actor.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Local notification test", "scopes": list(scopes)})["token"]
    return {"Authorization": "Bearer " + token}


def collection(org, suffix="alerts", slug=project):
    return f"/api/0/projects/{org}/{slug}/{suffix}/"


def setup(actor, name):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    slug = org["slug"]
    actor.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    actor.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST",
                   payload={"name": project, "slug": project, "platform": "go"})
    return org


def create(owner, org, name, recipient, slug=project):
    return owner.document(collection(org, slug=slug), 201, method="POST", payload={
        "name": name, "alertRecipients": [recipient],
    })


def endpoint(org, rule, recipient=None, slug=project):
    path = f"{collection(org, slug=slug)}{rule['id']}/test/"
    if recipient is not None:
        path += f"?recipient_id={recipient}"
    return path


def dsn(state, slug=project):
    keys = collection(state["org"], "keys", slug)
    return browser.document(keys, headers=state["reader"])[0]["dsn"]["public"]


def issue_fixture_project(owner, state, label):
    path = f"/api/0/teams/{state['org']}/triage/projects/"
    slug = owner.document(path, 201, method="POST",
                          payload={"name": label, "slug": label, "platform": "go"})["slug"]
    keys = collection(state["org"], "keys", slug)
    if not owner.document(keys):
        owner.document(keys, 201, method="POST", payload={"name": "Issue notification fixture key"})
    return {"slug": slug, "name": label, "dsn": dsn(state, slug)}


def read_issue(state, selected, event_id):
    path = f"/api/0/projects/{state['org']}/{selected['slug']}/events/{event_id}/"
    for _ in range(30):
        code, body = browser.request(path, (200, 404), headers=state["reader"])
        if code == 200:
            break
        time.sleep(1)
    assert code == 200, "the synthetic SDK event was not visible"
    event = json.loads(body)
    assert event["eventID"] == event_id
    issue_id = str(event["groupID"])
    issue = browser.document(f"/api/0/issues/{issue_id}/", headers=state["reader"])
    return {"event": event_id, "id": int(issue_id), "title": issue["title"], "culprit": issue["culprit"]}


def emit_issue(state, selected, variant, label):
    event_id = subprocess.check_output([os.environ["GOODSENTRY_WEBHOOK_SDK"]], text=True, env={
        **os.environ, "SENTRY_DSN": selected["dsn"], "GOODSENTRY_FIXTURE_VARIANT": variant,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1", "SENTRY_ENVIRONMENT": label,
        "GOODSENTRY_FIXTURE_RELEASE": f"alert-receiver@{label}",
        "GOODSENTRY_FIXTURE_TAGS": json.dumps({"fixture_tag": label, "independent_tag": "omitted",
                                              "server_name": "synthetic-backend"}),
    }).strip()
    return read_issue(state, selected, event_id)


def issue_endpoint(state):
    selected = state["withIssue"]
    rule = selected["rule"]
    return endpoint(state["org"], rule, rule["alertRecipients"][0]["id"], selected["slug"])


def test_batch(state, *, protected=False):
    selected = state["withIssue"]
    batch = selected["batch"]
    path = endpoint(state["org"], batch, slug=selected["slug"])
    browser.request(path, 403, headers=state["reader"], method="POST")
    browser.request(path, 404, headers=state["outside"], method="POST")
    results = browser.document(path, headers=state["writer"], method="POST")
    assert [result["recipientType"] for result in results] == ["webhook", "email", "webhook"]
    assert results[1] == {"recipientType": "email", "status": "skipped", "message": None}
    for result in (results[0], results[2]):
        if protected:
            assert result["status"] == "error" and result["message"]
        else:
            assert result["status"] == "sent" and result["message"] is None
    last = batch["alertRecipients"][-1]["id"]
    assert browser.document(path + f"?recipient_id={last}", headers=state["writer"], method="POST") == [results[2]]
    other = selected["rule"]["alertRecipients"][0]["id"]
    assert browser.document(path + f"?recipient_id={other}", headers=state["writer"], method="POST") == []
    print(f"{phase} checked the whole saved rule, skipped email and selected only its last webhook.")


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
    state = {"org": org, "writer": grant(owner, "project:write"), "reader": grant(owner, "project:read", "event:read"),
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
    selected = issue_fixture_project(owner, state, "alert-project-with-issues")
    first = emit_issue(state, selected, "", "older")
    selected["original"] = emit_issue(state, selected, "alternate", "reference")
    foreign_project = issue_fixture_project(owner, state, "alert-neighbor-project")
    foreign = emit_issue(state, foreign_project, "", "unrelated")
    assert first["id"] < selected["original"]["id"] < foreign["id"]
    selected["rule"] = create(owner, org, "Local receiver with existing issues", {
        "recipientType": "webhook", "url": "http://alert-receiver:8090/accepted",
        "tagsToAdd": ["fixture_tag", "environment", "unreported_tag"],
    }, selected["slug"])
    selected["batch"] = owner.document(collection(org, slug=selected["slug"]), 201, method="POST", payload={
        "name": "Two generic destinations and email", "quantity": 100,
        "alertRecipients": [
            {"recipientType": "webhook", "url": "http://alert-receiver:8090/unavailable", "tagsToAdd": ["fixture_tag"]},
            {"recipientType": "email"},
            {"recipientType": "webhook", "url": "http://alert-receiver:8090/accepted", "tagsToAdd": ["independent_tag"]},
        ],
    })
    state["withIssue"] = selected
    browser.request(endpoint(org, ok, slug=selected["slug"]), 404,
                    headers=state["writer"], method="POST")
    assert browser.document(issue_endpoint(state), headers=state["writer"], method="POST") == [
        {"recipientType": "webhook", "status": "sent", "message": None},
    ]
    test_batch(state)
    state_file.write_text(json.dumps(state))
    print("Pinned reference attempted both authorized generic requests, reported sent for receiver HTTP 204 and 503, and skipped email.")
elif phase in ("protected", "return"):
    state = json.loads(state_file.read_text())
    assert dsn(state) == state["dsn"]
    rules = browser.document(collection(state["org"]), headers=state["reader"])
    assert rules == [state["email"], state["fail"], state["ok"]]
    selected = state["withIssue"]
    assert dsn(state, selected["slug"]) == selected["dsn"]
    assert browser.document(collection(state["org"], slug=selected["slug"]), headers=state["reader"]) == [selected["batch"], selected["rule"]]
    assert read_issue(state, selected, selected["original"]["event"]) == selected["original"]
    if phase == "protected":
        result, = browser.document(endpoint(state["org"], state["ok"]),
                                   headers=state["writer"], method="POST")
        assert result["recipientType"] == "webhook" and result["status"] == "error" and result["message"]
        issue_result, = browser.document(issue_endpoint(state), headers=state["writer"], method="POST")
        assert issue_result["recipientType"] == "webhook" and issue_result["status"] == "error" and issue_result["message"]
        selected["replacement"] = emit_issue(state, selected, "search", "replacement")
        assert selected["replacement"]["id"] > selected["original"]["id"]
        test_batch(state, protected=True)
        # Keep the original single-value case as the default smoke test.
        cases = {
            "single": ([], "replacement"),
            "first": (["second", "replacement"], "second"),
            "reverse": (["older", "replacement"], "older"),
            "repeat": (["aardvark", "replacement", "replacement"], "aardvark"),
            "twice": (["second", "second"], "second"),
            "triple": (["another", "third", "replacement", "another"], "third"),
            "back": (["second", "replacement", "second"], "second"),
        }
        labels, selected["observedLabel"] = cases[os.getenv("GOODSENTRY_WEBHOOK_TAG_CASE", "single")]
        selected["extra"] = []
        for label in labels:
            extra = emit_issue(state, selected, "search", label)
            assert extra["id"] == selected["replacement"]["id"]
            selected["extra"].append(extra)
            print(f"Additional SDK event {extra['event']} with {label} on issue {extra['id']}.")
        events = [selected["replacement"], *selected["extra"]]
        assert len(set(item["event"] for item in events)) == len(events)
        state_file.write_text(json.dumps(state))
        print("The ordinary candidate transport denied the private fixture destination.")
    else:
        for event in [selected["replacement"], *selected["extra"]]:
            assert read_issue(state, selected, event["event"]) == event
        assert browser.document(issue_endpoint(state), headers=state["writer"], method="POST") == [
            {"recipientType": "webhook", "status": "sent", "message": None},
        ]
        test_batch(state)
        print("Returning GlitchTip found the same saved rules and DSN after both manual delivery tests.")
