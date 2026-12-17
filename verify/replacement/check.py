"""Observe each service through its authenticated public interface."""
import base64
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
from hashlib import md5, sha256
import gzip
import html
from http.cookiejar import CookieJar
from math import log10
import json
import os
from pathlib import Path
from quopri import decodestring
import re
from secrets import token_urlsafe
from threading import Barrier
import subprocess
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qs, quote, unquote, urlencode, urlsplit
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener
from uuid import uuid4

import session_check
from reference_admin import AdminForm


phase, base, run, scratch = sys.argv[1:]
assert urlsplit(base).hostname == "127.0.0.1"
run = Path(run)
scratch = Path(scratch)
repo = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(repo / "verify/fixtures"))
from ingest_wire import COMPRESSION_FORMATS, GZIP_DECODED_LIMITS, PLAIN_WIRE_LIMITS, send_ingest
from mixed_sdk_envelope import verify_mixed_sdk_envelopes
cookies = CookieJar()
http = build_opener(ProxyHandler({}), HTTPCookieProcessor(cookies))
project_name = "Synthetic Backend"
project_slug = "synthetic-backend"
expected_message = "goodsentry reference: synthetic backend exception"
expected_frame = "captureSyntheticException"


def response(path, *, payload=None, headers=None, method=None):
    headers = dict(headers or {})
    data = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        headers["Referer"] = base + "/login"
        headers["X-CSRFToken"] = next(
            cookie.value for cookie in cookies if cookie.name == "csrftoken"
        )
        data = json.dumps(payload).encode()
    try:
        with http.open(Request(base + path, data=data, headers=headers, method=method), timeout=3) as reply:
            return reply.status, reply.read().decode()
    except HTTPError as error:
        return error.code, error.read().decode()


def request(path, expected=200, **kwargs):
    status, body = response(path, **kwargs)
    assert status == expected, f"{path}: expected HTTP {expected}, received {status}"
    return body


def wait_for(path, expected):
    for _ in range(60):
        try:
            if response(path)[0] == expected:
                return
        except (URLError, TimeoutError, ConnectionError):
            pass
        time.sleep(1)
    raise AssertionError(f"{path} did not become ready with HTTP {expected}")


def sign_in_reference():
    request("/_allauth/browser/v1/auth/session", 401)
    request("/_allauth/browser/v1/auth/login", payload={
        "email": "reference@example.com",
        "password": (run / "admin-password").read_text().strip(),
    })


def seed_state():
    wait_for("/_health/", 200)
    sign_in_reference()
    org = json.loads(request("/api/0/organizations/", 201, payload={"name": "Replacement"}))["slug"]
    team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "backend"}))["slug"]
    target_team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={
        "slug": "onboarding",
    }))
    projects = {}
    for slug, name in ((project_slug, project_name), ("control", "Control")):
        projects[slug] = json.loads(request(f"/api/0/teams/{org}/{team}/projects/", 201, payload={
            "name": name,
            "slug": slug,
            "platform": "go",
        }))["id"]
    keys = json.loads(request(f"/api/0/projects/{org}/{project_slug}/keys/"))
    dsn = keys[0]["dsn"]["public"]
    assert urlsplit(dsn).path == "/" + str(projects[project_slug])
    token = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["event:read", "project:read", "project:releases", "team:read", "org:read"],
        "label": "replacement verifier",
    }))["token"]
    return {
        "org": org, "projects": projects, "dsn": dsn, "token": token,
        "security_url": keys[0]["dsn"]["security"],
        "onboarding_team": target_team["id"],
    }


def send_exception(state, environment="reference-test", *, variant="", retry="", explicit_default=False, release="", feature_tag="", tags=None, verify_receipt=False, text_probe="", frame_probe="", search_file=""):
    return subprocess.check_output([scratch / "fixture"], text=True, env={
        **os.environ,
        "SENTRY_DSN": state["dsn"],
        "SENTRY_ENVIRONMENT": environment,
        "GOODSENTRY_FIXTURE_VARIANT": variant,
        "GOODSENTRY_FIXTURE_EVENT_ID": retry,
        "GOODSENTRY_FIXTURE_DEFAULT_FINGERPRINT": "1" if explicit_default else "",
        "GOODSENTRY_FIXTURE_RELEASE": release or "",
        "GOODSENTRY_FIXTURE_FEATURE_TAG": feature_tag,
        "GOODSENTRY_FIXTURE_TAGS": json.dumps(tags or {}),
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1" if verify_receipt else "",
        "GOODSENTRY_FIXTURE_TEXT_PROBE": text_probe,
        "GOODSENTRY_FIXTURE_FRAME_PROBE": frame_probe,
        "GOODSENTRY_FIXTURE_SEARCH_FILE": search_file,
        "GOODSENTRY_FIXTURE_NO_RELEASE": "1" if release is None else "",

    }).strip()


def send_legacy_exception(state, *, compressed=True, **fields):
    command = ["python3", repo / "verify/fixtures/legacy_store.py"]
    if compressed:
        command.append("--gzip")
    env = {**os.environ, "SENTRY_DSN": state["dsn"]}
    env.update({f"GOODSENTRY_LEGACY_{name.upper()}": value for name, value in fields.items()})
    return subprocess.check_output(command, text=True, env=env).strip()


def read_glitchtip(state, event_id, slug=project_slug):
    subprocess.run([
        "python3", repo / "verify/reference/assert-event.py", base,
        state["org"], slug, event_id,
    ], check=True, env={**os.environ, "GLITCHTIP_AUTH_TOKEN": state["token"]})
    request(
        f"/api/0/projects/{state['org']}/control/events/{event_id}/",
        404,
        headers={"Authorization": "Bearer " + state["token"]},
    )


def verify_user_summary(state, phase):
    cases = []

    def check(org, fixture, event_id, field):
        root = f"/api/0/projects/{org}/{fixture['slug']}/"
        event = read_project_event_by_path(root, event_id, release_bearer(state["token"]))
        user = event["user"]
        title, secondary = user[field], user.get("id")
        project, issue = str(fixture["id"]), str(event["groupID"])
        cases.append([org, project, issue, event_id, str(event["id"]), title, secondary])
        if phase == "candidate":
            path = f"/projects/{project}/issues/{issue}/events/{event_id}"
            page = request(path, headers=candidate_authorization())
            summary = re.search(r'<div data-event-user>(.*?)</div>', page, re.S)
            assert summary, ("User summary missing", event_id)
            expected = [title] + (["ID: " + secondary] if secondary else [])
            assert [html.unescape(value) for value in re.findall(r'<(?:strong|span)>([^<]*)<', summary[1])] == expected

    for fixture in state["sdk_tag_roundtrip"]:
        for event_id in fixture["extra_records"]:
            check(state["org"], fixture, event_id, "email")
    for fixture in state["network_ip"]:
        if fixture["slug"] in ("network-off-off", "network-on-on"):
            for event_id, transport, _ in fixture["events"]:
                if transport == "envelope":
                    check(fixture["org"], fixture, event_id, "ip_address")
    assert len(cases) == (12 if phase == "reference" else 24)
    if os.environ.get("PLAYWRIGHT_CORE_PATH") and os.environ.get("GOODSENTRY_TEST_CHROMIUM"):
        session = "" if phase == "candidate" else next(c.value for c in cookies if c.name == "sessionid")
        subprocess.run(["node", repo / "verify/replacement/event-user-browser.mjs", phase, base, run],
                       input=json.dumps([session, cases]), text=True, check=True, timeout=120)
    print("User summary", phase, len(cases), flush=True)


def verify_extra_panel(state, phase):
    cases = []
    for fixture in state["sdk_tag_roundtrip"]:
        root = f"/api/0/projects/{state['org']}/{fixture['slug']}/"
        for event_id in fixture["extra_records"]:
            event = read_project_event_by_path(root, event_id, release_bearer(state["token"]))
            expected = event["context"]
            issue = str(event["groupID"])
            project = str(fixture["id"])
            http_request = next(e["data"] for e in event["entries"] if e["type"] == "request")
            cases.append([project, issue, event_id, str(event["id"]), expected, http_request])
            if phase == "candidate":
                path = f"/projects/{project}/issues/{issue}/events/{event_id}"
                page = request(path, headers=candidate_authorization())
                panel = re.search(r'<section [^>]*aria-labelledby="event-extra-heading">(.*?)</section>', page, re.S)
                assert panel, ("Extra panel missing", event_id)
                body = re.search(r'<pre data-request-json[^>]*>(.*?)</pre>', page, re.S)
                assert body, ("Request UI missing", event_id)
                assert json.loads(html.unescape(body[1])) == http_request["data"]
                rows = re.findall(r"<dt>(.*?)</dt><dd[^>]*><code>(.*?)</code></dd>", panel[1], re.S)
                assert {html.unescape(k): json.loads(html.unescape(v)) for k, v in rows} == expected
    if os.environ.get("PLAYWRIGHT_CORE_PATH") and os.environ.get("GOODSENTRY_TEST_CHROMIUM"):
        session = "" if phase == "candidate" else next(c.value for c in cookies if c.name == "sessionid")
        subprocess.run(["node", repo / "verify/replacement/event-extra-browser.mjs", phase, base, run, state["org"]],
                       input=json.dumps([session, cases]), text=True, check=True, timeout=120)
    print("Extra panel", phase, len(cases), flush=True)
    print("Request UI", phase, len(cases), flush=True)


def verify_sdk_panel(state, phase):
    project = str(state["projects"][project_slug])
    cases = []
    keys = ("before",) if phase == "reference" else ("before", "after")
    for key in keys:
        for event_id in (state[key], *state["browser_" + key].values()):
            event = project_event_detail_document(state, event_id)
            sdk = event["sdk"]
            issue = str(event["groupID"])
            cases.append([issue, event_id, str(event["id"]), sdk["name"], sdk["version"]])
            if phase == "candidate":
                path = f"/projects/{project}/issues/{issue}/events/{event_id}"
                page = request(path, headers=candidate_authorization())
                panel = re.search(r'<section [^>]*aria-labelledby="event-sdk-heading">(.*?)</section>', page, re.S)
                assert panel, ("SDK panel missing", event_id)
                assert [html.unescape(v) for v in re.findall(r"<dd[^>]*>(.*?)</dd>", panel[1])] == [sdk["name"], sdk["version"]]
        if phase == "candidate":
            legacy = project_event_detail_document(state, state["legacy_" + key])
            assert not legacy.get("sdk")
            path = f"/projects/{project}/issues/{legacy['groupID']}/events/{legacy['eventID']}"
            assert "event-sdk-heading" not in request(path, headers=candidate_authorization())
    if os.environ.get("PLAYWRIGHT_CORE_PATH") and os.environ.get("GOODSENTRY_TEST_CHROMIUM"):
        session = "" if phase == "candidate" else next(c.value for c in cookies if c.name == "sessionid")
        subprocess.run(["node", repo / "verify/replacement/event-sdk-browser.mjs", phase, base, run,
                        state["org"], project, json.dumps(cases)], input=session, text=True, check=True, timeout=90)
    print("SDK panel", phase, len(cases), flush=True)


def sdk_provenance(state, key):
    event = project_event_detail_document(state, state[key])
    issue = issue_event_detail_document(state, event)
    raw = issue_event_export(state, event)
    sdk, modules = raw.get("sdk") or {}, raw.get("modules") or {}
    print("SDK provenance", key, sdk.get("name"), sdk.get("version"), len(modules),
          len(sdk.get("integrations") or []), len(sdk.get("packages") or []), flush=True)
    assert sdk.get("name") == "sentry.go" and sdk.get("version") == "0.50.0"
    assert sdk.get("integrations") and sdk.get("packages") and modules
    for detail in (event, issue):
        assert detail["sdk"] == sdk and detail["packages"] == modules, "inconsistent SDK provenance"
    return {"sdk": sdk, "modules": modules}


def project_event_detail_document(state, event_id):
    headers = {"Authorization": "Bearer " + state["token"]}
    root = f"/api/0/projects/{state['org']}/{project_slug}/events/"
    event = json.loads(request(root + event_id + "/", headers=headers))
    assert event["eventID"] == event_id
    assert event == json.loads(request(root + event["id"] + "/", headers=headers))
    return event


def read_project_event_by_path(root, event_id, reader):
    for attempt in range(40):
        status, raw = session_check.Browser(base).request(root + "events/" + event_id + "/", (200, 404), headers=reader)
        if status == 200:
            outcome = json.loads(raw)
            assert outcome["eventID"] == event_id
            return outcome
        if attempt == 39:
            raise AssertionError("The grouping fixture could not read its SDK occurrence")
        time.sleep(1)


def seed_hash_removal(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Grouping Identity Removal", "slug": "grouping-identity-removal", "platform": "python",
    }))
    root = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    actor = json.loads(request("/api/0/api-tokens/", 201, payload={
        "label": "Grouping removal writer", "scopes": ["event:admin"],
    }))
    dsn = key["dsn"]["public"]
    parameters = {"fingerprint": '["permanent-hash-removal-fixture"]'}
    old_id = send_legacy_exception({"dsn": dsn}, **parameters)
    reader = {"Authorization": "Bearer " + state["token"]}
    old = read_project_event_by_path(root, old_id, reader)
    raw = issue_event_export(state, old)
    remove, = raw["hashes"]
    path = f"/api/0/organizations/{organization}/issues/{old['groupID']}/hashes/"
    rows = json.loads(request(path, headers=reader))
    assert {row["id"] for row in rows} == {remove}
    state["hash_remove"] = {"root": root, "key": key, "old": old, "raw": raw,
                            "hash": remove, "path": path, "parameters": parameters,
                            "admin": {"Authorization": "Bearer " + actor["token"]}}


def verify_hash_removal_in_candidate(state):
    fixture = state["hash_remove"]
    reader = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    route = fixture["path"] + "?id=" + fixture["hash"]
    client.request(route, 403, method="DELETE", headers=reader)
    assert [row["id"] for row in client.document(fixture["path"], headers=reader)] == [fixture["hash"]]
    for _ in range(2):
        _, body = client.request(route, 202, method="DELETE", headers=fixture["admin"])
        assert body == ""
    assert client.document(fixture["path"], headers=reader) == []
    assert issue_event_export(state, fixture["old"]) == fixture["raw"]
    next_id = send_legacy_exception({"dsn": fixture["key"]["dsn"]["public"]}, **fixture["parameters"])
    event = read_project_event_by_path(fixture["root"], next_id, reader)
    assert event["groupID"] != fixture["old"]["groupID"]
    fixture["new"] = event
    new_path = f"/api/0/organizations/{state['org']}/issues/{event['groupID']}/hashes/"
    row, = client.document(new_path, headers=reader)
    assert row["id"] == fixture["hash"] and row["latestEvent"]["eventID"] == next_id
    fixture["new_path"] = new_path
    print("GoodSentry removed only the grouping hash and put the next matching capture in a different issue.")


def verify_hash_removal_on_return(state):
    fixture = state["hash_remove"]
    reader = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    assert client.document(fixture["path"], headers=reader) == []
    assert issue_event_export(state, fixture["old"]) == fixture["raw"]
    event = fixture["new"]
    row, = client.document(fixture["new_path"], headers=reader)
    assert row["id"] == fixture["hash"] and row["latestEvent"]["eventID"] == event["eventID"]
    key, = client.document(fixture["root"] + "keys/", headers=reader)
    assert key["id"] == fixture["key"]["id"] and key["dsn"]["public"] == fixture["key"]["dsn"]["public"]
    print("Returning GlitchTip read the retained event, removed mapping and new issue on the original DSN.")


def seed_project_bulk_status(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Selected Project Issue Status", "slug": "selected-project-issue-status", "platform": "python",
    }))
    path = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(path + "keys/"))
    writer = json.loads(request("/api/0/api-tokens/", 201, payload={
        "label": "Selected project status writer", "scopes": ["event:write"],
    }))
    reader = {"Authorization": "Bearer " + state["token"]}
    dsn = key["dsn"]["public"]
    records = []
    for label in ("left", "right", "unselected"):
        fingerprint = json.dumps(["selected-project-bulk-status-" + label])
        event = send_legacy_exception({"dsn": dsn}, fingerprint=fingerprint)
        document = read_project_event_by_path(path, event, reader)
        issue_path = f"/api/0/organizations/{organization}/issues/{document['groupID']}/"
        current = json.loads(request(issue_path, headers=reader))
        assert current["status"] == "unresolved"
        records.append({"id": project["id"], "issue": document["groupID"], "event": event,
                        "path": issue_path, "fingerprint": fingerprint})
    state["project_bulk_status"] = {"root": path, "key": key, "records": records,
                                    "writer": {"Authorization": "Bearer " + writer["token"]}}


def verify_project_bulk_status_in_candidate(state):
    fixture = state["project_bulk_status"]
    reader = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    left, right, unselected = fixture["records"]
    route = fixture["root"] + "issues/?" + urlencode([("id", left["issue"]), ("id", right["issue"])])
    client.request(route, 403, method="PUT", payload={"status": "ignored"}, headers=reader)
    for record in fixture["records"]:
        candidate_status_page(record, "unresolved", 1)
    unused_filter = client.document(route + "&status=resolved", method="PUT", payload={"status": "ignored"},
                                    headers=fixture["writer"])
    assert unused_filter["status"] == "ignored"
    for record in fixture["records"]:
        candidate_status_page(record, "unresolved", 1)
    for status, expected in (("muted", "ignored"), ("resolved", "resolved")):
        document = client.document(route, method="PUT", payload={"status": status}, headers=fixture["writer"])
        assert document == {"status": expected, "status_details": None, "merge": None, "assigned_to": None}
        candidate_status_page(left, expected, 1)
        candidate_status_page(right, expected, 1)
    candidate_status_page(unselected, "unresolved", 1)
    new_id = send_legacy_exception({"dsn": fixture["key"]["dsn"]["public"]}, fingerprint=left["fingerprint"])
    event = read_project_event_by_path(fixture["root"], new_id, reader)
    assert event["groupID"] == left["issue"]
    candidate_status_page(left, "unresolved", 2)
    candidate_status_page(right, "resolved", 1)
    fixture["new"] = event
    print("GoodSentry changed the selected project issues and reopened only the one with a matching new capture.")


def verify_project_bulk_status_on_return(state):
    fixture = state["project_bulk_status"]
    reader = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    for record, status in zip(fixture["records"], ("unresolved", "resolved", "unresolved"), strict=True):
        assert client.document(record["path"], headers=reader)["status"] == status
        assert read_project_event_by_path(fixture["root"], record["event"], reader)["groupID"] == record["issue"]
    new = fixture["new"]
    assert read_project_event_by_path(fixture["root"], new["eventID"], reader)["groupID"] == new["groupID"]
    key, = client.document(fixture["root"] + "keys/", headers=reader)
    assert key["id"] == fixture["key"]["id"] and key["dsn"]["public"] == fixture["key"]["dsn"]["public"]
    print("Returning GlitchTip read selected and retained issue statuses and the recurring event on the original DSN.")


def seed_project_status_selection(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Default Project Status Selection", "slug": "default-project-status-selection", "platform": "python",
    }))
    root = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    reader = {"Authorization": "Bearer " + state["token"]}
    writer = state["project_bulk_status"]["writer"]
    records = []
    for label, status in (("a", "unresolved"), ("b", "resolved"), ("c", "ignored")):
        fingerprint = json.dumps(["default-project-status-selection-" + label])
        event = send_legacy_exception({"dsn": key["dsn"]["public"]}, fingerprint=fingerprint)
        document = read_project_event_by_path(root, event, reader)
        issue = document["groupID"]
        path = f"/api/0/organizations/{organization}/issues/{issue}/"
        if status != "unresolved":
            result = json.loads(request(root + "issues/?" + urlencode({"id": issue}), method="PUT",
                                        payload={"status": status}, headers=writer))
            assert result["status"] == status
        assert json.loads(request(path, headers=reader))["status"] == status
        records.append({"id": project["id"], "issue": issue, "event": event, "path": path,
                        "fingerprint": fingerprint})
    state["project_status_selection"] = {"root": root, "key": key, "records": records}


def verify_project_status_selection_in_candidate(state):
    fixture = state["project_status_selection"]
    reader = {"Authorization": "Bearer " + state["token"]}
    writer = state["project_bulk_status"]["writer"]
    client = session_check.Browser(base)
    alpha, beta, gamma = fixture["records"]
    route = fixture["root"] + "issues/"
    for record, status in zip(fixture["records"], ("unresolved", "resolved", "ignored"), strict=True):
        candidate_status_page(record, status, 1)
    client.request(route + "?id=", 422, method="PUT", payload={"status": "resolved"}, headers=writer)
    client.request(route + "?id=%xx", 422, method="PUT", payload={"status": "resolved"}, headers=writer)
    candidate_status_page(alpha, "unresolved", 1)
    assert client.document(route, method="PUT", payload={"status": "resolved"}, headers=writer)["status"] == "resolved"
    candidate_status_page(alpha, "resolved", 1)
    candidate_status_page(beta, "resolved", 1)
    candidate_status_page(gamma, "ignored", 1)
    assert client.document(route + "?status=muted", method="PUT", payload={"status": "unresolved"},
                           headers=writer)["status"] == "unresolved"
    candidate_status_page(alpha, "resolved", 1)
    candidate_status_page(beta, "resolved", 1)
    candidate_status_page(gamma, "unresolved", 1)
    new = send_legacy_exception({"dsn": fixture["key"]["dsn"]["public"]}, fingerprint=alpha["fingerprint"])
    event = read_project_event_by_path(fixture["root"], new, reader)
    assert event["groupID"] == alpha["issue"]
    candidate_status_page(alpha, "unresolved", 2)
    candidate_status_page(beta, "resolved", 1)
    fixture["new"] = event
    print("GoodSentry applied default unresolved and prior-status selection to their matching project issues.")


def verify_project_status_selection_on_return(state):
    fixture = state["project_status_selection"]
    reader = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    for record, status in zip(fixture["records"], ("unresolved", "resolved", "unresolved"), strict=True):
        assert client.document(record["path"], headers=reader)["status"] == status
        assert read_project_event_by_path(fixture["root"], record["event"], reader)["groupID"] == record["issue"]
    new = fixture["new"]
    assert read_project_event_by_path(fixture["root"], new["eventID"], reader)["groupID"] == new["groupID"]
    key, = client.document(fixture["root"] + "keys/", headers=reader)
    assert key["id"] == fixture["key"]["id"] and key["dsn"]["public"] == fixture["key"]["dsn"]["public"]
    print("Returning GlitchTip read the default and filtered project status results and recurrence on the original DSN.")


def issue_grouping_hashes(state, event, exported):
    headers = {"Authorization": "Bearer " + state["token"]}
    route = f"/api/0/organizations/{state['org']}/issues/{event['groupID']}/hashes/"
    rows = json.loads(request(route + "?limit=100", headers=headers))
    expected = set(exported["hashes"])
    matching = [row for row in rows if row["id"] in expected]
    assert {row["id"] for row in matching} == expected
    assert all(str(row["latestEvent"]["projectID"]) == str(event["projectID"])
               for row in matching)
    return matching


def issue_event_export(state, event):
    headers = {"Authorization": "Bearer " + state["token"]}
    root = f"/api/0/organizations/{state['org']}/issues/{event['groupID']}/events/"
    payload = json.loads(request(root + event["eventID"] + "/json/", headers=headers))
    assert payload["event_id"] == event["eventID"] and payload["datetime"] == event["dateCreated"]
    assert payload == json.loads(request(root + event["id"] + "/json/", headers=headers))
    return payload


def issue_event_list_row(state, event):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/issues/{event['groupID']}/events/?limit=100"
    rows = json.loads(request(f"/api/0/organizations/{state['org']}" + path, headers=headers))
    assert rows == json.loads(request("/api/0" + path, headers=headers))
    match, = [row for row in rows if row["id"] == event["id"]]
    assert match["event_id"] == event["eventID"] and match["group_id"] == event["groupID"]
    assert match["date_created"] == event["dateCreated"] and match["date_received"] == event["dateReceived"]
    return match


def issue_event_detail_document(state, project_event):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/issues/{project_event['groupID']}/events/"
    bare = "/api/0" + path
    scoped = f"/api/0/organizations/{state['org']}" + path
    found = json.loads(request(scoped + project_event["eventID"] + "/", headers=headers))
    assert found["eventID"] == project_event["eventID"] and found["id"] == project_event["id"]
    assert found == json.loads(request(bare + found["id"] + "/", headers=headers))
    return found


def issue_latest_event_document(state, issue):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/issues/{issue}/events/latest/"
    scoped = json.loads(request(f"/api/0/organizations/{state['org']}" + path, headers=headers))
    assert scoped["groupID"] == issue and scoped["nextEventID"] is None
    assert scoped == json.loads(request("/api/0" + path, headers=headers))
    return scoped


def project_event_list_matches_detail(state, event):
    headers = {"Authorization": "Bearer " + state["token"]}
    root = f"/api/0/projects/{state['org']}/{project_slug}/events/"
    listed = json.loads(request(root + "?limit=100", headers=headers))
    actual, = [row for row in listed if row["id"] == event["id"]]
    expected = {name: value for name, value in event.items()
                if name not in ("userReport", "previousEventID", "nextEventID")}
    assert actual == expected


def send_browser_events(state, marker):
    return json.loads(subprocess.check_output([
        "python3", "-B", repo / "verify/fixtures/browser_sdk.py", marker,
    ], text=True, env={**os.environ, "SENTRY_DSN": state["dsn"]}, timeout=65))


def check_web_contexts(state, project, issue, exported, kind):
    sdk = exported.get("sdk") or {}
    print("Browser SDK metadata", kind, sdk.get("name"), sdk.get("version"),
          len(sdk.get("integrations") or []), len(sdk.get("packages") or []), flush=True)
    assert sdk.get("name") and sdk.get("version") == "11.7.0"
    assert sdk.get("integrations") and sdk.get("packages")
    assert sdk == project["sdk"] == issue["sdk"]
    assert sdk == state.setdefault("browser_sdk_metadata", {}).setdefault(kind, sdk)

    expected = {
        "secondary": {"type": "device", "model": "External", "online": False},
        "upstream": {"type": "response", "status_code": 204},
        "checkout": {"type": "flow", "test_field": "keep", "items": [3, False]},
        "device": {"type": "device", "model": "Example", "memory_size": 8192,
                   "charging": False, "battery_level": 38.5},
        "os": {"type": "os", "name": "ExampleOS", "kernel_version": "1.3", "rooted": False},
        "runtime": {"type": "runtime", "name": "ExampleRuntime", "version": "3.2", "raw_description": "sample"},
        "trace": {"type": "trace", "trace_id": "51acbe209c9a4bf8a00f1c055711daae", "span_id": "89f93b4c5031ad27",
                  "parent_span_id": "c930fd96514a769a", "op": "ui.click", "origin": "manual",
                  "exclusive_time": 12.5, "client_sample_rate": 0.25,
                  "tags": [["view", "details"]] if kind == "message" else {"view": "details"}},
        "browser": {"type": "browser", "name": "Test Browser", "version": "14.2"},
        "app": {"type": "app", "app_name": "Event Viewer", "app_version": "1.3",
                "app_build": "702", "app_memory": 4096, "in_foreground": False},
        "workflow": {"name": "checkout", "steps": [2, False, {"label": "review"}]},
        "gpu": {"type": "gpu", "name": "Local Adapter", "memory_size": 512,
                "max_texture_size": 8192, "supports_ray_tracing": False, "supports_compute_shaders": True},
        "culture": {"type": "culture", "locale": "es-MX", "timezone": "America/Mexico_City",
                    "is_24_hour_format": True},
        "state": {"type": "state", "state": {"page": "summary", "items": [3, 8]}},
        "cloud_resource": {"type": "cloud_resource", "cloud": {"region": "local"}, "host": {"name": "fixture"}},
        "response": {"type": "response", "status_code": 202},
        "replay": {"type": "replay", "replay_id": "431ad4e125ce41439958afd53fe17b30"},
    }
    if kind == "message":
        # A mismatched scalar preserves the whole context, including extra fields.
        expected["replay"] = {"type": "browser", "name": "Embedded", "version": "1"}
        expected["browser"].update(version=14.2, channel="fixture")
        expected["app"].update(app_build=702, app_memory="4096", in_foreground="false", marker="local")
        expected["gpu"].update(memory_size="512", max_texture_size="8192", supports_ray_tracing=0,
                               supports_compute_shaders="true", test_field="omit")
        expected["response"].update(status_code="202", test_field="omit")
    assert project["eventID"] == issue["eventID"] == exported["event_id"]
    for label, document in (("project", project), ("issue", issue), ("json", exported)):
        for key, value in expected.items():
            actual = document["contexts"][key]
            assert actual == value, (label, key)
            for field, expected_value in value.items():
                assert type(actual[field]) is type(expected_value), (label, key, field)


def expect_browser_context(context, breadcrumb_message, breadcrumb_data, scrubbed):
    email = "[Filtered]" if scrubbed else "é@exemple.test"
    assert context["step"] == "browser capture"
    assert context["authToken"] == ("[Filtered]" if scrubbed else "fixture-context-marker")
    assert context["safe_token"] == "sample-visible"
    assert context["pipeline"] == [
        7, True, None, {"password": "[Filtered]" if scrubbed else "fixture-nested-marker", "label": email},
    ], context["pipeline"]
    assert breadcrumb_message == f"before browser capture {email}"
    assert breadcrumb_data == {
        "step": 1, "pairs": [["csrf", "[Filtered]" if scrubbed else "fixture-pair-marker"], ["route", "sample-route"]],
    }


def read_browser_context_html(page, scrubbed):
    context = re.search(r'<dt>parity_fixture</dt><dd class="break"><code>(.*?)</code>', page, re.S)
    crumb = re.search(r'<strong>parity</strong>\s*([^<]+?)\s*<code class="break">(.*?)</code>', page, re.S)
    assert context and crumb, "Browser occurrence omitted its context or breadcrumb data"
    expect_browser_context(json.loads(context[1]), crumb[1].strip(), json.loads(crumb[2]), scrubbed)


def read_browser_reference(state, ids, marker, slug=project_slug, scrubbed=True):
    org = state["org"]
    headers = {"Authorization": "Bearer " + state["token"]}
    for kind, event_id in ids.items():
        path = f"/api/0/projects/{org}/{slug}/events/{event_id}/"
        for _ in range(30):
            status, body = response(path, headers=headers)
            if status == 200:
                break
            assert status == 404, f"Browser event read returned {status}"
            time.sleep(1)
        assert status == 200, f"Missing browser SDK {kind} {event_id}"
        detail = json.loads(body)
        assert detail["eventID"] == event_id
        check_web_contexts(state, detail, issue_event_detail_document(state, detail), issue_event_export(state, detail), kind)
        entries = {entry["type"]: entry["data"] for entry in detail["entries"]}
        text = f"goodsentry browser {kind} {marker} " + ("[Filtered]" if scrubbed else "é@exemple.test")
        if kind == "exception":
            exceptions = entries["exception"]["values"]
            value = next(item for item in exceptions if item["value"] == text)
            assert any("captureBrowserFixtureException" in (frame.get("function") or "")
                       for frame in value["stacktrace"]["frames"])
        else:
            assert entries["message"]["formatted"] == text
        crumb = next(item for item in entries["breadcrumbs"]["values"] if item["category"] == "parity")
        expect_browser_context(detail["contexts"]["parity_fixture"], crumb["message"], crumb["data"], scrubbed)
        request(f"/api/0/projects/{org}/control/events/{event_id}/", 404, headers=headers)
        print(f"GlitchTip browser SDK {marker} {kind}: {event_id}")


report_modes = ("legacy", "modern", "embed")


def send_reports(state, marker):
    reports = {}
    for mode in report_modes:
        event_id = send_exception(state)
        if marker == "reference":
            read_glitchtip(state, event_id)
        else:
            read_candidate(state, event_id)
        subprocess.run([
            "python3", "-B", repo / "verify/fixtures/feedback_submit.py", mode, event_id, marker,
        ], check=True, timeout=15, env={**os.environ, "SENTRY_DSN": state["dsn"]})
        reports[mode] = event_id
    return reports


def read_reference_reports(state, events, marker):
    org = state["org"]
    headers = {"Authorization": "Bearer " + state["token"]}
    for mode, event_id in events.items():
        detail = json.loads(request(
            f"/api/0/projects/{org}/{project_slug}/events/{event_id}/", headers=headers,
        ))
        issue = detail["groupID"]
        path = f"/api/0/organizations/{org}/issues/{issue}/user-reports/"
        expected = f"goodsentry feedback {marker} {mode}"
        for _ in range(30):
            reports = json.loads(request(path, headers=headers))
            report = next((r for r in reports if r["event"]["eventId"] == event_id and r["comments"] == expected), None)
            if report is not None:
                break
            time.sleep(1)
        assert report, f"Missing {mode} feedback for {event_id}"
        assert report["name"] == "Local Reporter" and report["email"] == "reporter@example.com"
        print(f"GlitchTip feedback {marker} {mode}: {event_id}")


def send_csp_report(state, marker, directive=""):
    subprocess.run(
        ["python3", repo / "verify/fixtures/csp_report.py", marker],
        check=True, env={**os.environ, "CSP_REPORT_URL": state["security_url"],
                         "GOODSENTRY_CSP_POLICY_FIXTURE": "1" if directive else "",
                         "GOODSENTRY_CSP_POLICY_DIRECTIVE": directive},
    )


def csp_title(marker):
    return f"Blocked 'style-elem' from '{marker}.assets.example.test'"


def read_glitchtip_csp(state, marker, slug=project_slug):
    org = state["org"]
    headers = {"Authorization": "Bearer " + state["token"]}
    prefix = f"/api/0/projects/{org}"
    for _ in range(30):
        issues = json.loads(request(f"{prefix}/{slug}/issues/", headers=headers))
        issue = next((item for item in issues if item["title"] == csp_title(marker)), None)
        if issue:
            break
        time.sleep(1)
    assert issue, f"CSP issue not found for {marker}"
    assert issue["type"] == "csp", f"Unexpected CSP issue type {issue['type']!r}"
    details = json.loads(request(
        f"/api/0/organizations/{org}/issues/{issue['id']}/events/latest/", headers=headers,
    ))
    assert details["culprit"] == "style-src-elem", f"Unexpected CSP event culprit {details['culprit']!r}"
    report = next(entry["data"] for entry in details["entries"] if entry["type"] == "csp")
    assert report["document_uri"] == f"https://app.example.test/csp/{marker}"
    assert report["blocked_uri"] == f"https://{marker}.assets.example.test/theme.css"
    assert report["effective_directive"] == "style-src-elem"
    assert report["disposition"] == "report" and report["status_code"] == 200
    event_id = details["eventID"]
    request(f"{prefix}/control/events/{event_id}/", 404, headers=headers)
    print(f"GlitchTip CSP {marker}: issue {issue['id']}, event {event_id}")
    return event_id


def candidate_authorization():
    password = next(
        row.split("=", 1)[1]
        for row in (run / "compose.env").read_text().splitlines()
        if row.startswith("REFERENCE_SECRET_KEY=")
    )
    return {"Authorization": "Basic " + base64.b64encode(f"replacement:{password}".encode()).decode()}


def read_candidate(state, event_id=None, csp_marker=None, browser_kind=None, browser_marker=None, report=None, name=project_name, environment=None):
    headers = candidate_authorization()
    project = f"/projects/{state['projects'][project_slug]}"
    home = request("/", headers=headers)
    assert project in home and name in home, "Source project missing from GoodSentry"
    project_page = request(project, headers=headers)
    assert state["dsn"] in html.unescape(project_page), "Source DSN changed in GoodSentry"
    issue_paths = set(re.findall(r'href="(' + re.escape(project) + r'/issues/[0-9]+)"', project_page))
    for issue in sorted(issue_paths):
        issue_body = html.unescape(request(issue, headers=headers))
        if csp_marker:
            if csp_title(csp_marker) not in issue_body:
                continue
            match = re.search(re.escape(issue) + r"/events/([0-9a-f]{32})", issue_body)
            assert match, "CSP issue has no linked event"
            event_id = match.group(1)
        event_path = f"{issue}/events/{event_id}"
        if event_path not in issue_body:
            continue
        event_page = html.unescape(request(event_path, headers=headers))
        if environment:
            assert re.search(r"<dt>Environment</dt>\s*<dd>" + re.escape(environment) + r"</dd>", event_page), (
                f"Environment {environment} is missing from the occurrence"
            )
        if report:
            reports = re.findall(r'<article class="user-report">(.*?)</article>', issue_body, flags=re.DOTALL)
            entry = next((item for item in reports if report in item and f'href="{event_path}"' in item), None)
            assert entry, f"Missing linked feedback for {event_id}"
            assert "Local Reporter" in entry and "reporter@example.com" in entry
        if csp_marker:
            assert csp_title(csp_marker) in event_page
            assert f"https://app.example.test/csp/{csp_marker}" in event_page
            assert f"https://{csp_marker}.assets.example.test/theme.css" in event_page
            assert "style-src-elem" in event_page and "report" in event_page
        elif browser_kind:
            assert f"goodsentry browser {browser_kind} {browser_marker} [Filtered]" in event_page
            assert "parity_fixture" in event_page and "browser capture" in event_page
            read_browser_context_html(event_page, scrubbed=True)
            if browser_kind == "exception":
                assert "captureBrowserFixtureException" in event_page
        else:
            assert expected_message in event_page and expected_frame in event_page
        control = project.replace(str(state["projects"][project_slug]), str(state["projects"]["control"]))
        request(event_path.replace(project, control, 1), 404, headers=headers)
        if csp_marker:
            print(f"GoodSentry CSP {csp_marker}: event {event_id}")
        elif browser_kind:
            print(f"GoodSentry browser SDK {browser_marker} {browser_kind}: {event_id}")
        else:
            print(f"GoodSentry preserved project {project_slug}, event {event_id}, exception and named frame.")
        return event_id
    raise AssertionError(f"Project occurrence {event_id} missing from GoodSentry")


def onboard_project(state):
    headers = candidate_authorization()
    listing = html.unescape(request("/", headers=headers))
    assert re.search(r'name="team_id"', listing), "Shared project onboarding was unavailable"
    assert "onboarding" in listing, "Reference team is absent from the selector"

    form = urlencode({
        "name": "Onboarded Service",
        "team_id": state["onboarding_team"],
        "slug": "onboarded-service",
        "platform": "go",
    }).encode()
    with http.open(Request(base + "/projects", data=form, headers=headers), timeout=5) as reply:
        assert reply.status == 200
        location = urlsplit(reply.geturl()).path
        assert re.fullmatch(r"/projects/[1-9][0-9]*", location)
        detail = html.unescape(reply.read().decode())
    assert "Onboarded Service" in detail and "onboarding" in detail
    candidate_id = location.rsplit("/", 1)[1]
    match = re.search(r"http://[a-f0-9]{32}@127[.]0[.]0[.]1:[0-9]+/" + candidate_id, detail)
    assert match, "New project did not expose a DSN"
    dsn = match.group(0)
    project_state = {**state, "dsn": dsn, "projects": {**state["projects"], project_slug: candidate_id}}
    event_id = send_exception(project_state)
    read_candidate(project_state, event_id, name="Onboarded Service")
    return {"id": candidate_id, "dsn": dsn, "event_id": event_id}


def read_onboarded_reference(state):
    org = state["org"]
    created = state["onboarded"]
    headers = {"Authorization": "Bearer " + state["token"]}
    listing = json.loads(request(f"/api/0/teams/{org}/onboarding/projects/", headers=headers))
    project = next((p for p in listing if p["slug"] == "onboarded-service"), None)
    assert project and str(project["id"]) == created["id"], "Project was not present in the selected team in GlitchTip"
    assert project["platform"] == "go"
    keys = json.loads(request(f"/api/0/projects/{org}/onboarded-service/keys/", headers=headers))
    assert any(key["dsn"]["public"] == created["dsn"] for key in keys)
    read_glitchtip(state, created["event_id"], "onboarded-service")
    print(f"GlitchTip read onboarded project {created['id']} in team onboarding")



def rotation_endpoint(state):
    return f"/api/0/projects/{state['org']}/key-rotation/keys/"


def key_state(state, dsn):
    return {**state, "dsn": dsn, "projects": {**state["projects"], project_slug: state["rotation_id"]}}


def rejected_key(dsn):
    parsed = urlsplit(dsn)
    assert parsed.hostname == "127.0.0.1"
    event_id = uuid4().hex
    payload = json.dumps({"event_id": event_id, "message": "Revoked test DSN"}).encode()
    headers = {"Content-Type": "application/json", "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={parsed.username}"}
    try:
        with http.open(Request(base + f"/api{parsed.path}/store/", data=payload, headers=headers), timeout=5) as reply:
            raise AssertionError(f"A revoked DSN received HTTP {reply.status}")
    except HTTPError as error:
        assert error.code in (401, 403), f"A revoked DSN received HTTP {error.code}"
        print(f"Revoked DSN rejected with HTTP {error.code}")
    return event_id


def seed_rotation(state):
    result = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": "Key Rotation", "slug": "key-rotation", "platform": "go",
    }))
    state["rotation_id"] = result["id"]
    endpoint = rotation_endpoint(state)
    old = json.loads(request(endpoint))[0]
    second = json.loads(request(endpoint, 201, payload={"name": "Reference overlap"}))
    disposable = json.loads(request(endpoint, 201, payload={"name": "Reference revoked"}))
    assert len(json.loads(request(endpoint))) == 3
    for key in (old, second):
        event_id = send_exception(key_state(state, key["dsn"]["public"]))
        read_glitchtip(state, event_id, "key-rotation")
    bearer = {"Authorization": "Bearer " + state["key_token"]}
    request(endpoint + disposable["id"] + "/", 204, headers=bearer, method="DELETE")
    assert len(json.loads(request(endpoint))) == 2
    revoked_id = rejected_key(disposable["dsn"]["public"])
    request(f"/api/0/projects/{state['org']}/key-rotation/events/{revoked_id}/", 404, headers=bearer)
    state["key_initial"] = old["dsn"]["public"]
    state["key_reference"] = second["dsn"]["public"]
    state["key_revoked_reference"] = disposable["dsn"]["public"]


def rotate_in_candidate(state):
    path = f"/projects/{state['rotation_id']}"
    headers = candidate_authorization()
    detail = html.unescape(request(path, headers=headers))
    assert state["key_reference"] in detail, "The shared portal did not show a second active project key"
    assert state["key_initial"] in detail
    assert state["key_revoked_reference"] not in detail
    rejected_key(state["key_revoked_reference"])

    with http.open(Request(base + path + "/keys", data=urlencode({"name": "Candidate replacement"}).encode(), headers=headers), timeout=5) as reply:
        detail = html.unescape(reply.read().decode())
    dsns = set(re.findall(r"http://[a-f0-9]{32}@127[.]0[.]0[.]1:[0-9]+/" + str(state["rotation_id"]) + r"(?![0-9])", detail))
    added = dsns - {state["key_initial"], state["key_reference"]}
    assert len(dsns) == 3 and len(added) == 1
    state["key_candidate"] = added.pop()
    for dsn in (state["key_initial"], state["key_candidate"]):
        project = key_state(state, dsn)
        read_candidate(project, send_exception(project), name="Key Rotation")

    initial_block = next(block for block in re.findall(r'<div class="project-key">(.*?)</div>', detail, re.S)
                         if state["key_initial"] in block)
    removal = re.search(r'action="([^"]+/revoke)"', initial_block).group(1)
    with http.open(Request(base + removal, data=b"", headers=headers), timeout=5) as reply:
        detail = html.unescape(reply.read().decode())
    assert state["key_initial"] not in detail and state["key_reference"] in detail and state["key_candidate"] in detail
    rejected_key(state["key_initial"])
    state["key_candidate_event"] = send_exception(key_state(state, state["key_candidate"]))
    read_candidate(key_state(state, state["key_candidate"]), state["key_candidate_event"], name="Key Rotation")


def verify_rotation_on_return(state):
    headers = {"Authorization": "Bearer " + state["token"]}
    keys = json.loads(request(rotation_endpoint(state), headers=headers))
    actual = {key["dsn"]["public"] for key in keys}
    assert actual == {state["key_reference"], state["key_candidate"]}
    assert any(key["label"] == "Candidate replacement" for key in keys)
    revoked_id = rejected_key(state["key_initial"])
    request(f"/api/0/projects/{state['org']}/key-rotation/events/{revoked_id}/", 404, headers=headers)
    read_glitchtip(state, state["key_candidate_event"], "key-rotation")
    read_glitchtip(state, send_exception(key_state(state, state["key_reference"])), "key-rotation")
    read_glitchtip(state, send_exception(key_state(state, state["key_candidate"])), "key-rotation")
    print("Key overlap and revocation survived replacement on the same project.")



def reference_environment_path(state, slug=project_slug):
    return f"/api/0/projects/{state['org']}/{slug}/environments/"


def observed_reference_environments(state, visibility, slug=project_slug):
    endpoint = reference_environment_path(state, slug)
    headers = {"Authorization": "Bearer " + state["token"]}
    data = json.loads(request(endpoint + "?visibility=" + visibility, headers=headers))
    return {item["name"]: item["isHidden"] for item in data}


def read_reference_environment_event(state, event_id, environment):
    headers = {"Authorization": "Bearer " + state["token"]}
    endpoint = f"/api/0/projects/{state['org']}/{project_slug}/events/{event_id}/"
    detail = json.loads(request(endpoint, headers=headers))
    assert {"key": "environment", "value": environment} in detail["tags"]


def verify_project_environments(state, phase):
    if phase == "reference":
        org = json.loads(request("/api/0/organizations/", 201, payload={"name": "Project environments"}))
        slug = org["slug"]
        team = json.loads(request(f"/api/0/organizations/{slug}/teams/", 201, payload={"slug": "orchard"}))
        fixture = state["project_env"] = {"org": slug, "id": org["id"]}
        for name in ("east", "west"):
            project = ingest_fixture_project(slug, team["slug"], name)
            for environment in (("qa", "beta", "stage") if name == "east" else ("qa",)):
                event_id = send_exception(project, environment)
                check_environment_tag(project, event_id, environment, state["token"])
    fixture = state["project_env"]
    root = reference_environment_path(fixture, "east")
    control = reference_environment_path(fixture, "west")
    numeric = root.replace("/" + fixture["org"] + "/", "/" + str(fixture["id"]) + "/")
    reader, writer = state["token"], state["key_token"]
    client = session_check.Browser(base)
    viewer = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, phase)

    def update(name, body, status=200, token=writer):
        return client.document(root + name + "/", status, method="PUT", payload=body, headers=release_bearer(token))

    def verify_lists(rows):
        for visibility in ("all", "hidden", "visible", ""):
            suffix = "?visibility=" + visibility if visibility else ""
            expected = [r for r in rows if visibility == "all" or r["isHidden"] == (visibility == "hidden")]
            page, links, count = read_catalog_page(root + suffix, reader)
            assert page == expected and count == len(expected) and not any(links.values())
            assert viewer.document(numeric + suffix) == expected
        assert read_catalog_page(control, reader)[0] == fixture["control"]

    if phase == "reference":
        rows = read_catalog_page(root, reader)[0]
        assert [r["name"] for r in rows] == ["stage", "beta", "qa"]
        assert all(set(r) == {"name", "id", "isHidden"} and type(r["id"]) is int and r["isHidden"] is False for r in rows)
        fixture["control"] = read_catalog_page(control, reader)[0]
        assert len(fixture["control"]) == 1 and fixture["control"][0]["name"] == "qa"
        assert fixture["control"][0]["id"] != rows[-1]["id"]
        fixture["rows"] = rows
    rows = fixture["rows"]
    verify_lists(rows)
    if phase != "reference":
        page, links, hits = read_catalog_page(fixture["next"], reader)
        assert page == rows[1:2] and hits == 3
        assert read_catalog_page(links["previous"], reader)[0] == rows[:1]
        assert read_catalog_page(links["next"], reader)[0] == rows[2:]
    body = {"name": "stage", "isHidden": True}
    update("stage", body, 403, reader)
    update("absent", body, 404)
    for field in body:
        error = update("stage", {k: v for k, v in body.items() if k != field}, 422)
        assert error["detail"][0]["loc"] == ["body", "payload", field]
    read_catalog_page(root, state["project_team_catalog_api"]["tokens"]["org"], 403)
    foreign = state["account_project_catalog_api"]
    assert read_catalog_page(root, foreign["outsider"])[0] == []
    update("stage", body, 404, foreign["without_read"])
    read_catalog_page(root + "?visibility=invalid", reader, 422)
    read_catalog_page_with(build_opener(ProxyHandler({})), root, {}, 401)
    assert read_catalog_page(reference_environment_path(fixture, "absent"), reader)[0] == []
    verify_lists(rows)
    if phase != "return":
        hidden = phase == "reference"
        rows[2]["isHidden"] = hidden
        assert update("qa", {"name": "different", "is_hidden": hidden}) == rows[2]
        rows[1]["isHidden"] = not hidden
        assert viewer.document(numeric + "beta/", method="PUT",
                               payload={"name": "beta", "isHidden": not hidden}) == rows[1]
        verify_lists(rows)
        first, links, count = read_catalog_page(root + "?visibility=all&limit=1", reader)
        assert first == rows[:1] and count == 3
        fixture["next"] = links["next"]
    print("ProjectEnv", phase, "verified", [(r["id"], r["isHidden"]) for r in rows], flush=True)


def verify_organization_environments(state, phase):
    if phase == "reference":
        org = json.loads(request("/api/0/organizations/", 201, payload={"name": "Environment catalog"}))
        slug = org["slug"]
        team = json.loads(request(f"/api/0/organizations/{slug}/teams/", 201, payload={"slug": "orchard"}))
        main, other = [ingest_fixture_project(slug, team["slug"], name) for name in ("north", "south")]
        fixture = state["org_env"] = {"org": slug, "id": org["id"], "main": main}
        for project, names in ((main, ("mixed", "private", "shared")), (other, ("mixed", "shared"))):
            for name in names:
                event_id = send_exception(project, name)
                check_environment_tag(project, event_id, name, state["token"])
        for project, name in ((main, "private"), (other, "mixed")):
            request(reference_environment_path(fixture, project["slug"]) + name + "/", method="PUT",
                    payload={"name": name, "isHidden": True})
    fixture = state["org_env"]
    token = state["token"]
    path = f"/api/0/organizations/{fixture['org']}/environments/"
    numeric = f"/api/0/organizations/{fixture['id']}/environments/"
    viewer = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, phase)

    def catalog(suffix, names):
        rows, links, hits = read_catalog_page(path + suffix, token)
        assert hits == len(names) and not any(links.values()), (phase, suffix, hits)
        assert [r["name"] for r in rows] == names, (phase, suffix, rows)
        assert all(set(r) == {"id", "name"} and isinstance(r["id"], int) for r in rows)
        assert viewer.document(numeric + suffix) == rows
        return rows

    if phase != "return":
        rows = catalog("?visibility=all", ["shared", "private", "mixed"])
        if phase == "reference":
            fixture["original"] = rows
        assert rows == fixture["original"]
        expected = [rows[0], rows[0], rows[2]]
        assert catalog("", ["shared", "shared", "mixed"]) == expected
        assert catalog("?visibility=visible", ["shared", "shared", "mixed"]) == expected
        assert catalog("?visibility=hidden", ["private", "mixed"]) == rows[1:]
        first, links, hits = read_catalog_page(path + "?limit=1", token)
        assert first == expected[:1] and hits == 2
        second, links, hits = read_catalog_page(links["next"], token)
        assert second == expected[1:2] and hits == 2
        assert read_catalog_page(links["next"], token)[0] == expected[2:]
        _, links, _ = read_catalog_page(path + "?limit=1&visibility=all", token)
        if phase == "reference":
            fixture["next"] = links["next"]
        assert read_catalog_page(fixture["next"], token)[0] == rows[1:2]
    if phase == "candidate":
        project = fixture["main"]
        route = "/projects/" + str(project["id"])
        action = environment_action(candidate_environments(route, "hidden"), "private", "Show environment")
        set_candidate_environment(action, False)
        fixture["event"] = send_exception(project, "newest")
    if phase != "reference":
        check_environment_tag(fixture["main"], fixture["event"], "newest", token)
        rows = catalog("?visibility=all", ["newest", "shared", "private", "mixed"])
        assert rows[1:] == fixture["original"]
        assert catalog("", ["newest", "shared", "shared", "private", "mixed"]) == [rows[0], rows[1], *rows[1:]]
        assert catalog("?visibility=hidden", ["mixed"]) == rows[-1:]
        if phase == "candidate":
            fixture["after"] = rows
            fixture["back"] = read_catalog_page(path + "?visibility=all&limit=2", token)[1]["next"]
        assert rows == fixture["after"]
        tail, links, hits = read_catalog_page(fixture["back"], token)
        assert tail == rows[2:] and hits == 4 and links["next"] is None
        assert read_catalog_page(links["previous"], token)[0] == rows[:2]
    read_catalog_page_with(build_opener(ProxyHandler({})), path, {}, 401)
    read_catalog_page(path, state["key_token"], 403)
    outsider = state["project_team_catalog_api"]["tokens"]["member"]
    assert read_catalog_page(path, outsider)[0] == []
    admin = state["project_team_catalog_api"]["tokens"]["admin"]
    assert read_catalog_page(path + "?visibility=all", admin)[0] == rows
    read_catalog_page(path + "?visibility=other", token, 422)
    assert read_catalog_page("/api/0/organizations/no-such-env-org/environments/", token)[0] == []
    print("OrgEnv", phase, "verified", [r["id"] for r in rows], fixture.get("event", ""), flush=True)


def check_environment_tag(project, event_id, name, token):
    path = f"/api/0/projects/{project['org']}/{project['slug']}/"
    event = read_project_event_by_path(path, event_id, release_bearer(token))
    assert {"key": "environment", "value": name} in event["tags"]


def seed_environment(state):
    name = "reference-preprod"
    event_id = send_exception(state, name)
    read_glitchtip(state, event_id)
    read_reference_environment_event(state, event_id, name)
    assert observed_reference_environments(state, "visible")[name] is False
    assert name not in observed_reference_environments(state, "all", "control")
    request(reference_environment_path(state) + name + "/", method="PUT", payload={
        "name": name, "isHidden": True,
    })
    assert observed_reference_environments(state, "hidden")[name] is True
    assert name not in observed_reference_environments(state, "visible")
    state["environment_before"] = event_id
    print(f"GlitchTip hid environment {name} for event {event_id}")


def candidate_environments(project, visibility):
    path = project + "/environments?visibility=" + visibility
    status, body = response(path, headers=candidate_authorization())
    assert status == 200, f"GoodSentry environment list returned HTTP {status}"
    return html.unescape(body)


def environment_action(body, name, label):
    row = next(row for row in re.findall(r"<tr>(.*?)</tr>", body, re.S) if f">{name}<" in row)
    assert label in row
    return re.search(r'action="([^"]+)"', row).group(1)


def set_candidate_environment(path, hidden):
    data = urlencode({"hidden": str(hidden).lower()}).encode()
    with http.open(Request(base + path, data=data, headers=candidate_authorization()), timeout=5) as reply:
        assert reply.status == 200


def verify_candidate_environments(state):
    project = f"/projects/{state['projects'][project_slug]}"
    control = f"/projects/{state['projects']['control']}"
    ordinary = "reference-preprod"
    first_page = candidate_environments(project, "hidden")
    assert ordinary not in candidate_environments(project, "visible")
    assert ordinary not in candidate_environments(control, "all")
    read_candidate(state, state["environment_before"], environment=ordinary)
    set_candidate_environment(environment_action(first_page, ordinary, "Show environment"), False)
    assert ordinary in candidate_environments(project, "visible")

    candidate = "candidate-preprod"
    state["environment_after"] = send_exception(state, candidate)
    read_candidate(state, state["environment_after"], environment=candidate)
    visible = candidate_environments(project, "visible")
    set_candidate_environment(environment_action(visible, candidate, "Hide environment"), True)
    assert candidate in candidate_environments(project, "hidden")
    assert candidate not in candidate_environments(project, "visible")
    assert candidate not in candidate_environments(control, "all")


def verify_environments_on_return(state):
    ordinary = "reference-preprod"
    candidate = "candidate-preprod"
    assert observed_reference_environments(state, "visible")[ordinary] is False
    assert observed_reference_environments(state, "hidden")[candidate] is True
    assert candidate not in observed_reference_environments(state, "all", "control")
    read_glitchtip(state, state["environment_after"])
    read_reference_environment_event(state, state["environment_after"], candidate)
    print(f"GlitchTip found hidden environment {candidate} for event {state['environment_after']}")



def grouping_reference_event(state, group, event_id, *, location=None):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/api/0/projects/{state['org']}/{group['slug']}/events/{event_id}/"
    for _ in range(30):
        code, body = response(path, headers=headers)
        if code == 200:
            doc = json.loads(body)
            assert doc["eventID"] == event_id
            if location is not None:
                assert doc["culprit"] == location
            return str(doc["groupID"])
        assert code == 404, f"Grouping event read returned {code}"
        time.sleep(1)
    raise AssertionError(f"Grouping occurrence {event_id} did not become visible")


def assert_reference_issue_count(state, issue_id, count):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/api/0/issues/{issue_id}/"
    data = json.loads(request(path, headers=headers))
    assert int(data["count"]) == count, f"GlitchTip issue {issue_id} count should be {count}"
    return data["shortId"]


def grouping_candidate_issues(group):
    headers = candidate_authorization()
    project_path = f"/projects/{group['id']}"
    body = request(project_path, headers=headers)
    paths = set(re.findall(r'href="(' + re.escape(project_path) + r'/issues/[0-9]+)"', body))
    issues = {}
    for path in paths:
        issue = request(path, headers=headers)
        issues[path.rsplit("/", 1)[1]] = set(re.findall(
            r'href="' + re.escape(path) + r'/events/([0-9a-f]{32})"', issue
        ))
    return issues


def seed_grouping(state):
    state["grouping"] = {}
    for side in ("reference", "candidate"):
        slug = side + "-first"
        project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
            "name": f"{side.title()} First", "slug": slug, "platform": "go",
        }))
        keys = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
        state["grouping"][side] = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"]}
    group = state["grouping"]["reference"]
    group["matching"] = [send_exception(group), send_exception(group, explicit_default=True)]
    group["distinct"] = send_exception(group, variant="alternate")
    group["issue_id"] = grouping_reference_event(state, group, group["matching"][0])
    assert grouping_reference_event(state, group, group["matching"][1]) == group["issue_id"]
    group["distinct_issue_id"] = grouping_reference_event(state, group, group["distinct"])
    assert group["distinct_issue_id"] != group["issue_id"]
    group["short_id"] = assert_reference_issue_count(state, group["issue_id"], 2)
    assert_reference_issue_count(state, group["distinct_issue_id"], 1)
    print(f"Reference grouped fixture occurrences in issue {group['issue_id']}: {', '.join(group['matching'])}")


def verify_candidate_grouping(state):
    group = state["grouping"]["reference"]
    assert grouping_candidate_issues(group) == {
        group["issue_id"]: set(group["matching"]), group["distinct_issue_id"]: {group["distinct"]},
    }
    repeated = send_exception(group, explicit_default=True)
    group["matching"].append(repeated)
    assert grouping_candidate_issues(group) == {
        group["issue_id"]: set(group["matching"]), group["distinct_issue_id"]: {group["distinct"]},
    }, "Reference-first recurrence did not remain in the reference issue"
    assert send_exception(group, retry=repeated) == repeated
    assert grouping_candidate_issues(group)[group["issue_id"]] == set(group["matching"])

    group = state["grouping"]["candidate"]
    group["matching"] = [send_exception(group), send_exception(group)]
    group["distinct"] = send_exception(group, variant="alternate")
    issues = grouping_candidate_issues(group)
    assert len(issues) == 2
    group["issue_id"] = next(issue_id for issue_id, ids in issues.items() if ids == set(group["matching"]))
    group["distinct_issue_id"] = next(issue_id for issue_id, ids in issues.items() if ids == {group["distinct"]})
    print(f"Candidate grouped fixture occurrences in issue {group['issue_id']}: {', '.join(group['matching'])}")


def verify_grouping_on_return(state):
    for side, group in state["grouping"].items():
        for event_id in group["matching"]:
            assert grouping_reference_event(state, group, event_id) == group["issue_id"]
        assert grouping_reference_event(state, group, group["distinct"]) == group["distinct_issue_id"]
        last = send_exception(group)
        assert grouping_reference_event(state, group, last) == group["issue_id"], (
            f"{side}-first recurrence changed issue on return to GlitchTip"
        )
        assert_reference_issue_count(state, group["issue_id"], len(group["matching"]) + 1)
        assert_reference_issue_count(state, group["distinct_issue_id"], 1)
        print(f"{side}-first issue {group['issue_id']} kept its identity and count; final SDK event {last}")



def seed_legacy_grouping(state):
    fixtures = {}
    for side in ("reference", "candidate"):
        project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
            "name": f"Legacy Grouping {side.title()}", "platform": "python",
        }))
        slug = project["slug"]
        key, = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
        fixtures[side] = {"id": project["id"], "slug": slug, "dsn": key["dsn"]["public"]}
    group = fixtures["reference"]
    matching = [send_legacy_exception(group, compressed=False), send_legacy_exception(group)]
    default_issue = grouping_reference_event(state, group, matching[0])
    assert grouping_reference_event(state, group, matching[1]) == default_issue
    distinct = send_legacy_exception(group, value="a separate synthetic Python exception")
    distinct_issue = grouping_reference_event(state, group, distinct)
    wire = send_legacy_exception(group, transaction="legacy-route", culprit="first-caller", default_fingerprint="1")
    explicit_issue = grouping_reference_event(state, group, wire)
    assert len({default_issue, distinct_issue, explicit_issue}) == 3
    group.update(issue=default_issue, matching=matching, distinct=distinct, distinct_issue=distinct_issue,
                 explicit=[wire], explicit_issue=explicit_issue)
    for issue, count in ((default_issue, 2), (distinct_issue, 1), (explicit_issue, 1)):
        assert_reference_issue_count(state, issue, count)
    state["legacy_grouping"] = fixtures
    print("GlitchTip grouped the plain and compressed default legacy events and isolated two distinct issue identities.")


def verify_candidate_legacy_grouping(state):
    group = state["legacy_grouping"]["reference"]
    group["matching"].append(send_legacy_exception(group, transaction="", culprit="ignored-caller"))
    group["explicit"].append(send_legacy_exception(
        group, transaction="legacy-route", culprit="second-caller", default_fingerprint="1",
    ))
    assert grouping_candidate_issues(group) == {
        group["issue"]: set(group["matching"]), group["distinct_issue"]: {group["distinct"]},
        group["explicit_issue"]: set(group["explicit"]),
    }
    group = state["legacy_grouping"]["candidate"]
    group["matching"] = [send_legacy_exception(group, compressed=False), send_legacy_exception(group)]
    group["distinct"] = send_legacy_exception(group, value="a separate synthetic Python exception")
    issues = grouping_candidate_issues(group)
    assert len(issues) == 2
    group["issue"] = next(key for key, events in issues.items() if events == set(group["matching"]))
    group["distinct_issue"] = next(key for key, events in issues.items() if events == {group["distinct"]})
    print("GoodSentry kept the reference legacy IDs, used transaction precedence, and preserved default and distinct candidate groupings.")


def verify_legacy_grouping_on_return(state):
    headers = release_bearer(state["token"])
    for side, group in state["legacy_grouping"].items():
        path = f"/api/0/projects/{state['org']}/{group['slug']}/keys/"
        key, = json.loads(request(path, headers=headers))
        assert key["dsn"]["public"] == group["dsn"]
        group["matching"].append(send_legacy_exception(group))
        assert all(grouping_reference_event(state, group, event) == group["issue"] for event in group["matching"])
        assert_reference_issue_count(state, group["issue"], len(group["matching"]))
        assert grouping_reference_event(state, group, group["distinct"]) == group["distinct_issue"]
        assert_reference_issue_count(state, group["distinct_issue"], 1)
        if side == "reference":
            group["explicit"].append(send_legacy_exception(group, culprit="legacy-route", default_fingerprint="1"))
            assert all(grouping_reference_event(state, group, event) == group["explicit_issue"] for event in group["explicit"])
            assert_reference_issue_count(state, group["explicit_issue"], len(group["explicit"]))
    print("Returning GlitchTip verified exact legacy grouping IDs, distinct issues, counts, and original public DSNs.")


legacy_custom_group_examples = (
    (["test-area", "-workflow"], "initial public fixture", "another public fixture", {}),
    (["-workflow", "test-area"], "initial public fixture", "another public fixture", {}),
    (["{{ default }}", "-workflow"], "initial public fixture", "initial public fixture", {}),
    (["{{ default }}", "-workflow"], "other error in the public fixture", "other error in the public fixture", {}),
    (["literal", "-request"], "request fixture first", "request fixture next", {"request_url": "https://fixture.invalid/sample"}),
)


def capture_legacy_custom_group(project, vector, value, *, compressed=True, **fields):
    return send_legacy_exception(project, compressed=compressed, fingerprint=json.dumps(vector), value=value, **fields)


def build_legacy_custom_groups(project):
    return [
        {"vector": vector, "repeat": repeat, "fields": fields, "events": [
            capture_legacy_custom_group(project, vector, first, compressed=False, **fields),
            capture_legacy_custom_group(project, vector, repeat, **fields),
        ]}
        for vector, first, repeat, fields in legacy_custom_group_examples
    ]


def seed_legacy_custom_grouping(state):
    fixtures = {}
    for side in ("reference", "candidate"):
        project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
            "name": f"Legacy Custom Grouping {side.title()}", "platform": "python",
        }))
        slug = project["slug"]
        key, = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
        fixtures[side] = {"id": project["id"], "slug": slug, "dsn": key["dsn"]["public"]}
    project = fixtures["reference"]
    project["groups"] = build_legacy_custom_groups(project)
    for group in project["groups"]:
        group["issue"] = grouping_reference_event(state, project, group["events"][0])
        assert grouping_reference_event(state, project, group["events"][1]) == group["issue"]
        assert_reference_issue_count(state, group["issue"], len(group["events"]))
    assert len({group["issue"] for group in project["groups"]}) == len(legacy_custom_group_examples)
    state["legacy_custom_grouping"] = fixtures
    print("GlitchTip kept ordered legacy string fingerprints and explicit default combinations in distinct groups, including a literal request-only fingerprint.")


def verify_candidate_legacy_custom_grouping(state):
    project = state["legacy_custom_grouping"]["reference"]
    for group in project["groups"]:
        group["events"].append(capture_legacy_custom_group(project, group["vector"], group["repeat"], **group["fields"]))
    assert grouping_candidate_issues(project) == {
        group["issue"]: set(group["events"]) for group in project["groups"]
    }

    project = state["legacy_custom_grouping"]["candidate"]
    project["groups"] = build_legacy_custom_groups(project)
    issues = grouping_candidate_issues(project)
    assert len(issues) == len(project["groups"])
    for group in project["groups"]:
        group["issue"] = next(issue for issue, events in issues.items() if events == set(group["events"]))
    print("GoodSentry reused the reference custom issue IDs and grouped the same legacy fingerprint vectors in its own project.")


def verify_legacy_custom_grouping_on_return(state):
    headers = release_bearer(state["token"])
    for project in state["legacy_custom_grouping"].values():
        path = f"/api/0/projects/{state['org']}/{project['slug']}/keys/"
        key, = json.loads(request(path, headers=headers))
        assert key["dsn"]["public"] == project["dsn"]
        for group in project["groups"]:
            group["events"].append(capture_legacy_custom_group(project, group["vector"], group["repeat"], **group["fields"]))
            assert all(grouping_reference_event(state, project, event) == group["issue"] for event in group["events"])
            assert_reference_issue_count(state, group["issue"], len(group["events"]))
    print("Returning GlitchTip confirmed all ordered custom and mixed legacy groups, exact occurrence counts, and original DSNs.")


def legacy_request_examples():
    first = "https://group-fixture.invalid/first"
    other = "https://group-fixture.invalid/other"
    suffix = json.dumps(["{{ default }}", "-suffix"])
    literal = json.dumps(["literal-request"])
    return (
        ({"request_url": first}, {"request_url": first, "request_stack": "blank"}, first, first),
        ({"request_url": other}, {"request_url": other}, other, other),
        ({"request_url": first, "request_stack": "framed"}, {"request_url": other, "request_stack": "framed"},
         "store_fixture.py in captureSyntheticException", "store_fixture.py in captureSyntheticException"),
        ({"request_url": first, "transaction": "fixture-route"}, {"request_url": other, "culprit": "fixture-route"},
         "fixture-route", "fixture-route"),
        ({"request_url": first, "fingerprint": suffix}, {"request_url": first, "fingerprint": suffix}, first, first),
        ({"request_url": first, "fingerprint": literal}, {"request_url": other, "fingerprint": literal}, first, other),
    )


def build_legacy_request_groups(project):
    return [
        {"repeat": repeat, "locations": [first_location, repeat_location], "events": [
            send_legacy_exception(project, compressed=False, **first),
            send_legacy_exception(project, **repeat),
        ]}
        for first, repeat, first_location, repeat_location in legacy_request_examples()
    ]


def seed_legacy_request_grouping(state):
    fixture = {}
    for side in ("reference", "candidate"):
        project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
            "name": f"Legacy Request Location {side.title()}", "platform": "python",
        }))
        slug = project["slug"]
        key, = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
        fixture[side] = {"id": project["id"], "slug": slug, "dsn": key["dsn"]["public"]}
    project = fixture["reference"]
    project["groups"] = build_legacy_request_groups(project)
    for group in project["groups"]:
        left, right = group["events"]
        first, repeat = group["locations"]
        group["issue"] = grouping_reference_event(state, project, left, location=first)
        assert grouping_reference_event(state, project, right, location=repeat) == group["issue"]
        assert_reference_issue_count(state, group["issue"], 2)
    assert len({group["issue"] for group in project["groups"]}) == len(project["groups"])
    state["legacy_request_grouping"] = fixture
    print("GlitchTip used URL location when stack or explicit aliases did not supply it.")


def verify_candidate_legacy_request_grouping(state):
    project = state["legacy_request_grouping"]["reference"]
    for group in project["groups"]:
        group["events"].append(send_legacy_exception(project, **group["repeat"]))
        group["locations"].append(group["locations"][-1])
    assert grouping_candidate_issues(project) == {
        group["issue"]: set(group["events"]) for group in project["groups"]
    }
    project = state["legacy_request_grouping"]["candidate"]
    project["groups"] = build_legacy_request_groups(project)
    observed = grouping_candidate_issues(project)
    assert len(observed) == len(project["groups"])
    for group in project["groups"]:
        group["issue"] = next(issue for issue, events in observed.items() if events == set(group["events"]))
    print("GoodSentry preserved reference first and candidate first groups across request URLs and fallback precedence.")


def verify_legacy_request_grouping_on_return(state):
    headers = release_bearer(state["token"])
    for project in state["legacy_request_grouping"].values():
        path = f"/api/0/projects/{state['org']}/{project['slug']}/keys/"
        key, = json.loads(request(path, headers=headers))
        assert key["dsn"]["public"] == project["dsn"]
        for group in project["groups"]:
            group["events"].append(send_legacy_exception(project, **group["repeat"]))
            group["locations"].append(group["locations"][-1])
            for event, location in zip(group["events"], group["locations"], strict=True):
                assert grouping_reference_event(state, project, event, location=location) == group["issue"]
            assert_reference_issue_count(state, group["issue"], len(group["events"]))
    print("Returning GlitchTip confirmed exact request grouping IDs, location strings, counts, and original DSNs.")


def observe_short_id_reference(state, group, organization, code, expected=200):
    headers = {"Authorization": "Bearer " + state["token"]}
    body = request(f"/api/0/organizations/{organization}/shortids/{quote(code, safe='')}/",
                   expected, headers=headers)
    if expected == 200:
        result = json.loads(body)
        assert result["groupId"] == group["issue_id"]
        assert result["projectSlug"] == group["slug"]
        assert result["shortId"] == group["short_id"]


def seed_short_id(state):
    state["lookup_control_org"] = json.loads(request("/api/0/organizations/", 201, payload={
        "name": "Lookup Control",
    }))["slug"]
    group = state["grouping"]["reference"]
    observe_short_id_reference(state, group, state["org"], group["short_id"].lower())
    observe_short_id_reference(state, group, state["lookup_control_org"], group["short_id"], 404)
    observe_short_id_reference(state, group, state["org"], group["slug"] + "-VV", 404)
    print(f"GlitchTip resolved {group['short_id']} to issue {group['issue_id']} in its organization")


def look_up_candidate_issue(state, group, organization, short_id, expected=200):
    headers = candidate_authorization()
    path = "/issues/lookup?" + urlencode({"organization": organization, "short_id": short_id})
    if expected != 200:
        request(path, expected, headers=headers)
        return
    try:
        with http.open(Request(base + path, headers=headers), timeout=5) as reply:
            assert urlsplit(reply.geturl()).path == f"/projects/{group['id']}/issues/{group['issue_id']}"
            body = html.unescape(reply.read().decode())
    except HTTPError as error:
        raise AssertionError(f"GoodSentry short-ID lookup returned HTTP {error.code}") from error
    assert group["short_id"] in body
    assert group["matching"][0] in body


def verify_candidate_short_id(state):
    reference = state["grouping"]["reference"]
    root = html.unescape(request("/", headers=candidate_authorization()))
    assert '<form action="/issues/lookup" method="get"' in root
    assert f'<option value="{state["org"]}">' in root and 'name="short_id"' in root
    look_up_candidate_issue(state, reference, state["org"], " " + reference["short_id"].lower() + " ")
    look_up_candidate_issue(state, reference, state["lookup_control_org"], reference["short_id"], 404)
    look_up_candidate_issue(state, reference, state["org"], reference["slug"] + "-VV", 404)
    look_up_candidate_issue(state, reference, state["org"], reference["slug"] + "-ZZZ", 404)
    look_up_candidate_issue(state, reference, state["org"], reference["slug"] + "-VVVVVVV", 404)

    candidate = state["grouping"]["candidate"]
    path = f"/projects/{candidate['id']}/issues/{candidate['issue_id']}"
    detail = html.unescape(request(path, headers=candidate_authorization()))
    candidate["short_id"] = re.search(r'<p class="eyebrow">([^<]+)</p>', detail).group(1)
    assert re.fullmatch(r"CANDIDATE-FIRST-[0-9A-V]+", candidate["short_id"])
    look_up_candidate_issue(state, candidate, state["org"], candidate["short_id"])


def verify_short_ids_on_return(state):
    for group in state["grouping"].values():
        observe_short_id_reference(state, group, state["org"], group["short_id"])
        print(f"Short ID {group['short_id']} still resolves to issue {group['issue_id']}")



def expect_reference_issue_filter(state, group, environment, expected):
    headers = {"Authorization": "Bearer " + state["token"]}
    query = urlencode({"project": group["id"], "environment": environment})
    path = f"/api/0/organizations/{state['org']}/issues/?{query}"
    for _ in range(20):
        status, body = response(path, headers=headers)
        if status == 200:
            result = {str(issue["id"]): int(issue["count"]) for issue in json.loads(body)}
            if result == expected:
                return
        else:
            assert status == 404, f"Reference environment filter returned HTTP {status}"
        time.sleep(.25)
    raise AssertionError(f"Reference issue counts for {environment} did not reach {expected}")


def issue_environment_summary(state, issue_id):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/api/0/organizations/{state['org']}/issues/{issue_id}/tags/?key=environment"
    result = json.loads(request(path, headers=headers))
    values = next((tag["topValues"] for tag in result if tag["key"] == "environment"), [])
    return {row["value"]: row["count"] for row in values}


def seed_environment_filter(state):
    project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": "Environment Filter", "slug": "environment-filter", "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{project['slug']}/keys/"))
    assert keys, f"New project {project['slug']} did not have an SDK key"
    group = {"id": project["id"], "slug": project["slug"], "dsn": keys[0]["dsn"]["public"]}
    a = send_exception(group, "filter-preprod")
    b = send_exception(group, "filter-production")
    c = send_exception(group, "filter-production", variant="alternate", release="filter-secondary@1",
                       feature_tag="indexed & blue")
    group["ordinary"] = grouping_reference_event(state, group, a)
    assert grouping_reference_event(state, group, b) == group["ordinary"]
    group["different"] = grouping_reference_event(state, group, c)
    group["original_event"] = c
    expect_reference_issue_filter(state, group, "filter-preprod", {group["ordinary"]: 2})
    expect_reference_issue_filter(state, group, "filter-production", {
        group["ordinary"]: 2, group["different"]: 1,
    })
    assert issue_environment_summary(state, group["ordinary"]) == {"filter-preprod": 1, "filter-production": 1}
    state["environment_filter"] = group
    print(f"Reference filtered issue {group['ordinary']} by environment with its total count 2")


def filtered_candidate_issues(group, environment):
    project = f"/projects/{group['id']}"
    query = urlencode({"environment": environment})
    page = html.unescape(request(project + "?" + query, headers=candidate_authorization()))
    assert 'name="environment"' in page, "GoodSentry issue environment selector was unavailable"
    return {issue_id: int(count) for issue_id, count in re.findall(
        r'<a class="table-link" href="' + re.escape(project) + r'/issues/([0-9]+)">.*?</td>\s*<td>([0-9]+)</td>',
        page, re.S,
    )}


def verify_candidate_environment_filter(state):
    group = state["environment_filter"]
    assert filtered_candidate_issues(group, "filter-preprod") == {group["ordinary"]: 2}
    assert filtered_candidate_issues(group, "filter-production") == {group["ordinary"]: 2, group["different"]: 1}
    event_id = send_exception(group, "filter-candidate")
    assert filtered_candidate_issues(group, "filter-candidate") == {group["ordinary"]: 3}
    assert send_exception(group, "filter-candidate", retry=event_id) == event_id
    assert filtered_candidate_issues(group, "filter-candidate") == {group["ordinary"]: 3}
    assert filtered_candidate_issues(group, "unknown-environment") == {}
    group["candidate_event"] = event_id


def verify_environment_filter_on_return(state):
    group = state["environment_filter"]
    assert grouping_reference_event(state, group, group["candidate_event"]) == group["ordinary"]
    expect_reference_issue_filter(state, group, "filter-candidate", {group["ordinary"]: 3})
    assert issue_environment_summary(state, group["ordinary"]) == {
        "filter-preprod": 1, "filter-production": 1, "filter-candidate": 1,
    }
    print(f"Reference filter and tag summary include GoodSentry event {group['candidate_event']} exactly once")



def issue_detail_path(state, issue_id):
    return f"/api/0/organizations/{state['org']}/issues/{issue_id}/"


def reference_status(state, issue_id, status=None):
    if status:
        return json.loads(request(issue_detail_path(state, issue_id), method="PUT", payload={"status": status}))
    headers = {"Authorization": "Bearer " + state["token"]}
    return json.loads(request(issue_detail_path(state, issue_id), headers=headers))


def expect_reference_status(state, issue_id, status, count):
    for _ in range(25):
        item = reference_status(state, issue_id)
        if item["status"] == status and int(item["count"]) == count:
            return
        time.sleep(.2)
    raise AssertionError(f"GlitchTip issue {issue_id} did not reach {status} with {count} occurrences")


def seed_issue_status(state):
    project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": "Triage State", "slug": "triage-state", "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{project['slug']}/keys/"))
    assert keys
    group = {"id": project["id"], "slug": project["slug"], "dsn": keys[0]["dsn"]["public"]}
    original = send_exception(group)
    issue_id = grouping_reference_event(state, group, original)
    assert reference_status(state, issue_id, "resolved")["status"] == "resolved"
    repeated = send_exception(group)
    assert grouping_reference_event(state, group, repeated) == issue_id
    expect_reference_status(state, issue_id, "unresolved", 2)
    assert reference_status(state, issue_id, "resolved")["status"] == "resolved"
    group.update({"issue": issue_id, "events": [original, repeated]})
    state["issue_status"] = group
    print(f"GlitchTip resolved and reopened issue {issue_id} on a recurring SDK event")


def candidate_status_page(group, status, count):
    path = f"/projects/{group['id']}/issues/{group['issue']}"
    headers = candidate_authorization()
    page = html.unescape(request(path, headers=headers))
    assert f'data-issue-status="{status}"' in page, f"GoodSentry issue did not display status {status}"
    assert f"{count} events" in page
    return path


def set_candidate_status(path, status):
    data = urlencode({"status": status}).encode()
    with http.open(Request(base + path + "/status", data=data, headers=candidate_authorization()), timeout=5) as reply:
        assert reply.status == 200


def verify_candidate_issue_status(state):
    group = state["issue_status"]
    path = candidate_status_page(group, "resolved", 2)
    set_candidate_status(path, "unresolved")
    candidate_status_page(group, "unresolved", 2)
    set_candidate_status(path, "ignored")
    ignored = send_exception(group)
    group["events"].append(ignored)
    candidate_status_page(group, "ignored", 3)
    set_candidate_status(path, "resolved")
    assert send_exception(group, retry=ignored) == ignored
    candidate_status_page(group, "resolved", 3)
    reopened = send_exception(group)
    group["events"].append(reopened)
    candidate_status_page(group, "unresolved", 4)
    set_candidate_status(path, "resolved")
    candidate_status_page(group, "resolved", 4)
    print(f"GoodSentry kept issue {group['issue']}; recurrence {reopened} reopened it")


def verify_issue_status_on_return(state):
    group = state["issue_status"]
    issue_id = group["issue"]
    expect_reference_status(state, issue_id, "resolved", 4)
    for event_id in group["events"]:
        assert grouping_reference_event(state, group, event_id) == issue_id
    repeated = send_exception(group)
    assert grouping_reference_event(state, group, repeated) == issue_id
    expect_reference_status(state, issue_id, "unresolved", 5)
    print(f"GlitchTip preserved issue {issue_id} and reopened it with SDK event {repeated}")



def project_release_versions(state, slug):
    headers = {"Authorization": "Bearer " + state["token"]}
    response = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/releases/", headers=headers))
    return {item["version"]: {project["slug"] for project in item["projects"]} for item in response}


def reference_event_release(state, group, event_id, version):
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/api/0/projects/{state['org']}/{group['slug']}/events/{event_id}/"
    details = json.loads(request(path, headers=headers))
    assert {"key": "release", "value": version} in details["tags"]


def seed_sdk_release(state):
    project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": "SDK Release", "slug": "sdk-release", "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{project['slug']}/keys/"))
    assert keys
    group = {"id": project["id"], "slug": project["slug"], "dsn": keys[0]["dsn"]["public"]}
    version = "sdk-proof@1.0.0"
    event_id = send_exception(group, release=version)
    group["issue"] = grouping_reference_event(state, group, event_id)
    reference_event_release(state, group, event_id, version)
    assert project_release_versions(state, group["slug"])[version] == {group["slug"]}
    assert version not in project_release_versions(state, "control")
    resolved = json.loads(request(issue_detail_path(state, group["issue"]), method="PUT", payload={
        "status": "resolved", "statusDetails": {"inRelease": version},
    }))
    assert resolved["status"] == "resolved" and resolved["statusDetails"]["inRelease"] == version
    group["reference"] = {"version": version, "event": event_id}
    state["sdk_release"] = group
    print(f"GlitchTip registered release {version} from SDK event {event_id}")


def candidate_event_release(group, sample, project_name="SDK Release"):
    path = f"/projects/{group['id']}/issues/{group['issue']}/events/{sample['event']}"
    headers = candidate_authorization()
    body = html.unescape(request(path, headers=headers))
    match = re.search(r'<a href="([^"]+/releases\?version=[^"]+)">' + re.escape(sample["version"]) + r"</a>", body)
    assert match, "The event did not link to its SDK release"
    target = html.unescape(request(match.group(1), headers=headers))
    assert sample["version"] in target, "The event link did not resolve to the same release"
    assert project_name in target


def verify_candidate_sdk_release(state):
    group = state["sdk_release"]
    candidate_event_release(group, group["reference"])
    path = f"/projects/{group['id']}/releases"
    first = group["reference"]["version"]
    assert first in html.unescape(request(path, headers=candidate_authorization()))
    candidate_status_page(group, "resolved", 1)
    same_release = send_exception(group, release=first)
    candidate_event_release(group, {"version": first, "event": same_release})
    candidate_status_page(group, "resolved", 2)
    no_release = send_exception(group, release=None)
    event_page = request(f"/projects/{group['id']}/issues/{group['issue']}/events/{no_release}",
                         headers=candidate_authorization())
    assert "<dt>Release</dt>" not in event_page
    candidate_status_page(group, "resolved", 3)
    version = "sdk-proof@1.1.0"
    event_id = send_exception(group, release=version)
    group["candidate"] = {"version": version, "event": event_id}
    candidate_event_release(group, group["candidate"])
    candidate_status_page(group, "unresolved", 4)
    separate = send_exception(group, variant="alternate", release=version)
    issues = grouping_candidate_issues(group)
    separate_issue = next(issue_id for issue_id, events in issues.items() if separate in events)
    assert separate_issue != group["issue"]
    group["candidate_separate"] = {"event": separate, "issue": separate_issue}
    candidate_event_release({**group, "issue": separate_issue}, {"version": version, "event": separate})
    listing = html.unescape(request(path, headers=candidate_authorization()))
    assert all(group[label]["version"] in listing for label in ("reference", "candidate"))
    control = f"/projects/{state['projects']['control']}/releases"
    other = html.unescape(request(control, headers=candidate_authorization()))
    assert version not in other and group["reference"]["version"] not in other


def verify_sdk_release_on_return(state):
    group = state["sdk_release"]
    catalog = project_release_versions(state, group["slug"])
    for label in ("reference", "candidate"):
        sample = group[label]
        assert grouping_reference_event(state, group, sample["event"]) == group["issue"]
        reference_event_release(state, group, sample["event"], sample["version"])
        assert catalog[sample["version"]] == {group["slug"]}
    detail = reference_status(state, group["issue"])
    assert detail["firstRelease"]["version"] == group["reference"]["version"]
    assert detail["lastRelease"]["version"] == group["candidate"]["version"]
    assert detail["status"] == "unresolved" and detail["statusDetails"] == {}

    separate = group["candidate_separate"]
    assert grouping_reference_event(state, group, separate["event"]) == separate["issue"]
    separate_detail = reference_status(state, separate["issue"])
    assert separate_detail["firstRelease"]["version"] == group["candidate"]["version"]
    assert group["candidate"]["version"] not in project_release_versions(state, "control")
    print(f"GlitchTip found candidate release {group['candidate']['version']} and its event {group['candidate']['event']}")



def manual_release_endpoint(state, group):
    return f"/api/0/projects/{state['org']}/{group['slug']}/releases/"


def seed_manual_release(state):
    project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": "Manual Release", "slug": "manual-release", "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{project['slug']}/keys/"))
    assert keys
    group = {"id": project["id"], "slug": project["slug"], "dsn": keys[0]["dsn"]["public"]}
    endpoint = manual_release_endpoint(state, group)
    version = "ship@2.0.0"
    ref = "refs/tags/ship-2.0.0"
    original = json.loads(request(endpoint, 201, payload={"version": version, "ref": ref}))
    duplicate = json.loads(request(endpoint, 201, payload={"version": version, "ref": "ignored-ref"}))
    assert original["version"] == version and original["ref"] == ref
    assert original["dateReleased"] and original["dateReleased"] == duplicate["dateReleased"]
    assert duplicate["ref"] == ref
    group["reference"] = {"version": version, "ref": ref, "date": original["dateReleased"]}
    state["manual_release"] = group
    print(f"GlitchTip registered {version} before SDK traffic and preserved it on retry")


def expect_same_release_date(reference, candidate):
    difference = abs((reference - candidate).total_seconds())
    assert difference < .001, f"Release timestamp changed from {reference.isoformat()} to {candidate.isoformat()}"
    if difference:
        print(f"Release timestamp differs by {difference:.6f}s at the public API boundary")


def candidate_release_detail(group, sample):
    endpoint = f"/projects/{group['id']}/releases?" + urlencode({"version": sample["version"]})
    body = html.unescape(request(endpoint, headers=candidate_authorization()))
    assert f"<dd>{sample['ref']}</dd>" in body, "GoodSentry release did not display its source reference"
    match = re.search(r'<time datetime="([^"]+)"', body)
    assert match, "GoodSentry release did not display its release date"
    return datetime.fromisoformat(match.group(1))


def register_candidate_release(group, version, ref):
    path = f"/projects/{group['id']}/releases"
    data = urlencode({"version": version, "ref": ref}).encode()
    with http.open(Request(base + path, data=data, headers=candidate_authorization()), timeout=5) as reply:
        assert reply.status == 200
        assert f"<h1>{version}</h1>" in html.unescape(reply.read().decode())



def verify_candidate_manual_release(state):
    group = state["manual_release"]
    path = f"/projects/{group['id']}/releases"
    page = html.unescape(request(path, headers=candidate_authorization()))
    assert 'id="release-version"' in page, "GoodSentry had no project release registration form"
    reference = group["reference"]
    expect_same_release_date(datetime.fromisoformat(reference["date"]), candidate_release_detail(group, reference))
    version = "ship@2.1.0"
    ref = "refs/tags/ship-2.1.0"
    register_candidate_release(group, version, ref)
    sample = {"version": version, "ref": ref}
    released = candidate_release_detail(group, sample)
    register_candidate_release(group, version, "ignored-ref")
    assert candidate_release_detail(group, sample) == released

    event_id = send_exception(group, release=version)
    issues = grouping_candidate_issues(group)
    group["issue"] = next(issue_id for issue_id, ids in issues.items() if event_id in ids)
    sample.update({"date": released.isoformat(), "event": event_id})
    candidate_event_release(group, sample, project_name="Manual Release")
    assert candidate_release_detail(group, sample) == released
    group["candidate"] = sample


def verify_manual_release_on_return(state):
    group = state["manual_release"]
    headers = {"Authorization": "Bearer " + state["token"]}
    items = json.loads(request(manual_release_endpoint(state, group), headers=headers))
    for label in ("reference", "candidate"):
        sample = group[label]
        versions = [item for item in items if item["version"] == sample["version"]]
        assert len(versions) == 1
        assert versions[0]["ref"] == sample["ref"]
        expect_same_release_date(datetime.fromisoformat(versions[0]["dateReleased"]), datetime.fromisoformat(sample["date"]))
    sample = group["candidate"]
    assert grouping_reference_event(state, group, sample["event"]) == group["issue"]
    reference_event_release(state, group, sample["event"], sample["version"])
    assert sample["version"] not in project_release_versions(state, "control")
    print(f"GlitchTip read manually registered {sample['version']} and linked event {sample['event']}")



def deployment_api(state, version):
    return f"/api/0/organizations/{state['org']}/releases/{quote(version, safe='')}/"


def seed_release_deployment(state):
    group = state["manual_release"]
    version = group["reference"]["version"]
    payload = {
        "environment": "blue-stage", "url": "https://deploy.example.test/reference",
        "dateStarted": "2026-11-30T03:00:00Z", "dateFinished": "2026-11-30T03:02:30Z",
    }
    endpoint = deployment_api(state, version)
    record = json.loads(request(endpoint + "deploys/", 201, payload=payload))
    assert all(record[field] == value for field, value in payload.items())
    headers = {"Authorization": "Bearer " + state["token"]}
    results = json.loads(request(endpoint + "deploys/", headers=headers))
    assert len(results) == 1 and results[0]["id"] == record["id"]
    assert json.loads(request(endpoint, headers=headers))["deployCount"] == 1
    state["deployment"] = {"reference": record}
    print(f"GlitchTip recorded deployment {record['id']} for {version}")


def candidate_deployments(page):
    records = {}
    for record_id, row in re.findall(r'<tr data-deploy-id="([0-9]+)">(.*?)</tr>', page, re.S):
        cells = re.findall(r"<td>(.*?)</td>", row, re.S)
        assert len(cells) == 4
        environment = cells[0].strip()
        url = re.search(r'href="([^"]+)"', cells[1])
        dates = [re.search(r'datetime="([^"]+)"', cell) for cell in cells[2:]]
        records[environment] = {
            "id": str(record_id), "environment": environment, "url": url.group(1) if url else "",
            "dateStarted": dates[0].group(1) if dates[0] else None,
            "dateFinished": dates[1].group(1) if dates[1] else None,
        }
    return records


def verify_candidate_release_deployment(state):
    group = state["manual_release"]
    version = group["reference"]["version"]
    path = f"/projects/{group['id']}/releases"
    detail = path + "?" + urlencode({"version": version})
    headers = candidate_authorization()
    page = html.unescape(request(detail, headers=headers))
    assert 'id="deploy-environment"' in page, "GoodSentry had no deployment form"
    observed = candidate_deployments(page)
    reference = state["deployment"]["reference"]
    assert observed["blue-stage"] == {field: str(reference[field]) if field == "id" else reference[field]
                                       for field in observed["blue-stage"]}
    data = urlencode({
        "version": version, "environment": "green-stage", "url": "https://deploy.example.test/candidate",
        "date_started": "2026-11-30T03:10:00", "date_finished": "2026-11-30T03:15:00",
    }).encode()
    with http.open(Request(base + path + "/deploys", data=data, headers=headers), timeout=5) as reply:
        assert reply.status == 200
        records = candidate_deployments(html.unescape(reply.read().decode()))
    assert len(records) == 2 and records["blue-stage"] == observed["blue-stage"]
    record = records["green-stage"]
    assert record["url"] == "https://deploy.example.test/candidate"
    assert record["dateStarted"] == "2026-11-30T03:10:00Z" and record["dateFinished"] == "2026-11-30T03:15:00Z"
    assert record["id"] != str(reference["id"])
    state["deployment"]["candidate"] = record
    control = f"/projects/{state['projects']['control']}/releases?" + urlencode({"version": version})
    request(control, 404, headers=headers)


def verify_release_deployment_on_return(state):
    version = state["manual_release"]["reference"]["version"]
    endpoint = deployment_api(state, version)
    headers = {"Authorization": "Bearer " + state["token"]}
    records = json.loads(request(endpoint + "deploys/", headers=headers))
    assert len(records) == 2
    candidate = state["deployment"]["candidate"]
    record = next(item for item in records if str(item["id"]) == candidate["id"])
    assert all(record[key] == candidate[key] for key in ("environment", "url", "dateStarted", "dateFinished"))
    assert state["deployment"]["reference"] in records
    assert json.loads(request(endpoint, headers=headers))["deployCount"] == 2
    print(f"GlitchTip returned deployment {record['id']} and count 2 for {version}")



def commit_fields(items):
    return [{field: item.get(field, "") for field in ("id", "message", "authorName", "authorEmail")} for item in items]


def seed_release_commits(state):
    version = state["manual_release"]["reference"]["version"]
    endpoint = deployment_api(state, version)
    sample = [
        {"id": "a" * 40, "message": "Original launch fixture", "authorName": "Fixture Author", "authorEmail": "author@example.test"},
        {"id": "b" * 40, "message": "Follow-up fixture", "authorName": "", "authorEmail": ""},
    ]
    info = json.loads(request(endpoint + "commits/", payload=sample))
    assert info["commitCount"] == 2 and info["deployCount"] == 1
    headers = {"Authorization": "Bearer " + state["token"]}
    assert commit_fields(json.loads(request(endpoint + "commits/", headers=headers))) == sample
    state["release_commits"] = {"reference": sample}
    print(f"GlitchTip attached {len(sample)} ordered commits to {version}")


def verify_commit_view(page, commits):
    count = re.search(r'data-commit-count="([0-9]+)"', page)
    assert count and int(count.group(1)) == len(commits)
    rows = re.findall(r'<li data-commit-id="([^"]+)">(.*?)</li>', page, re.S)
    assert [sha for sha, _ in rows] == [item["id"] for item in commits]
    for (_, row), item in zip(rows, commits):
        assert all(item[field] in row for field in ("id", "message", "authorName", "authorEmail"))


def verify_candidate_release_commits(state):
    group = state["manual_release"]
    version = group["reference"]["version"]
    path = f"/projects/{group['id']}/releases"
    target = path + "?" + urlencode({"version": version})
    headers = candidate_authorization()
    first = html.unescape(request(target, headers=headers))
    assert 'id="release-commits"' in first, "GoodSentry had no commit association form"
    verify_commit_view(first, state["release_commits"]["reference"])
    updated = [
        {"id": "c" * 40, "message": "Candidate shares the release", "authorName": "Local Author", "authorEmail": "local@example.test"},
        state["release_commits"]["reference"][0],
        {"id": "d" * 40, "message": "Keep record ordering", "authorName": "", "authorEmail": ""},
    ]
    data = urlencode({"version": version, "commits": json.dumps(updated)}).encode()
    with http.open(Request(base + path + "/commits", data=data, headers=headers), timeout=5) as reply:
        assert reply.status == 200
        page = html.unescape(reply.read().decode())
    verify_commit_view(page, updated)
    assert candidate_deployments(page) == candidate_deployments(first)
    assert f"<dd>{group['reference']['ref']}</dd>" in page
    assert 'datetime="' in page
    state["release_commits"]["candidate"] = updated


def verify_release_commits_on_return(state):
    group = state["manual_release"]
    version = group["reference"]["version"]
    endpoint = deployment_api(state, version)
    headers = {"Authorization": "Bearer " + state["token"]}
    result = json.loads(request(endpoint + "commits/", headers=headers))
    assert commit_fields(result) == state["release_commits"]["candidate"]
    details = json.loads(request(endpoint, headers=headers))
    assert details["commitCount"] == 3 and details["deployCount"] == 2
    assert details["ref"] == group["reference"]["ref"]
    expect_same_release_date(datetime.fromisoformat(details["dateReleased"]), datetime.fromisoformat(group["reference"]["date"]))
    print(f"GlitchTip read {len(result)} updated commits on {version} alongside both deployments")


def api_repos(state, org):
    headers = {"Authorization": "Bearer " + state["token"]}
    result = json.loads(request(f"/api/0/organizations/{org}/repos/", headers=headers))
    return {repo["name"]: repo for repo in result}


def verify_repository_catalog(state, phase):
    client = session_check.Browser(base)
    sample = state["repositories"]
    headers = release_bearer(state["token"])
    route = "/api/0/organizations/{}/repos/"
    path = route.format(state["org"])
    rows = client.document(path, headers=headers)
    assert rows == client.document(route.format(state["release_api"]["org_id"]), headers=headers)
    assert rows == sample["catalog"]
    assert client.document(path + "?limit=1", headers=headers) == rows[:1]
    control = route.format(state["lookup_control_org"])
    assert client.document(control, headers=headers) == [sample["repo_control"]]
    client.request(path, 401)
    client.request(path, 403, headers=release_bearer(state["release_api"]["insufficient"]))
    print(phase, "REST repository catalog matched by slug and ID", len(rows))


def register_api_repositories(state, phase):
    sample = state["repositories"]
    client = session_check.Browser(base)
    if phase == "reference":
        sample["writer"] = json.loads(request("/api/0/api-tokens/", 201, payload={
            "scopes": ["org:write"], "label": "repository fixture",
        }))["token"]
    writer = release_bearer(sample["writer"])
    reader = release_bearer(state["token"])
    route = "/api/0/organizations/{}/repos/"
    path = route.format(state["org"])
    denied = {"name": "example/not-saved"}
    client.request(path, 403, method="POST", payload=denied)
    client.request(path, 403, method="POST", payload=denied, headers=reader)
    client.request(path, 422, method="POST", payload={"provider": {}}, headers=writer)
    assert client.document(path, headers=reader) == sample["catalog"]
    for selector, payload in (
        (state["org"], {"name": "example/" + phase + "-minimal"}),
        (state["release_api"]["org_id"], {"name": "example/" + phase + "-full",
         "url": "https://code.example.test/" + phase, "provider": {"id": "git", "name": "Git"}}),
    ):
        endpoint = route.format(selector)
        saved = client.document(endpoint, 201, method="POST", payload=payload, headers=writer)
        assert saved["name"] == payload["name"] and saved["url"] == payload.get("url", "")
        assert saved["provider"] == payload.get("provider", {}) and saved["status"] == "active"
        assert saved["id"].isdigit() and saved["dateCreated"]
        sample["catalog"].insert(0, saved)
        client.request(endpoint, 409, method="POST", payload={"name": saved["name"]}, headers=writer)
        assert client.document(path, headers=reader) == sample["catalog"]
    print(phase, "REST repository registration preserved defaults, provider and duplicate identity")


def seed_release_repository(state):
    old = {"name": "example/reference", "url": "https://code.example.test/reference",
           "provider": {"id": "gitlab", "name": "GitLab"}}
    route = f"/api/0/organizations/{state['org']}/repos/"
    old.update(json.loads(request(route, 201, payload=old)))
    request(route, 409, payload={"name": old["name"]})
    assert api_repos(state, state["org"])[old["name"]]["status"] == "active"
    control_org = state["lookup_control_org"]
    control_team = json.loads(request(f"/api/0/organizations/{control_org}/teams/", 201, payload={"slug": "repo-control"}))
    target = json.loads(request(f"/api/0/teams/{control_org}/{control_team['slug']}/projects/", 201, payload={
        "name": "Repository Control", "slug": "repository-control", "platform": "go",
    }))
    other = json.loads(request(f"/api/0/organizations/{control_org}/repos/", 201, payload={"name": "example/control"}))
    assert old["name"] not in api_repos(state, control_org)

    org = state["org"]
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": "Repository Release Fixture", "slug": "repository-release-fixture", "platform": "go",
    }))
    version = "repository-read@1.0"
    request(f"/api/0/projects/{org}/{project['slug']}/releases/", 201, payload={
        "version": version, "ref": "refs/tags/repository-read-1",
    })
    admin = request("/admin/releases/release/?" + urlencode({"q": "Repository Release Fixture"}))
    edit = re.search(r'<a href="(/admin/releases/release/[0-9]+/change/)[^"]*">' + re.escape(version) + r"</a>", admin)
    assert edit, "Reference release admin did not expose an edit form for the fixture"
    path = edit.group(1)
    document = request(path)
    fields = AdminForm(document, "release_form").fields
    assert re.search(r'<option value="' + re.escape(old["id"]) + r'"[^>]*>' + re.escape(old["name"]), document)
    fields["repository"] = old["id"]
    fields["data"] = json.dumps({"fixture": "repository-read"})
    fields["_save"] = "Save"
    payload = urlencode(fields, doseq=True).encode()
    with http.open(Request(base + path, data=payload, headers={"Referer": base + path}), timeout=5) as reply:
        assert reply.status == 200
        if urlsplit(reply.geturl()).path == path:
            document = reply.read().decode()
            errors = re.findall(r'<ul class="errorlist[^"]*"[^>]*>(.*?)</ul>', document, re.S)
            raise AssertionError("Reference admin did not save the release: " + " ".join(re.sub(r"<[^>]+>", "", err).strip() for err in errors))
    selected = AdminForm(request(path), "release_form").fields.get("repository")
    assert selected == [old["id"]], f"Expected repository {old['id']}; reference selected {selected}"
    state["repositories"] = {
        "reference": old, "catalog": [old], "project_control": target["id"], "repo_control": other,
        "admin_path": path, "version": version, "project": project["id"],
    }
    print(f"GlitchTip admin linked repository {old['id']} to {version}")


def candidate_repo_id(page, name):
    row = next(entry for entry in re.findall(r'<li data-repository-id="([^"]+)">(.*?)</li>', page, re.S) if f"<strong>{name}</strong>" in entry[1])
    return row


def verify_candidate_release_repository(state):
    sample = state["repositories"]
    group = state["manual_release"]
    path = f"/projects/{group['id']}"
    headers = candidate_authorization()
    catalog = html.unescape(request(path + "/repositories", headers=headers))
    assert 'id="repository-name"' in catalog, "GoodSentry had no repository registration form"
    source = sample["reference"]
    repo_id, row = candidate_repo_id(catalog, source["name"])
    assert repo_id == source["id"] and source["url"] in row and "GitLab" in row
    other_catalog = request(f"/projects/{sample['project_control']}/repositories", headers=headers)
    assert source["name"] not in other_catalog and "example/control" in other_catalog

    candidate = {"name": "example/candidate", "url": "https://code.example.test/candidate",
                 "provider": {"id": "local-git", "name": "Local Git"}}
    data = urlencode({**candidate, "provider": json.dumps(candidate["provider"])}).encode()
    form = Request(base + path + "/repositories", data=data, headers=headers)
    with http.open(form, timeout=5) as reply:
        new_catalog = html.unescape(reply.read().decode())
    candidate["id"], row = candidate_repo_id(new_catalog, candidate["name"])
    assert candidate["url"] in row and "Local Git" in row
    try:
        http.open(form, timeout=5)
        raise AssertionError("Duplicate repository registration did not return 409")
    except HTTPError as error:
        assert error.code == 409

    linked_detail = f"/projects/{sample['project']}/releases?" + urlencode({"version": sample["version"]})
    page = html.unescape(request(linked_detail, headers=headers))
    assert f">{source['name']}</a>" in page
    assert 'name="repository_id"' not in page
    sample["candidate"] = candidate
    registered = api_repos(state, state["org"])[candidate["name"]]
    assert all(registered[key] == value for key, value in candidate.items())
    assert registered["status"] == "active" and registered["dateCreated"]
    sample["catalog"].insert(0, registered)
    verify_repository_catalog(state, "registered")
    print(f"GoodSentry read the reference association and registered repository {candidate['id']}")


def verify_release_repository_on_return(state):
    sample = state["repositories"]
    candidate = sample["candidate"]
    repos = api_repos(state, state["org"])
    assert all(repos[candidate["name"]][field] == candidate[field] for field in ("id", "name", "url", "provider"))
    assert sample["reference"]["name"] in repos
    assert candidate["name"] not in api_repos(state, state["lookup_control_org"])
    sign_in_reference()
    admin_fields = AdminForm(request(sample["admin_path"]), "release_form").fields
    assert admin_fields["repository"] == [sample["reference"]["id"]]
    print(f"GlitchTip read replacement repository {candidate['id']} alongside its existing catalog and association")


def verify_reference_metadata(state, fixture, expected):
    version = fixture["version"]
    headers = {"Authorization": "Bearer " + state["token"]}
    route = deployment_api(state, version)
    project_route = manual_release_endpoint(state, fixture) + quote(version, safe="") + "/"
    for path in (route, project_route):
        item = json.loads(request(path, headers=headers))
        assert item["version"] == version and item["ref"] == expected["ref"]
        expect_same_release_date(datetime.fromisoformat(item["dateReleased"]), datetime.fromisoformat(expected["dateReleased"]))
        assert {project["slug"] for project in item["projects"]} == {fixture["slug"], "control"}
        assert item["commitCount"] == 1 and item["deployCount"] == 1
    commits = json.loads(request(route + "commits/", headers=headers))
    deploys = json.loads(request(route + "deploys/", headers=headers))
    assert [record["id"] for record in commits] == [fixture["commit"]]
    assert [str(record["id"]) for record in deploys] == [fixture["deploy"]]
    reference_event_release(state, fixture, fixture["event"], version)


def seed_release_metadata(state):
    project = state["manual_release"]
    version = "edit@2.0"
    route = deployment_api(state, version)
    project_route = manual_release_endpoint(state, project) + quote(version, safe="") + "/"
    request(f"/api/0/organizations/{state['org']}/releases/", 201, payload={
        "version": version, "projects": [project["slug"], "control"], "ref": "registered-ref",
    })
    commit = "e" * 40
    request(route + "commits/", payload=[{"id": commit, "message": "Metadata fixture"}])
    deploy = json.loads(request(route + "deploys/", 201, payload={"environment": "metadata-stage"}))
    event = send_exception(project, release=version)
    issue = grouping_reference_event(state, project, event)
    request(project_route, payload={"ref": "project-edited", "dateReleased": "2026-11-30T06:00:00Z"}, method="PUT")
    expected = {"ref": "refs/tags/edited-2.0", "dateReleased": "2026-11-30T06:30:00.456Z"}
    request(route, payload=expected, method="PUT")
    fixture = {
        "id": project["id"], "slug": project["slug"], "version": version, "issue": issue, "event": event,
        "commit": commit, "deploy": str(deploy["id"]), "reference": expected,
    }
    verify_reference_metadata(state, fixture, expected)
    state["release_metadata"] = fixture
    print(f"GlitchTip edited {version} through the project and organization routes")


def verify_candidate_release_metadata(state):
    fixture = state["release_metadata"]
    version = fixture["version"]
    path = f"/projects/{fixture['id']}/releases"
    query = "?" + urlencode({"version": version})
    headers = candidate_authorization()
    before = html.unescape(request(path + query, headers=headers))
    assert f'<form action="{path}/metadata"' in before, "GoodSentry did not offer a release metadata editor"
    expected = fixture["reference"]
    assert f"<dd>{expected['ref']}</dd>" in before and expected["dateReleased"] in before
    action = base + path + "/metadata"
    payload = {"ref": "refs/heads/goodsentry-edit", "dateReleased": "2026-11-30T07:15:00.125Z"}
    form = urlencode({"version": version, "ref": payload["ref"], "date_released": payload["dateReleased"]}).encode()
    with http.open(Request(action, data=form, headers=headers), timeout=5) as reply:
        assert reply.status == 200
        updated = html.unescape(reply.read().decode())
    control_view = f"/projects/{state['projects']['control']}/releases" + query
    for page in (updated, html.unescape(request(control_view, headers=headers))):
        assert f"<dd>{payload['ref']}</dd>" in page and payload["dateReleased"] in page
        assert f'data-commit-id="{fixture["commit"]}"' in page
        assert f'data-deploy-id="{fixture["deploy"]}"' in page
    candidate_event_release(fixture, fixture, project_name="Manual Release")
    fixture["candidate"] = payload


def verify_release_metadata_on_return(state):
    fixture = state["release_metadata"]
    verify_reference_metadata(state, fixture, fixture["candidate"])
    print(f"GlitchTip read edited metadata for {fixture['version']} across both scopes with its original records")


def release_detail_paths(state):
    fixture = state["release_metadata"]
    version = quote(fixture["version"], safe="")
    org = state["release_api"]["org_id"]
    return (
        deployment_api(state, fixture["version"]),
        f"/api/0/organizations/{org}/releases/{version}/",
        f"/api/0/projects/{state['org']}/{fixture['slug']}/releases/{version}/",
        f"/api/0/projects/{org}/control/releases/{version}/",
    )


def release_bearer(token):
    return {"Authorization": "Bearer " + token} if token else {}


def verify_release_api_guards(state):
    fixture = state["release_api"]
    client = session_check.Browser(base)
    good = release_bearer(state["token"])
    short_path = release_detail_paths(state)[0]
    version = quote(state["release_metadata"]["version"], safe="")
    for headers, status in (({}, 401), (release_bearer(fixture["revoked"]), 401),
                            (release_bearer(fixture["insufficient"]), 403),
                            (release_bearer(fixture["outsider"]), 404)):
        client.request(short_path, status, headers=headers)
    client.request(f"/api/0/projects/{state['org']}/synthetic-backend/releases/{version}/", 404, headers=good)
    client.request(f"/api/0/organizations/0{fixture['org_id']}/releases/{version}/", 404, headers=good)


def seed_release_api(state):
    info = json.loads(request(f"/api/0/organizations/{state['org']}/"))
    insufficient = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["project:read"], "label": "release scope fixture",
    }))
    revoked = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["project:releases"], "label": "revoked release token fixture",
    }))
    request(f"/api/0/api-tokens/{revoked['id']}/", 204, method="DELETE", payload={})
    outsider = session_check.Browser(base)
    outsider.request(session_check.SESSION_API, 401)
    outsider.request(session_check.ACCOUNT_API + "/login", method="POST",
                     payload=state["session_fixture"]["account"]["credentials"])
    foreign = outsider.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["project:releases"], "label": "separate organization verifier",
    })
    state["release_api"] = {
        "org_id": str(info["id"]), "insufficient": insufficient["token"], "revoked": revoked["token"],
        "outsider": foreign["token"],
    }
    client = session_check.Browser(base)
    auth = release_bearer(state["token"])
    sample = client.document(release_detail_paths(state)[0], headers=auth)
    assert sample["version"] == sample["shortVersion"] == state["release_metadata"]["version"]
    assert sample["commitCount"] == sample["deployCount"] == 1
    state["release_api"]["document"] = sample
    verify_release_api_document(state, state["release_metadata"]["reference"])
    print("GlitchTip returned one release through organization and project routes with the existing token.")


def verify_release_api_document(state, metadata):
    client = session_check.Browser(base)
    headers = release_bearer(state["token"])
    expected = state["release_api"]["document"]
    for path in release_detail_paths(state):
        actual = client.document(path, headers=headers)
        assert actual.keys() == expected.keys(), f"Unexpected release fields at {path}: {sorted(actual)}"
        for field in ("version", "shortVersion", "data", "url", "commitCount", "deployCount", "repository"):
            assert actual[field] == expected[field], f"Release response changed {field} at {path}"
        assert actual["ref"] == metadata["ref"]
        assert sorted(actual["projects"], key=lambda project: project["slug"]) == sorted(
            expected["projects"], key=lambda project: project["slug"]
        )
        expect_same_release_date(datetime.fromisoformat(actual["dateCreated"]), datetime.fromisoformat(expected["dateCreated"]))
        if metadata["dateReleased"] is None:
            assert actual["dateReleased"] is None
        else:
            expect_same_release_date(datetime.fromisoformat(actual["dateReleased"]), datetime.fromisoformat(metadata["dateReleased"]))
    verify_release_api_guards(state)


def exercise_release_metadata_api(state, latest, final, *, reference=False):
    paths = release_detail_paths(state)
    primary, numeric, project, _ = paths
    client = session_check.Browser(base)
    good = release_bearer(state["token"])
    sample = state["release_api"]
    existing = state["release_metadata"]
    controls = (
        (primary, {}, 403),
        (primary, release_bearer(sample["revoked"]), 403),
        (project, {}, 403),
        (project, release_bearer(sample["revoked"]), 403),
        (project, release_bearer(sample["insufficient"]), 403),
        (project, release_bearer(sample["outsider"]), 404),
        (f"/api/0/projects/{state['org']}/synthetic-backend/releases/{quote(existing['version'], safe='')}/", good, 404),
    )
    initial = {"ref": "must-not-save", "dateReleased": "2026-11-30T06:25:00Z"}
    guarded = [client.request(path, status, method="PUT", payload=initial, headers=auth)[0]
               for path, auth, status in controls]
    service = "GlitchTip" if reference else "GoodSentry"
    print(f"{service} release PUT without a token and with a revoked token, organization and project {guarded[:4]}.")
    for path in (primary, project):
        for headers in ({}, release_bearer(sample["revoked"])):
            client.request(path, 401, headers=headers)
    client.request(primary, 422, method="PUT",
                   payload={"ref": "invalid-date-must-not-save", "dateReleased": "invalid"}, headers=good)
    verify_release_api_document(state, latest)

    explicit = {"ref": "refs/heads/api-explicit", "dateReleased": "2026-11-30T01:15:30.123-06:00"}
    reply = client.document(project, method="PUT", payload=explicit, headers=good)
    assert reply["ref"] == explicit["ref"] and reply["commitCount"] == reply["deployCount"] == 1
    verify_release_api_document(state, explicit)

    date_forms = (
        (1735689600, "2025-01-01T00:00:00Z"),
        (1735689600123, "2025-01-01T00:00:00.123Z"),
        ("2025-02-03", "2025-02-03T00:00:00Z"),
        ("2025-02-03 12:34:56.125", "2025-02-03T12:34:56.125Z"),
    )
    for supplied, canonical in date_forms:
        reply = client.document(project, method="PUT", payload={"dateReleased": supplied}, headers=good)
        assert reply["ref"] is None
        expect_same_release_date(datetime.fromisoformat(reply["dateReleased"]), datetime.fromisoformat(canonical))
    if reference:
        print("GlitchTip release PUT also accepted date-only, local datetime, and Unix seconds or milliseconds.")

    unset = {"ref": None, "dateReleased": None}
    reply = client.document(numeric, method="PUT", payload=unset, headers=good)
    assert reply["ref"] is None and reply["dateReleased"] is None
    verify_release_api_document(state, unset)

    before = datetime.now(timezone.utc)
    reply = client.document(primary, method="PUT", payload={}, headers=good)
    after = datetime.now(timezone.utc)
    date = datetime.fromisoformat(reply["dateReleased"])
    assert before - timedelta(milliseconds=1) <= date <= after
    assert reply["ref"] is None

    reply = client.document(primary, method="PUT", payload=final, headers=good)
    assert reply["ref"] == final["ref"] and reply["commitCount"] == reply["deployCount"] == 1
    verify_release_api_document(state, final)


def register_release_through_api(state, version, *, reference=False):
    api = state["release_api"]
    org = state["org"]
    fixture = state["manual_release"]
    organization = f"/api/0/organizations/{api['org_id']}/releases/"
    project = manual_release_endpoint(state, fixture)
    token = release_bearer(state["token"])
    client = session_check.Browser(base)
    fields = {"version": version, "ref": "refs/tags/" + version, "dateReleased": "2026-11-30T07:10:32.456Z"}
    no_bearer = (401, 403) if reference else 401
    for headers, status in (({}, no_bearer), (release_bearer(api["revoked"]), no_bearer),
                            (release_bearer(api["insufficient"]), 403), (release_bearer(api["outsider"]), 404)):
        client.request(project, status, method="POST", payload=fields, headers=headers)
    encoded = quote(version, safe="")
    read = organization + encoded + "/"
    client.request(read, 404, headers=token)
    client.request(organization, 422, method="POST", payload={**fields, "projects": ["repository-control"]}, headers=token)
    client.request(organization, 422, method="POST", payload={**fields, "projects": [fixture["slug"], None]}, headers=token)
    client.request(read, 404, headers=token)

    created = client.document(project, 201, method="POST", payload=fields, headers=token)
    assert created["shortVersion"] == created["version"] == version and created["ref"] == fields["ref"]
    expect_same_release_date(datetime.fromisoformat(created["dateReleased"]), datetime.fromisoformat(fields["dateReleased"]))
    assert {item["slug"] for item in created["projects"]} == {fixture["slug"]}
    assert created["deployCount"] == created["commitCount"] == 0

    update = {**fields, "ref": "never-replace-original", "dateReleased": "2026-11-30T08:30:00Z",
              "projects": ["control", "repository-control", fixture["slug"], "control"]}
    linked = client.document(organization, 201, method="POST", payload=update, headers=token)
    repeat = client.document(project, 201, method="POST", payload=update, headers=token)
    assert len(linked["projects"]) == 2 and {item["slug"] for item in linked["projects"]} == {fixture["slug"], "control"}
    assert repeat == linked
    assert all(linked[field] == created[field] for field in ("version", "ref", "dateReleased", "dateCreated", "data"))
    verify_registered_release(state, linked)
    return linked


def verify_registered_release(state, observed):
    group = state["manual_release"]
    version = quote(observed["version"], safe="")
    org = state["org"]
    client = session_check.Browser(base)
    token = release_bearer(state["token"])
    for endpoint in (
        deployment_api(state, observed["version"]),
        manual_release_endpoint(state, group) + version + "/",
        f"/api/0/projects/{org}/control/releases/{version}/",
    ):
        found = client.document(endpoint, headers=token)
        assert set(found) == set(observed)
        for field in ("version", "shortVersion", "ref", "repository", "data", "commitCount", "deployCount", "url"):
            assert found[field] == observed[field], f"Registration changed {field} at {endpoint}"
        assert sorted(found["projects"], key=lambda p: p["slug"]) == sorted(observed["projects"], key=lambda p: p["slug"])
        for field in ("dateCreated", "dateReleased"):
            expect_same_release_date(datetime.fromisoformat(found[field]), datetime.fromisoformat(observed[field]))


def register_release_concurrently(state, version):
    org = state["org"]
    project = state["manual_release"]
    headers = release_bearer(state["token"])
    routes = (manual_release_endpoint(state, project), f"/api/0/projects/{org}/control/releases/")
    date = "2026-11-30T07:30:00Z"

    def register(job):
        route, ref = job
        return session_check.Browser(base).document(route, 201, method="POST", headers=headers, payload={
            "version": version, "ref": ref, "dateReleased": date,
        })

    refs = ["refs/heads/parallel-register-a", "refs/heads/parallel-register-b"]
    with ThreadPoolExecutor(max_workers=2) as executor:
        results = list(executor.map(register, zip(routes, refs)))
    assert results[0]["ref"] == results[1]["ref"] and results[0]["ref"] in refs
    assert results[0]["dateCreated"] == results[1]["dateCreated"]
    combined = session_check.Browser(base).document(deployment_api(state, version), headers=headers)
    assert len(combined["projects"]) == 2
    assert {item["slug"] for item in combined["projects"]} == {project["slug"], "control"}
    assert combined["ref"] == results[0]["ref"]
    verify_registered_release(state, combined)
    return combined


def exercise_candidate_registered_release(state):
    verify_registered_release(state, state["registered_api"]["reference"])
    new = register_release_through_api(state, "api-created-in-goodsentry@1")
    group = state["manual_release"]
    event = send_exception(group, release=new["version"])
    issues = grouping_candidate_issues(group)
    issue = next(issue for issue, ids in issues.items() if event in ids)
    candidate_event_release({**group, "issue": issue}, {"event": event, "version": new["version"]}, project_name="Manual Release")
    verify_registered_release(state, new)
    raced = register_release_concurrently(state, "api-created-concurrently-in-goodsentry@1")
    state["registered_api"].update({"candidate": new, "event": event, "candidate_parallel": raced})
    print(f"GoodSentry registered and retried {new['version']} and linked event {event}.")


def verify_registered_release_on_return(state):
    registered = state["registered_api"]
    for label in ("reference", "candidate", "reference_parallel", "candidate_parallel"):
        verify_registered_release(state, registered[label])
    reference_event_release(state, state["manual_release"], registered["event"], registered["candidate"]["version"])
    print(f"GlitchTip read {registered['candidate']['version']} with its two projects and original SDK event link.")


def read_catalog_page(path, token, expected=200):
    browser = build_opener(ProxyHandler({}))
    return read_catalog_page_with(browser, path, release_bearer(token), expected)


def read_catalog_page_with(browser, path, headers, expected=200, *, no_store=False):
    query = Request(base + path, headers=headers)
    try:
        reply = browser.open(query, timeout=5)
    except HTTPError as error:
        assert error.code == expected, f"{path}: catalog returned {error.code}, expected {expected}"
        return None
    with reply:
        assert reply.status == expected, f"{path}: catalog returned {reply.status}, expected {expected}"
        if no_store:
            assert "no-store" in reply.headers.get("Cache-Control", "")
        items = json.loads(reply.read().decode())
        links = {}
        for url, rel, results in re.findall(r'<([^>]+)>; rel="(next|previous)"; results="(true|false)"', reply.headers["Link"]):
            assert url.startswith(base + "/"), "Pagination link did not use the same public URL"
            links[rel] = url[len(base):] if results == "true" else None
        assert set(links) == {"next", "previous"}
        assert reply.headers["X-Max-Hits"] == "1000"
        return items, links, int(reply.headers["X-Hits"])


def expect_catalog_page(path, state, indexes, hits):
    items, links, count = read_catalog_page(path, state["token"])
    assert count == hits
    assert [item["version"] for item in items] == [f"catalog-v{index}@1" for index in indexes]
    names = state["release_catalog"]["projects"]
    for item, index in zip(items, indexes):
        assert item["shortVersion"] == item["version"]
        assert item["ref"] == f"refs/tags/catalog-{index}"
        assert {p["slug"] for p in item["projects"]} == set(names[index])
        assert item["commitCount"] == item["deployCount"] == 0
    return links


def catalog_slice(state):
    org = state["lookup_control_org"]
    root = f"/api/0/organizations/{org}/releases/"
    alpha = f"/api/0/projects/{org}/catalog-alpha/releases/"
    beta = f"/api/0/projects/{org}/catalog-beta/releases/"
    fixture = state["release_api"]
    for path, indexes, count in ((root, [4, 3, 2, 1, 0], 5), (alpha, [4, 3, 1, 0], 4), (beta, [4, 2, 0], 3)):
        assert expect_catalog_page(path, state, indexes, count) == {"next": None, "previous": None}
    for slug in ("repository-control", "no-such-catalog-project"):
        empty = f"/api/0/projects/{org}/{slug}/releases/"
        assert expect_catalog_page(empty, state, [], 0) == {"next": None, "previous": None}
    assert read_catalog_page(root, fixture["outsider"]) == ([], {"next": None, "previous": None}, 0)
    read_catalog_page(root, "", 401)
    read_catalog_page(root, fixture["revoked"], 401)
    read_catalog_page(root, fixture["insufficient"], 403)
    read_catalog_page(root + "?limit=bad", state["token"], 422)
    wrong = base64.b64encode(b"o=invalid").decode()
    read_catalog_page(root + "?" + urlencode({"cursor": wrong}), state["token"], 422)

    org_page_one = root + "?limit=2"
    links = expect_catalog_page(org_page_one, state, [4, 3], 5)
    assert links["previous"] is None and links["next"]
    next_org = links["next"]
    assert "cursor" in parse_qs(urlsplit(next_org).query)
    second = expect_catalog_page(next_org, state, [2, 1], 5)
    assert second["next"] and second["previous"]
    assert expect_catalog_page(second["previous"], state, [4, 3], 5)["previous"] is None
    final = expect_catalog_page(second["next"], state, [0], 5)
    assert final["previous"] and final["next"] is None
    project_page = expect_catalog_page(alpha + "?limit=2", state, [4, 3], 4)
    next_project = project_page["next"]
    assert next_project and project_page["previous"] is None
    last_project = expect_catalog_page(next_project, state, [1, 0], 4)
    assert last_project["next"] is None and last_project["previous"]
    expect_catalog_page(last_project["previous"], state, [4, 3], 4)
    return next_org, next_project


def seed_release_catalog(state):
    org = state["lookup_control_org"]
    for slug in ("catalog-alpha", "catalog-beta"):
        request(f"/api/0/teams/{org}/repo-control/projects/", 201, payload={
            "name": slug, "slug": slug, "platform": "go",
        })
    projects = [
        ["catalog-alpha", "catalog-beta"], ["catalog-alpha"], ["catalog-beta"], ["catalog-alpha"],
        ["catalog-alpha", "catalog-beta"],
    ]
    api = f"/api/0/organizations/{org}/releases/"
    for index, linked in enumerate(projects):
        request(api, 201, payload={
            "version": f"catalog-v{index}@1", "ref": f"refs/tags/catalog-{index}", "projects": linked,
        })
    state["release_catalog"] = {"projects": projects}
    state["release_catalog"]["reference"] = catalog_slice(state)
    print("GlitchTip returned ordered release catalogs, totals and working forward and reverse links.")


def verify_catalog_tied_timestamps(state):
    route = "/api/0/organizations/tied-catalog/releases/?limit=100"
    def tied_page(target):
        items, links, hits = read_catalog_page(target, state["token"])
        assert hits == 205 and all(not release["projects"] for release in items)
        return [release["version"] for release in items], links

    first, first_links = tied_page(route)
    second, middle_links = tied_page(first_links["next"])
    last, last_links = tied_page(middle_links["next"])
    assert [len(first), len(second), len(last)] == [100, 100, 5]
    assert set(first + second + last) == {f"tied-catalog@{index:03d}" for index in range(205)}
    assert first_links["previous"] is None and last_links["next"] is None
    replay_middle, replay_middle_links = tied_page(last_links["previous"])
    replay_first, replay_first_links = tied_page(replay_middle_links["previous"])
    assert second == replay_middle and first == replay_first
    assert replay_first_links["previous"] is None
    assert tied_page(replay_middle_links["next"])[0] == last
    print("GoodSentry traversed and reversed 205 releases with the same timestamp without duplicates.")


def verify_switched_catalog(state, producer):
    org_link, project_link = state["release_catalog"][producer]
    expect_catalog_page(org_link, state, [2, 1], 5)
    expect_catalog_page(project_link, state, [1, 0], 4)
    print(f"Release catalog resumed both cursors issued by {producer}.")


def issue_deploy_tokens():
    member = session_check.Browser(base)
    member.request(session_check.SESSION_API, 401)
    member.request(session_check.ACCOUNT_API + "/login", method="POST", payload={
        "email": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    issued = {}
    for scope in ("project:write", "project:admin"):
        issued[scope] = json.loads(request("/api/0/api-tokens/", 201, payload={
            "scopes": [scope], "label": "deployment API verifier",
        }))["token"]
    for scope in ("project:write", "project:releases"):
        issued["member-" + scope] = member.document("/api/0/api-tokens/", 201, method="POST", payload={
            "scopes": [scope], "label": "deployment role verifier",
        })["token"]
    return issued


def verify_deploy_api_permissions(state, path, *, reference=False):
    client = session_check.Browser(base)
    tokens = state["deploy_api"]["tokens"]
    fixture = state["release_api"]
    reference_no_bearer = (401, 403) if reference else 401
    for token, get_status, post_status in (
        ("", 401, reference_no_bearer),
        (fixture["revoked"], 401, reference_no_bearer),
        (fixture["insufficient"], 403, 403),
        (fixture["outsider"], 404, 404),
    ):
        headers = release_bearer(token)
        client.request(path, get_status, headers=headers)
        client.request(path, post_status, method="POST", payload={"environment": "rejected"}, headers=headers)
    member_path = "/api/0/organizations/tied-catalog/releases/tied-catalog%40001/deploys"
    forbidden = release_bearer(tokens["member-project:write"])
    client.request(member_path, 403, headers=forbidden)
    client.request(member_path, 403, method="POST", payload={"environment": "rejected"}, headers=forbidden)
    allowed = release_bearer(tokens["member-project:releases"])
    assert client.document(member_path, headers=allowed) == []
    for scope in ("project:write", "project:admin"):
        client.request(path, headers=release_bearer(tokens[scope]))
    valid_bearer = release_bearer(tokens["project:write"])
    client.request(path, 422, method="POST", payload={"dateStarted": "2026-11-30T06:00:00Z"}, headers=valid_bearer)
    client.request(path, 422, method="POST", payload={"environment": "rejected", "dateFinished": "invalid"},
                   headers=valid_bearer)


def create_deploy_api_records(state, path, phase):
    tokens = state["deploy_api"]["tokens"]
    first = {
        "environment": phase + "-prepare", "url": "https://deploy.example.test/" + phase,
        "dateStarted": "2026-11-30T06:25:33.125Z", "dateFinished": "2026-11-30T06:27:00Z",
    }
    second = {"environment": phase + "-optional"}
    def send(target, payload, scope):
        return session_check.Browser(base).document(target, 201, method="POST", payload=payload,
                                                    headers=release_bearer(tokens[scope]))

    with ThreadPoolExecutor(max_workers=2) as executor:
        with_dates = executor.submit(send, path.rstrip("/"), first, "project:write")
        without_dates = executor.submit(send, path, second, "project:admin")
        explicit, optional = with_dates.result(), without_dates.result()
    assert explicit["id"] != optional["id"]
    assert set(explicit) == set(optional) == {"id", "environment", "url", "dateStarted", "dateFinished", "dateCreated"}
    assert explicit["environment"] == first["environment"] and explicit["url"] == first["url"]
    for key in ("dateStarted", "dateFinished"):
        expect_same_release_date(datetime.fromisoformat(explicit[key]), datetime.fromisoformat(first[key]))
    assert optional["environment"] == second["environment"] and optional["url"] == ""
    assert optional["dateStarted"] is None and optional["dateFinished"] is None
    return explicit, optional


def observe_deploy_api(state):
    fixture = state["deploy_api"]
    endpoint = deployment_api(state, fixture["version"])
    client = session_check.Browser(base)
    token = release_bearer(state["token"])
    for path in (endpoint + "deploys/", endpoint + "deploys"):
        actual = {str(item["id"]): item for item in client.document(path, headers=token)}
        assert len(actual) == len(fixture["deploys"])
        for item in fixture["deploys"]:
            read = actual[str(item["id"])]
            assert set(item) == set(read) and type(item["id"]) is type(read["id"])
            for field in ("environment", "url"):
                assert read[field] == item[field]
            for field in ("dateCreated", "dateStarted", "dateFinished"):
                if item[field] is None:
                    assert read[field] is None
                else:
                    expect_same_release_date(datetime.fromisoformat(read[field]), datetime.fromisoformat(item[field]))
    release = client.document(endpoint, headers=token)
    assert release["ref"] == fixture["ref"] and release["deployCount"] == len(fixture["deploys"])
    assert release["commitCount"] == 1 and release["data"]["commits"][0]["id"] == fixture["commit"]


def seed_deploy_api(state):
    version = "deployment-records@1"
    ref = "refs/tags/deployment-records-1"
    group = state["manual_release"]
    endpoint = deployment_api(state, version)
    request(manual_release_endpoint(state, group), 201, payload={"version": version, "ref": ref})
    commit = "f" * 40
    request(endpoint + "commits/", payload=[{"id": commit, "message": "Preserve deployment fixture commit"}])
    state["deploy_api"] = {"version": version, "ref": ref, "commit": commit,
                           "tokens": issue_deploy_tokens(), "deploys": []}
    verify_deploy_api_permissions(state, endpoint + "deploys/", reference=True)
    state["deploy_api"]["deploys"] = list(create_deploy_api_records(state, endpoint + "deploys/", "reference"))
    observe_deploy_api(state)
    print("GlitchTip created and listed API deployments with and without a trailing slash.")


def verify_candidate_deploy_api(state):
    fixture = state["deploy_api"]
    path = deployment_api(state, fixture["version"]) + "deploys/"
    observe_deploy_api(state)
    verify_deploy_api_permissions(state, path)
    fixture["deploys"].extend(create_deploy_api_records(state, path, "candidate"))
    observe_deploy_api(state)
    details = html.unescape(request(f"/projects/{state['manual_release']['id']}/releases?" + urlencode({
        "version": fixture["version"],
    }), headers=candidate_authorization()))
    assert len(candidate_deployments(details)) == 4 and f'data-commit-id="{fixture["commit"]}"' in details


def verify_commit_api_permissions(state, path, *, reference=False):
    client = session_check.Browser(base)
    tokens = state["deploy_api"]["tokens"]
    fixture = state["release_api"]
    no_bearer = (401, 403) if reference else 401
    ordinary = [{"id": "denied-commit", "message": "This commit should never be stored"}]
    for token, get_status, post_status in (
        ("", 401, no_bearer), (fixture["revoked"], 401, no_bearer),
        (fixture["insufficient"], 403, 403), (fixture["outsider"], 404, 404),
    ):
        headers = release_bearer(token)
        client.request(path, get_status, headers=headers)
        client.request(path, post_status, method="POST", payload=ordinary, headers=headers)
    tied = "/api/0/organizations/tied-catalog/releases/tied-catalog%40001/commits"
    member_write = release_bearer(tokens["member-project:write"])
    client.request(tied, 403, headers=member_write)
    client.request(tied, 403, method="POST", payload=ordinary, headers=member_write)
    assert client.document(tied, headers=release_bearer(tokens["member-project:releases"])) == []
    client.request(path, 422, method="POST", payload=[{"message": "missing ID"}],
                   headers=release_bearer(tokens["project:write"]))
    client.request(path, 422, method="POST", payload=[{"id": "not-saved", "authorName": None}],
                   headers=release_bearer(tokens["project:admin"]))


def verify_legacy_commit_api(state):
    path = "/api/0/organizations/tied-catalog/releases/tied-catalog%40002/commits/"
    commits = session_check.Browser(base).document(path, headers=release_bearer(state["token"]))
    assert commits == [
        {"id": "legacy-absent", "message": "", "dateCreated": None, "authorName": None, "authorEmail": None},
        {"id": "legacy-null", "message": None, "dateCreated": None, "authorName": None, "authorEmail": None},
        {"id": "legacy-alias", "message": "", "dateCreated": "2025-01-01T00:00:00Z",
         "authorName": "Legacy Author", "authorEmail": "legacy-author@example.test"},
    ]


def verify_commit_api(state, expected):
    sample = state["commit_api"]
    endpoint = deployment_api(state, sample["version"])
    client = session_check.Browser(base)
    auth = release_bearer(state["token"])
    kept = expected[:1000]
    for path in (endpoint + "commits/", endpoint + "commits"):
        results = client.document(path, headers=auth)
        assert len(results) == len(kept)
        for found, supplied in zip(results, kept):
            assert found == {
                "id": supplied["id"], "message": supplied.get("message", ""),
                "authorName": supplied.get("authorName", ""), "authorEmail": supplied.get("authorEmail", ""),
                "dateCreated": None,
            }
    detail = client.document(endpoint, headers=auth)
    assert detail["version"] == sample["version"] and detail["ref"] == sample["ref"]
    assert detail["deployCount"] == 1 and detail["commitCount"] == len(expected)
    deploys = client.document(endpoint + "deploys/", headers=auth)
    assert [str(item["id"]) for item in deploys] == [sample["deploy"]]


def write_commit_api(state, label, *, reference=False):
    client = session_check.Browser(base)
    endpoint = deployment_api(state, state["commit_api"]["version"])
    tokens = state["deploy_api"]["tokens"]
    write = release_bearer(tokens["project:write"])
    admin = release_bearer(tokens["project:admin"])
    verify_commit_api_permissions(state, endpoint + "commits/", reference=reference)
    empty = client.document(endpoint + "commits", method="POST", payload=[], headers=admin)
    assert empty["commitCount"] == 0 and empty["deployCount"] == 1
    verify_commit_api(state, [])
    commits = [{"id": f"{label}-{index:04d}"} for index in range(1001)]
    commits[0].update({"message": "Initial record", "authorName": "Fixture Author", "authorEmail": "author@example.test"})
    commits[7].update({"message": "Eighth record"})
    for path, token in ((endpoint + "commits/", write), (endpoint + "commits", admin)):
        new = client.document(path, method="POST", payload=commits, headers=token)
        assert len(new["data"]["commits"]) == 1000 and new["commitCount"] == 1001 and new["deployCount"] == 1
    verify_commit_api(state, commits)
    verify_legacy_commit_api(state)
    return commits


def seed_commit_api(state):
    version = "ordered-rest@1"
    ref = "refs/tags/ordered-rest-1"
    project = manual_release_endpoint(state, state["manual_release"])
    request(project, 201, payload={"version": version, "ref": ref})
    deploy = json.loads(request(deployment_api(state, version) + "deploys/", 201, payload={
        "environment": "keep-original-deployment",
    }))
    state["commit_api"] = {"version": version, "ref": ref, "deploy": str(deploy["id"])}
    state["commit_api"]["expected"] = write_commit_api(state, "reference", reference=True)
    print("GlitchTip REST retained 1000 ordered commits while recording the full count of 1001.")


def verify_candidate_commit_api(state):
    verify_commit_api(state, state["commit_api"]["expected"])
    state["commit_api"]["expected"] = write_commit_api(state, "candidate")
    print("GoodSentry REST accepted, cleared and replaced the ordered commit list while retaining its deployment.")


def register_delete_fixture(state, label):
    org = state["org"]
    slug = f"release-delete-{label}"
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": slug, "slug": slug, "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{org}/{slug}/keys/"))
    version = slug + "@1"
    endpoint = deployment_api(state, version)
    request(f"/api/0/organizations/{org}/releases/", 201, payload={
        "version": version, "ref": "refs/tags/" + slug, "projects": [slug, "control"],
    })
    request(endpoint + "commits/", payload=[{"id": "local-deletion-commit"}])
    request(endpoint + "deploys/", 201, payload={"environment": "local-deletion-fixture"})
    fixture = {"version": version, "slug": slug, "id": project["id"], "dsn": keys[0]["dsn"]["public"]}
    fixture["event"] = send_exception(fixture, release=version)
    fixture["issue"] = grouping_reference_event(state, fixture, fixture["event"])
    reference_event_release(state, fixture, fixture["event"], version)
    resolved = json.loads(request(issue_detail_path(state, fixture["issue"]), method="PUT", payload={
        "status": "resolved", "statusDetails": {"inRelease": version},
    }))
    assert resolved["status"] == "resolved" and resolved["statusDetails"]["inRelease"] == version
    return fixture


def release_delete_paths(state, fixture):
    version = quote(fixture["version"], safe="")
    org = state["org"]
    return (
        deployment_api(state, fixture["version"]),
        f"/api/0/projects/{org}/{fixture['slug']}/releases/{version}/",
        f"/api/0/projects/{org}/control/releases/{version}/",
    )


def exercise_release_delete(state, fixture, use_project, *, reference=False):
    client = session_check.Browser(base)
    good = release_bearer(state["token"])
    paths = release_delete_paths(state, fixture)
    endpoint = paths[use_project]
    controls = state["release_api"]
    no_bearer = (401, 403) if reference else 401
    for token, status in (("", no_bearer), (controls["revoked"], no_bearer),
                          (controls["insufficient"], 403), (controls["outsider"], 404)):
        client.request(endpoint, status, method="DELETE", headers=release_bearer(token))
    missing_assoc = f"/api/0/projects/{state['org']}/synthetic-backend/releases/{quote(fixture['version'], safe='')}/"
    client.request(missing_assoc, 404, method="DELETE", headers=good)
    before = client.document(endpoint, headers=good)
    assert before["version"] == fixture["version"] and before["commitCount"] == before["deployCount"] == 1
    status, body = client.request(endpoint, 204, method="DELETE", headers=good)
    assert body == ""
    client.request(endpoint, 404, method="DELETE", headers=good)
    verify_deleted_release_api(state, fixture)


def verify_deleted_release_api(state, fixture):
    client = session_check.Browser(base)
    auth = release_bearer(state["token"])
    paths = release_delete_paths(state, fixture)
    for path in (*paths, paths[0] + "deploys/", paths[0] + "commits/"):
        client.request(path, 404, headers=auth)


def verify_glitchtip_deleted_release(state, fixture):
    verify_deleted_release_api(state, fixture)
    assert grouping_reference_event(state, fixture, fixture["event"]) == fixture["issue"]
    reference_event_release(state, fixture, fixture["event"], fixture["version"])
    details = reference_status(state, fixture["issue"])
    assert details["status"] == "resolved"
    assert details["firstRelease"] is None and details["lastRelease"] is None
    assert details["statusDetails"] == {}
    versions = project_release_versions(state, fixture["slug"])
    assert fixture["version"] not in versions


def read_protected_release_artifact(state):
    endpoint = "/api/0/organizations/tied-catalog/releases/tied-catalog%40003/files/"
    items = session_check.Browser(base).document(endpoint, headers=release_bearer(state["token"]))
    assert len(items) == 1 and items[0]["name"] == "release-only-fixture.js"
    return items[0]["id"]


def verify_delete_ingestion_race(state):
    fixture = state["delete_api_race"]
    endpoint = release_delete_paths(state, fixture)[0]
    auth = release_bearer(state["token"])
    client = session_check.Browser(base)
    with ThreadPoolExecutor(max_workers=2) as executor:
        delivery = executor.submit(send_exception, fixture, release=fixture["version"])
        removal = executor.submit(client.request, endpoint, 204, method="DELETE", headers=auth)
        event = delivery.result()
        removal.result()
    status, body = client.request(endpoint, (200, 404), headers=auth)
    if status == 200:
        release = json.loads(body)
        assert release["ref"] is None and release["commitCount"] == release["deployCount"] == 0
        assert {project["slug"] for project in release["projects"]} == {fixture["slug"]}
    headers = candidate_authorization()
    for event_id in (fixture["event"], event):
        occurrence = html.unescape(request(f"/projects/{fixture['id']}/issues/{fixture['issue']}/events/{event_id}", headers=headers))
        assert fixture["version"] in occurrence and expected_message in occurrence
    fixture.update({"new_event": event, "release_present": status == 200})
    print("GoodSentry kept both events through concurrent release deletion and SDK delivery.")


def seed_release_delete_api(state):
    state["protected_release_artifact"] = read_protected_release_artifact(state)
    state["delete_api_race"] = register_delete_fixture(state, "race")
    for label in ("delete_api_reference", "delete_api_candidate"):
        state[label] = [register_delete_fixture(state, label.replace("_", "-") + f"-{i}") for i in range(2)]
    for scope, fixture in enumerate(state["delete_api_reference"]):
        exercise_release_delete(state, fixture, scope, reference=True)
        verify_glitchtip_deleted_release(state, fixture)
    print("GlitchTip deleted two releases and preserved their captured and resolved issues and historical event tags.")


def verify_candidate_deleted_release(state, fixture):
    verify_deleted_release_api(state, fixture)
    headers = candidate_authorization()
    issue = f"/projects/{fixture['id']}/issues/{fixture['issue']}"
    page = request(issue, headers=headers)
    assert 'data-issue-status="resolved"' in page
    occurrence = html.unescape(request(issue + "/events/" + fixture["event"], headers=headers))
    assert fixture["version"] in occurrence and expected_message in occurrence
    assert "/releases?version=" not in occurrence
    catalog = html.unescape(request(f"/projects/{fixture['id']}/releases", headers=headers))
    assert fixture["version"] not in catalog


def verify_candidate_release_deletion(state):
    for fixture in state["delete_api_reference"]:
        verify_candidate_deleted_release(state, fixture)
    for scope, fixture in enumerate(state["delete_api_candidate"]):
        candidate_event_release(fixture, fixture, project_name=fixture["slug"])
        exercise_release_delete(state, fixture, scope)
        verify_candidate_deleted_release(state, fixture)
    print("GoodSentry deleted two releases while preserving their projects, issues and event tags.")
    protected_route = "/api/0/organizations/tied-catalog/releases/tied-catalog%40003/"
    client = session_check.Browser(base)
    auth = release_bearer(state["token"])
    before = client.document(protected_route, headers=auth)
    client.request(protected_route, 409, method="DELETE", headers=auth)
    assert client.document(protected_route, headers=auth) == before
    verify_delete_ingestion_race(state)


def team_delete_path(organization, slug):
    return f"/api/0/teams/{organization}/{slug}/"


def team_delete_project_keys(state, project):
    return f"/api/0/projects/{state['org']}/{project['slug']}/keys/"


def seed_team_delete_api(state):
    org = state["org"]
    org_id = json.loads(request(f"/api/0/organizations/{org}/"))["id"]
    grant = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["team:admin"], "label": "Team deletion replacement verifier",
    }))
    write_only = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["team:write"], "label": "Team deletion wrong-scope fixture",
    }))
    token = release_bearer(grant["token"])
    fixture = {"org_id": org_id, "token": token, "wrong_scope": release_bearer(write_only["token"])}
    for phase in ("reference", "candidate", "browser"):
        team_slug = f"detach-{phase}"
        team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": team_slug}))
        project = json.loads(request(f"/api/0/teams/{org}/{team_slug}/projects/", 201, payload={
            "name": f"Team Detach {phase.title()}", "platform": "go",
        }))
        key, = json.loads(request(team_delete_project_keys(state, project)))
        project["dsn"] = key["dsn"]["public"]
        event = send_exception(project)
        issue = grouping_reference_event(state, project, event)
        assert reference_status(state, issue, "resolved")["status"] == "resolved"
        assert update_reference_assignment(state, issue, f"team:{team_slug}")["assignedTo"]["id"] == team["id"]
        fixture[phase] = {"team": team_slug, "team_id": team["id"], "project": project,
                          "event": event, "issue": issue}
    control_slug = fixture["candidate"]["team"]
    control_org = state["lookup_control_org"]
    control = json.loads(request(f"/api/0/organizations/{control_org}/teams/", 201, payload={"slug": control_slug}))
    fixture["control_path"] = team_delete_path(control_org, control_slug)
    fixture["control_id"] = control["id"]
    client = session_check.Browser(base)
    client.request(session_check.SESSION_API, 401)
    path = team_delete_path(org_id, fixture["reference"]["team"])
    client.request(path, 401, method="DELETE")
    client.request(path, 403, method="DELETE", headers=fixture["wrong_scope"])
    assert client.request(path, 204, method="DELETE", headers=token)[1] == ""
    client.request(path, 404, method="DELETE", headers=token)
    preserved = reference_status(state, fixture["reference"]["issue"])
    assert preserved["assignedTo"] is None and preserved["status"] == "resolved"
    state["team_delete_api"] = fixture
    print("GlitchTip deleted the selected team, preserving its project, key and old resolved issue.")


def verify_candidate_team_delete_api(state):
    fixture = state["team_delete_api"]
    client = session_check.Browser(base)
    candidate = fixture["candidate"]
    path = team_delete_path(fixture["org_id"], candidate["team"])
    client.request(path, 401, method="DELETE")
    _, denied = client.request(path, 403, method="DELETE", headers=fixture["wrong_scope"])
    assert "your token grants none" in denied
    read_headers = release_bearer(state["token"])
    organization_path = f"/api/0/organizations/{state['org']}/"
    before = client.document(organization_path, headers=read_headers)
    assert any(team["id"] == candidate["team_id"] for team in before["teams"])
    assert all(team["slug"] != fixture["reference"]["team"] for team in before["teams"])

    ready = Barrier(2)

    def delete_once():
        browser = session_check.Browser(base)
        ready.wait(timeout=5)
        return browser.request(path, (204, 404), method="DELETE", headers=fixture["token"])

    with ThreadPoolExecutor(max_workers=2) as workers:
        attempts = [workers.submit(delete_once) for _ in range(2)]
        results = [attempt.result() for attempt in attempts]
    assert sorted(status for status, _ in results) == [204, 404]
    assert next(body for status, body in results if status == 204) == ""

    after = client.document(organization_path, headers=read_headers)
    assert {team["id"] for team in after["teams"]} == {
        team["id"] for team in before["teams"] if team["id"] != candidate["team_id"]
    }
    assert client.document(fixture["control_path"], headers=read_headers)["id"] == fixture["control_id"]
    for record in (fixture["reference"], candidate):
        project = record["project"]
        key, = client.document(team_delete_project_keys(state, project), headers=read_headers)
        assert key["dsn"]["public"] == project["dsn"]
        issue_url = f"/projects/{project['id']}/issues/{record['issue']}"
        page = request(issue_url, headers=candidate_authorization())
        assert 'data-assigned-team-id="0"' in page
        assert record["event"] in page and 'data-issue-status="resolved"' in page
        record["candidate_event"] = send_exception(project)
    print("GoodSentry deleted exactly one scoped team under concurrent requests, then ingested on unchanged DSNs.")

    browser = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, "candidate")
    selected = fixture["browser"]
    settings = f"/{state['org']}/settings/teams/{selected['team']}/settings"
    review = settings + "/delete"
    _, page = browser.request(settings)
    assert f'href="{review}">Review deletion</a>' in page
    _, confirm = browser.request(review)
    assert f'href="{settings}">Cancel</a>' in confirm
    assert f'name="team_id" value="{selected["team_id"]}"' in confirm
    assert browser.document(team_delete_path(state["org"], selected["team"]))["id"] == selected["team_id"]
    browser.request(review, 404, method="POST", form={"team_id": candidate["team_id"]})
    _, directory = browser.request(review, method="POST", form={"team_id": selected["team_id"]})
    assert "<h1>Teams</h1>" in directory
    browser.request(team_delete_path(state["org"], selected["team"]), 404)
    print("GoodSentry browser confirmation removed its selected team and returned to Teams.")


def verify_team_delete_api_on_return(state):
    fixture = state["team_delete_api"]
    client = session_check.Browser(base)
    read_headers = release_bearer(state["token"])
    assert client.document(fixture["control_path"], headers=read_headers)["id"] == fixture["control_id"]
    for record in (fixture["reference"], fixture["candidate"]):
        project = record["project"]
        client.request(team_delete_path(state["org"], record["team"]), 404, headers=read_headers)
        key, = client.document(team_delete_project_keys(state, project), headers=read_headers)
        assert key["dsn"]["public"] == project["dsn"]
        actual = reference_status(state, record["issue"])
        # The new SDK event reopened the resolved issue after deletion preserved its state.
        assert actual["status"] == "unresolved" and actual["assignedTo"] is None
        assert grouping_reference_event(state, project, record["event"]) == record["issue"]
        # Ingest after the reverse swap too, through the retained public DSN.
        new_event = send_exception(project)
        assert grouping_reference_event(state, project, record["candidate_event"]) == record["issue"]
        assert grouping_reference_event(state, project, new_event) == record["issue"]
    print("Returning GlitchTip read the candidate deletion, retained issues and bidirectional SDK events.")
    selected = fixture["browser"]
    client.request(team_delete_path(state["org"], selected["team"]), 404, headers=read_headers)
    key, = client.document(team_delete_project_keys(state, selected["project"]), headers=read_headers)
    assert key["dsn"]["public"] == selected["project"]["dsn"]
    earlier = reference_status(state, selected["issue"])
    assert earlier["status"] == "resolved" and earlier["assignedTo"] is None
    assert grouping_reference_event(state, selected["project"], selected["event"]) == selected["issue"]
    print("Returning GlitchTip read the team deletion via browser, preserving the original project, DSN and issue.")


def seed_team_projects_browser_add(state):
    org = state["org"]
    source, target = "add-project-source", "add-project-target"
    for team in (source, target):
        request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": team})
    fixture = {"source": source, "target": target}
    for actor in ("reference", "candidate"):
        project = json.loads(request(f"/api/0/teams/{org}/{source}/projects/", 201, payload={
            "name": f"Team Project Link {actor.title()}", "platform": "go",
        }))
        path = f"/api/0/projects/{org}/{project['slug']}/"
        key, = json.loads(request(path + "keys/"))
        fixture[actor] = {"project": project, "path": path, "key": key}
    reference = fixture["reference"]
    linked = json.loads(request(reference["path"] + f"teams/{target}/", 201, payload={}))
    assert {team["slug"] for team in linked["teams"]} == {source, target}
    state["team_projects_browser_add"] = fixture
    print("GlitchTip linked a project from the source team to an independent target team.")


def verify_candidate_team_projects_browser_add(state):
    fixture = state["team_projects_browser_add"]
    reader = release_bearer(state["token"])
    candidate = fixture["candidate"]
    project = candidate["project"]
    browser = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, "candidate")
    path = f"/{state['org']}/settings/teams/{fixture['target']}/projects"
    _, view = browser.request(path)
    assert f'value="{project["id"]}">{project["name"]}</option>' in view
    reference = fixture["reference"]["project"]
    assert f'value="{reference["id"]}">{reference["name"]}</option>' not in view
    _, updated = browser.request(path, method="POST", form={"project_id": project["id"]})
    assert f'href="/projects/{project["id"]}">{project["name"]}</a>' in updated
    assert f'value="{project["id"]}">{project["name"]}</option>' not in updated
    key, = browser.document(candidate["path"] + "keys/", headers=reader)
    assert key["id"] == candidate["key"]["id"] and key["dsn"]["public"] == candidate["key"]["dsn"]["public"]
    print("GoodSentry Team Projects linked the selected project and preserved its public DSN.")


def verify_team_projects_browser_add_on_return(state):
    fixture = state["team_projects_browser_add"]
    public = session_check.Browser(base)
    reader = release_bearer(state["token"])
    for label in ("reference", "candidate"):
        record = fixture[label]
        links = public.document(record["path"] + "teams/", headers=reader)
        assert {team["slug"] for team in links} == {fixture["source"], fixture["target"]}
        key, = public.document(record["path"] + "keys/", headers=reader)
        assert key["id"] == record["key"]["id"] and key["dsn"]["public"] == record["key"]["dsn"]["public"]
    print("Returning GlitchTip read the two project attachments and original project DSNs.")


def seed_team_projects_browser_remove(state):
    org = state["org"]
    team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "remove-project-target"}))
    fixture = {"team": team}
    for label in ("reference", "candidate"):
        project = json.loads(request(f"/api/0/teams/{org}/{team['slug']}/projects/", 201, payload={
            "name": f"Team Project Unlink {label.title()}", "platform": "go",
        }))
        path = f"/api/0/projects/{org}/{project['slug']}/"
        key, = json.loads(request(path + "keys/"))
        project["dsn"] = key["dsn"]["public"]
        event = send_exception(project)
        issue = grouping_reference_event(state, project, event)
        fixture[label] = {"project": project, "path": path, "key": key, "event": event, "issue": issue}
    chosen = fixture["reference"]
    result = json.loads(request(chosen["path"] + f"teams/{team['slug']}/", method="DELETE", payload={}))
    assert result["teams"] == []
    state["team_projects_browser_remove"] = fixture
    print("GlitchTip removed the reference project's last team link and retained its historical event and DSN.")


def verify_candidate_team_projects_browser_remove(state):
    fixture = state["team_projects_browser_remove"]
    candidate = fixture["candidate"]
    team = fixture["team"]
    project = candidate["project"]
    path = f"/{state['org']}/settings/teams/{team['slug']}/projects"
    review = path + f"/{project['id']}/remove"
    browser = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, "candidate")
    headers = release_bearer(state["token"])
    _, fresh = browser.request(path)
    assert f'href="{review}"' in fresh
    _, confirmation = browser.request(review)
    assert f'href="{path}">Cancel</a>' in confirmation
    assert f'name="team_id" value="{team["id"]}"' in confirmation
    old_links = browser.document(candidate["path"] + "teams/", headers=headers)
    assert [link["slug"] for link in old_links] == [team["slug"]]
    browser.request(review, 404, method="POST", form={"team_id": "9223372036854775807"})
    _, updated = browser.request(review, method="POST", form={"team_id": team["id"]})
    assert "No team projects" in updated
    assert browser.document(candidate["path"] + "teams/", headers=headers) == []
    browser.request(review, 404, method="POST", form={"team_id": team["id"]})
    key, = browser.document(candidate["path"] + "keys/", headers=headers)
    assert key["id"] == candidate["key"]["id"] and key["dsn"]["public"] == project["dsn"]
    candidate["new_event"] = send_exception(project)
    print("GoodSentry Team Projects removed only the selected link and accepted another SDK event on the original DSN.")


def verify_team_projects_browser_remove_on_return(state):
    fixture = state["team_projects_browser_remove"]
    public = session_check.Browser(base)
    headers = release_bearer(state["token"])
    for label in ("reference", "candidate"):
        record = fixture[label]
        project = record["project"]
        assert public.document(record["path"] + "teams/", headers=headers) == []
        assert public.document(record["path"], headers=headers)["id"] == project["id"]
        key, = public.document(record["path"] + "keys/", headers=headers)
        assert key["id"] == record["key"]["id"] and key["dsn"]["public"] == project["dsn"]
        assert grouping_reference_event(state, project, record["event"]) == record["issue"]
        if label == "candidate":
            assert grouping_reference_event(state, project, record["new_event"]) == record["issue"]
    print("Returning GlitchTip read both removals and the old and new project events on the original DSNs.")


def seed_organization_member_self_departure(browser, credentials):
    organization = json.loads(request("/api/0/organizations/", 201, payload={
        "name": "Organization REST Self Departure",
    }))
    root = f"/api/0/organizations/{organization['slug']}/"
    invitation = json.loads(request(root + "members/", 201, method="POST", payload={
        "email": credentials["email"], "orgRole": "member", "sendInvite": False,
    }))
    link = urlsplit(invitation["inviteLink"])
    assert link.scheme + "://" + link.netloc == base
    try:
        accepted = browser.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The intended self-departure fixture failed to accept its invitation") from None
    assert accepted["acceptInvite"] and accepted["orgUser"]["id"] == invitation["id"]
    personal_token = browser.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Self departure contract", "scopes": ["member:admin", "member:read"],
    })
    path = f"/api/0/organizations/{organization['id']}/members/{invitation['id']}/"
    return {"path": path, "token": release_bearer(personal_token["token"]),
            "id": invitation["id"], "slug": organization["slug"]}



def seed_pending_organization_invitation(organization, credentials):
    root = f"/api/0/organizations/{organization['slug']}/members/"
    invitation = json.loads(request(root, 201, method="POST", payload={
        "email": credentials["email"], "orgRole": "member", "sendInvite": False,
    }))
    assert invitation["pending"] and invitation["user"] is None
    link = urlsplit(invitation["inviteLink"])
    assert link.scheme + "://" + link.netloc == base
    accept = "/api/0" + link.path
    preview = session_check.Browser(base).document(accept)
    assert not preview["acceptInvite"] and preview["orgUser"]["id"] == invitation["id"]
    return {"id": invitation["id"], "path": root + invitation["id"] + "/",
            "accept": accept, "slug": organization["slug"]}


def seed_organization_ownership_recipient(root, role, actor, credentials):
    invitation = json.loads(request(root, 201, method="POST", payload={
        "email": credentials["email"], "orgRole": role, "sendInvite": False,
    }))
    link = urlsplit(invitation["inviteLink"])
    assert link.scheme + "://" + link.netloc == base
    try:
        accepted = actor.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The ownership transfer fixture could not accept its invitation") from None
    assert accepted["acceptInvite"] and accepted["orgUser"]["id"] == invitation["id"]
    return root + invitation["id"] + "/"


def seed_organization_member_removal(state):
    organization = json.loads(request("/api/0/organizations/", 201, payload={"name": "Linked Member Removal"}))
    org = organization["slug"]
    root = f"/api/0/organizations/{org}/"
    request(root + "teams/", 201, payload={"slug": "removal-team"})
    grant = json.loads(request("/api/0/api-tokens/", 201, payload={
        "label": "Linked member removal verifier", "scopes": ["member:admin", "member:read"],
    }))
    fixture = {"organization": organization, "root": root, "token": release_bearer(grant["token"])}
    pending_organization = json.loads(request("/api/0/organizations/", 201, payload={
        "name": "Pending Invitation Revocation",
    }))
    signup_credentials = {
        "email": "replacement-invite-signup@example.com", "password": "W7v-" + token_urlsafe(20),
    }
    signup_record = seed_pending_organization_invitation(pending_organization, signup_credentials)
    signup_record["credentials"] = signup_credentials
    fixture["registration_invite"] = signup_record
    ownership_org = json.loads(request("/api/0/organizations/", 201, payload={"name": "REST Ownership Transfer"}))
    ownership_root = f"/api/0/organizations/{ownership_org['slug']}/members/"
    original_owner, = [member for member in json.loads(request(ownership_root)) if member["isOwner"]]
    ownership = {"old": ownership_root + original_owner["id"] + "/", "slug": ownership_org["slug"]}
    users = json.loads((scratch / "linked-removal-fixture").read_text())
    bulk = json.loads(request("/api/0/organizations/", 201, payload={"name": "Bulk Browser Invitation Contract"}))
    bulk_root = f"/api/0/organizations/{bulk['slug']}/"
    bulk_team = json.loads(request(bulk_root + "teams/", 201, payload={"slug": "bulk-browser-invites"}))
    fixture["bulk_invites"] = {"slug": bulk["slug"], "root": bulk_root + "members/", "team": bulk_team["slug"],
                               "emails": [credentials["email"] for credentials in users.values()]}
    for label, credentials in users.items():
        browser = sign_in_removal_fixture_user({"credentials": credentials}, "reference")
        invite = json.loads(request(root + "members/", 201, payload={
            "email": credentials["email"], "orgRole": "member", "sendInvite": False,
            "teamRoles": [{"teamSlug": "removal-team"}],
        }))
        link = urlsplit(invite["inviteLink"])
        assert link.scheme + "://" + link.netloc == base
        try:
            membership = browser.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
        except AssertionError:
            raise AssertionError("The linked removal fixture failed to accept its invitation") from None
        assert membership["acceptInvite"] and membership["orgUser"]["id"] == invite["id"]
        identity = browser.document("/api/0/users/me/")
        retained = browser.document("/api/0/organizations/", 201, method="POST", payload={
            "name": f"Independent Member Removal {label.title()}",
        })
        project = json.loads(request(f"/api/0/teams/{org}/removal-team/projects/", 201, payload={
            "name": f"Member Removal {label.title()}", "platform": "go",
        }))
        key_path = f"/api/0/projects/{org}/{project['slug']}/keys/"
        key, = json.loads(request(key_path))
        project["dsn"] = key["dsn"]["public"]
        event = send_exception(project)
        issue = grouping_reference_event(state | {"org": org}, project, event)
        issue_path = f"/api/0/organizations/{org}/issues/{issue}/"
        assigned = json.loads(request(issue_path, method="PUT", payload={"assignedTo": credentials["email"]}))
        assert assigned["assignedTo"]["email"] == credentials["email"]
        pending_invite = seed_pending_organization_invitation(pending_organization, credentials)
        role = "manager" if label == "reference" else "member"
        ownership[label] = seed_organization_ownership_recipient(ownership_root, role, browser, credentials)
        if label == "reference":
            manager_grant = browser.document("/api/0/api-tokens/", 201, method="POST", payload={
                "label": "Designated ownership transfer", "scopes": ["member:admin"],
            })
            ownership["manager_token"] = release_bearer(manager_grant["token"])
        if label == "candidate":
            fixture["self_departure"] = seed_organization_member_self_departure(browser, credentials)
        fixture[label] = {"credentials": credentials, "retained": retained, "pending_invite": pending_invite,
                          "account": identity["id"], "id": invite["id"],
                          "member_path": f"{root}members/{invite['id']}/", "project": project,
                          "issue": issue, "issue_path": issue_path, "event": event, "key": key, "key_path": key_path}
    selected = fixture["reference"]
    client = session_check.Browser(base)
    assert client.request(selected["member_path"], 204, method="DELETE", headers=fixture["token"])[1] == ""
    client.request(selected["member_path"], 404, method="DELETE", headers=fixture["token"])
    pending = selected["pending_invite"]
    assert client.request(pending["path"], 204, method="DELETE", headers=fixture["token"])[1] == ""
    client.request(pending["accept"], 404)
    assert json.loads(request(selected["issue_path"]))["assignedTo"] is None
    moved = client.document(ownership["reference"] + "set_owner/", method="POST", headers=fixture["token"])
    assert moved["isOwner"] and moved["role"] == "manager"
    assert not client.document(ownership["old"], headers=fixture["token"])["isOwner"]
    fixture["ownership"] = ownership
    state["linked_member_removal"] = fixture
    print("GlitchTip removed the linked membership and cleared the person assignment while retaining the project and issue.")


def sign_in_removal_fixture_user(record, phase):
    if phase == "candidate":
        return sign_in_for_account_token_catalog(record, phase)
    browser = session_check.Browser(base)
    browser.request(session_check.SESSION_API, 401)
    path = session_check.ACCOUNT_API + "/login"
    credentials = record["credentials"]
    status, _ = browser.request(path, (200, 429), method="POST", payload=credentials)
    if status == 429:
        print("Waiting for the pinned sign-in window before checking the retained member account.")
        time.sleep(61)
        browser.request(path, method="POST", payload=credentials)
    return browser


def verify_removed_account(fixture, record, phase):
    browser = sign_in_removal_fixture_user(record, phase)
    assert browser.document("/api/0/users/me/")["id"] == record["account"]
    browser.request(fixture["root"], 404)
    separate = f"/api/0/organizations/{record['retained']['slug']}/"
    assert browser.document(separate)["id"] == record["retained"]["id"]


def verify_candidate_organization_member_removal(state):
    fixture = state["linked_member_removal"]
    candidate = fixture["candidate"]
    token = fixture["token"]
    client = session_check.Browser(base)
    ref_path = fixture["reference"]["member_path"]
    client.request(ref_path, 404, headers=token)
    assert client.document(candidate["member_path"], headers=token)["user"]["id"] == candidate["account"]
    browser = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, "candidate")
    roster = f"/{fixture['organization']['slug']}/settings/members"
    review = roster + f"/{candidate['id']}/remove"
    _, members = browser.request(roster)
    assert f'href="{review}"' in members
    _, confirmation = browser.request(review)
    assert f'href="{roster}">Cancel</a>' in confirmation
    assert f'name="member_id" value="{candidate["id"]}"' in confirmation
    browser.request(review, method="HEAD")
    browser.request(review, 400, method="POST", form={"member_id": "9223372036854775807"})
    assert client.document(candidate["member_path"], headers=token)["id"] == candidate["id"]
    print("GoodSentry Members confirmation left the selected membership intact after GET, HEAD and an invalid form.")
    route = f"/api/0/organizations/{fixture['organization']['id']}/members/{candidate['id']}/"
    assert client.request(route, 204, method="DELETE", headers=token)[1] == ""
    client.request(route, 404, method="DELETE", headers=token)
    for label in ("reference", "candidate"):
        record = fixture[label]
        verify_removed_account(fixture, record, "candidate")
        client.request(record["member_path"], 404, headers=token)
        scoped_project = record["project"]
        headers = release_bearer(state["token"])
        key, = client.document(record["key_path"], headers=headers)
        assert key["id"] == record["key"]["id"] and key["dsn"]["public"] == scoped_project["dsn"]
        path = f"/projects/{scoped_project['id']}/issues/{record['issue']}"
        page = request(path, headers=candidate_authorization())
        assert 'data-assigned-person-id="0"' in page and record["event"] in page
        record["new_event"] = send_exception(scoped_project)
    print("GoodSentry removed the selected membership and accepted new events on the two original DSNs.")
    self_departure = fixture["self_departure"]
    leaving = sign_in_removal_fixture_user(candidate, "candidate")
    roster = f"/{self_departure['slug']}/settings/members"
    review = roster + f"/{self_departure['id']}/leave"
    _, members = leaving.request(roster)
    assert f'href="{review}">Leave</a>' in members
    _, confirmation = leaving.request(review)
    assert f'href="{roster}">Cancel</a>' in confirmation
    assert f'name="member_id" value="{self_departure["id"]}"' in confirmation
    leaving.request(review, method="HEAD")
    leaving.request(review, 400, method="POST", form={"member_id": "9223372036854775807"})
    assert client.document(self_departure["path"], headers=self_departure["token"])["id"] == self_departure["id"]
    print("GoodSentry browser Leave review, HEAD and an invalid form kept the existing self membership intact.")
    assert client.request(self_departure["path"], 204, method="DELETE", headers=self_departure["token"])[1] == ""
    client.request(self_departure["path"], 404, method="DELETE", headers=self_departure["token"])
    print("GoodSentry accepted the scoped Member's departure and retained the preexisting delegated proof.")
    pending = candidate["pending_invite"]
    client.request(fixture["reference"]["pending_invite"]["accept"], 404)
    assert client.document(pending["accept"])["orgUser"]["id"] == pending["id"]
    roster = f"/{pending['slug']}/settings/members"
    review = roster + f"/{pending['id']}/revoke-invite"
    _, members = browser.request(roster)
    assert f'href="{review}"' in members
    _, confirmation = browser.request(review)
    assert f'href="{roster}">Cancel</a>' in confirmation and "Remove invite?" in confirmation
    assert f'name="member_id" value="{pending["id"]}"' in confirmation
    browser.request(review, method="HEAD")
    browser.request(review, 400, method="POST", form={"member_id": "9223372036854775807"})
    assert client.document(pending["accept"])["orgUser"]["id"] == pending["id"]
    print("GoodSentry pending invite confirmation remained read-only and kept the existing invite valid.")
    assert client.request(pending["path"], 204, method="DELETE", headers=token)[1] == ""
    client.request(pending["path"], 404, method="DELETE", headers=token)
    client.request(pending["accept"], 404)
    leaving.request(pending["accept"], 404, method="POST", payload={"acceptInvite": True})
    assert leaving.document("/api/0/users/me/")["id"] == candidate["account"]
    print("GoodSentry revoked the scoped invitation and retained the intended account.")
    ownership = fixture["ownership"]
    assert client.document(ownership["reference"], headers=token)["isOwner"]
    target_id = ownership["candidate"].rstrip("/").rsplit("/", 1)[1]
    detail = f"/{ownership['slug']}/settings/members/{target_id}"
    review = detail + "/transfer-ownership"
    _, member = browser.request(detail)
    assert f'href="{review}">Transfer ownership</a>' in member
    _, confirmation = browser.request(review)
    assert f'href="{detail}">Cancel</a>' in confirmation
    assert f'name="member_id" value="{target_id}"' in confirmation
    browser.request(review, method="HEAD")
    browser.request(review, 400, method="POST", form={"member_id": "9223372036854775807"})
    assert client.document(ownership["reference"], headers=token)["isOwner"]
    print("GoodSentry ownership transfer confirmation remained read-only and kept the existing designation.")
    moved = client.document(ownership["candidate"] + "set_owner/", method="POST", headers=ownership["manager_token"])
    assert moved["isOwner"] and moved["role"] == "member"
    assert not client.document(ownership["reference"], headers=token)["isOwner"]
    client.request(ownership["reference"] + "set_owner/", 403, method="POST", headers=ownership["manager_token"])
    print("GoodSentry transferred the primary designation without changing either member role.")
    signup = fixture["registration_invite"]
    invited = session_check.Browser(base)
    signup_path = f"/register?invitation={signup['id']}"
    _, invitation = invited.request(signup["accept"].removeprefix("/api/0"))
    assert f'href="{signup_path}">Create new account</a>' in invitation
    _, registered = invited.request(signup_path)
    assert f'value="{signup["credentials"]["email"]}"' in registered
    _, resumed = invited.request(signup_path, method="POST", form={
        **signup["credentials"], "confirm_password": signup["credentials"]["password"],
    })
    assert "Accept invitation" in resumed
    signup["account"] = invited.document("/api/0/users/me/")["id"]
    assert client.document(signup["path"], headers=token)["pending"]
    invited.request("/accept", method="POST", form={"invitation": signup["id"]})
    member = client.document(signup["path"], headers=token)
    assert member["id"] == signup["id"] and member["role"] == "member"
    assert not member["pending"] and member["user"]["id"] == signup["account"]
    print("GoodSentry resumed the invitation after signup and linked the original membership after explicit acceptance.")
    bulk = fixture["bulk_invites"]
    form = f"/{bulk['slug']}/settings/members/new"
    _, roster = browser.request(form, method="POST", form={
        "email": ", ".join(bulk["emails"]), "role": "admin", "team": bulk["team"],
    })
    rows = client.document(bulk["root"], headers=token)
    bulk["memberships"] = {}
    for email in bulk["emails"]:
        assert email in roster
        row, = [member for member in rows if member["email"] == email]
        assert row["pending"] and row["role"] == "admin"
        details = client.document(bulk["root"] + row["id"] + "/", headers=token)
        assert details["teams"] == [bulk["team"]]
        bulk["memberships"][email] = row["id"]
    assert len(set(bulk["memberships"].values())) == len(bulk["emails"])
    linked_team_path = f"/{bulk['slug']}/settings/teams/{bulk['team']}/members"
    member_id = bulk["memberships"][bulk["emails"][0]]
    _, portal_member = browser.request(f"/{bulk['slug']}/settings/members/{member_id}")
    assert f'href="{linked_team_path}">#{bulk["team"]}</a>' in portal_member
    _, linked_team = browser.request(linked_team_path)
    assert all(email in linked_team for email in bulk["emails"])
    print("GoodSentry linked the assigned team from member detail to its scoped member roster.")
    print("GoodSentry sent the bulk browser form and issued each expected pending membership.")
    new_recipient = "replacement-unregistered-invite@example.com"
    invitation_payload = {"email": new_recipient, "orgRole": "admin", "sendInvite": False, "reinvite": False,
                          "teamRoles": [{"teamSlug": bulk["team"]}]}
    created = client.document(bulk["root"], 201, method="POST", payload=invitation_payload, headers=token)
    assert created["pending"] and created["user"] is None and created["email"] == new_recipient
    preview = urlsplit(created["inviteLink"])
    assert preview.scheme + "://" + preview.netloc == base
    assert preview.path.startswith(f"/accept/{created['id']}/")
    client.request(bulk["root"], 409, method="POST", payload=invitation_payload, headers=token)
    repeat = client.document(bulk["root"], 201, method="POST",
                             payload={**invitation_payload, "reinvite": True}, headers=token)
    assert repeat["id"] == created["id"] and repeat["role"] == created["role"] == "admin"
    bulk["new_recipient"] = {"email": new_recipient, "id": created["id"], "preview": "/api/0" + preview.path}
    print("GoodSentry issued and reissued the same pending membership for an unregistered address with signup open.")


def verify_organization_member_removal_on_return(state):
    fixture = state["linked_member_removal"]
    token = fixture["token"]
    public = session_check.Browser(base)
    scoped_state = state | {"org": fixture["organization"]["slug"]}
    for label in ("reference", "candidate"):
        record = fixture[label]
        verify_removed_account(fixture, record, "return")
        public.request(record["member_path"], 404, headers=token)
        key, = public.document(record["key_path"], headers=release_bearer(state["token"]))
        assert key["id"] == record["key"]["id"] and key["dsn"]["public"] == record["project"]["dsn"]
        current = public.document(record["issue_path"], headers=release_bearer(state["token"]))
        assert current["assignedTo"] is None
        for event in (record["event"], record["new_event"]):
            assert grouping_reference_event(scoped_state, record["project"], event) == record["issue"]
    print("Returning GlitchTip verified the removed memberships, preserved user accounts, original DSNs and old and new events.")
    self_departure = fixture["self_departure"]
    public.request(self_departure["path"], 404, headers=self_departure["token"])
    public.request(self_departure["path"], 404, headers=token)
    print("Returning GlitchTip confirmed the scoped Member's self-departure and the existing personal credential.")
    for label in ("reference", "candidate"):
        pending = fixture[label]["pending_invite"]
        public.request(pending["path"], 404, headers=token)
        public.request(pending["accept"], 404)
    print("Returning GlitchTip confirmed both invitations stayed revoked.")
    ownership = fixture["ownership"]
    current = public.document(ownership["candidate"], headers=token)
    previous = public.document(ownership["reference"], headers=token)
    original = public.document(ownership["old"], headers=token)
    assert current["isOwner"] and current["role"] == "member"
    assert not previous["isOwner"] and previous["role"] == "manager"
    assert not original["isOwner"] and original["role"] == "owner"
    print("Returning GlitchTip read the new account owner and unchanged roles.")
    signup = fixture["registration_invite"]
    member = public.document(signup["path"], headers=token)
    assert member["id"] == signup["id"] and member["role"] == "member"
    assert not member["pending"] and member["user"]["id"] == signup["account"]
    print("Returning GlitchTip read the invited account and its original membership.")
    bulk = fixture["bulk_invites"]
    for email, member_id in bulk["memberships"].items():
        member = public.document(bulk["root"] + member_id + "/", headers=token)
        assert member["pending"] and member["email"] == email and member["role"] == "admin"
        assert member["teams"] == [bulk["team"]]
    print("Returning GlitchTip read each pending bulk invitation with its role and team.")
    recipient = bulk["new_recipient"]
    returned = public.document(bulk["root"] + recipient["id"] + "/", headers=token)
    assert returned["id"] == recipient["id"] and returned["pending"] and returned["user"] is None
    assert returned["email"] == recipient["email"] and returned["role"] == "admin" and returned["teams"] == [bulk["team"]]
    try:
        preview = public.document(recipient["preview"])
    except AssertionError:
        raise AssertionError("Returning GlitchTip could not preview the GoodSentry invitation") from None
    assert not preview["acceptInvite"] and preview["orgUser"]["id"] == recipient["id"]
    print("Returning GlitchTip read and previewed the same pending invitation for the unregistered address.")


def update_reference_assignment(state, issue, assigned_to, expected=200):
    body = request(issue_detail_path(state, issue), expected, method="PUT", payload={"assignedTo": assigned_to})
    return json.loads(body) if expected == 200 else None


def seed_team_assignment(state):
    org = state["org"]
    slug = "team-triage"
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": "Team Triage", "slug": slug, "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{org}/{slug}/keys/"))
    fixture = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"]}
    teams = {}
    for label, scope in (("reference", org), ("candidate", org), ("foreign", state["lookup_control_org"])):
        team = json.loads(request(f"/api/0/organizations/{scope}/teams/", 201, payload={"slug": "triage-" + label}))
        teams[label] = team
    fixture["teams"] = teams
    fixture["issues"] = []
    for variant, status in (("", "resolved"), ("alternate", "ignored")):
        event = send_exception(fixture, variant=variant)
        issue = grouping_reference_event(state, fixture, event)
        reference_status(state, issue, status)
        assert update_reference_assignment(state, issue, None)["assignedTo"] is None
        update_reference_assignment(state, issue, "team:" + teams["foreign"]["slug"], 404)
        item = update_reference_assignment(state, issue, "team:" + teams["reference"]["slug"])
        assert item["status"] == status and item["assignedTo"]["id"] == teams["reference"]["id"]
        fixture["issues"].append({"id": issue, "event": event, "status": status})
    person_project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": "Person Triage", "slug": "person-triage", "platform": "go",
    }))
    person_keys = json.loads(request(f"/api/0/projects/{org}/{person_project['slug']}/keys/"))
    person = {"id": person_project["id"], "slug": person_project["slug"], "dsn": person_keys[0]["dsn"]["public"]}
    person["event"] = send_exception(person)
    person["issue"] = grouping_reference_event(state, person, person["event"])
    actor = update_reference_assignment(state, person["issue"], "reference@example.com")["assignedTo"]
    assert actor["type"] == "user" and actor["email"] == "reference@example.com"
    person["name"] = actor["name"]
    fixture["person"] = person
    state["team_assignment"] = fixture
    print("GlitchTip assigned a resolved issue and an ignored issue to an organization team outside the project team.")


def verify_candidate_team_assignment(state):
    fixture = state["team_assignment"]
    teams = fixture["teams"]
    headers = candidate_authorization()
    for index, item in enumerate(fixture["issues"]):
        issue = f"/projects/{fixture['id']}/issues/{item['id']}"
        page = html.unescape(request(issue, headers=headers))
        assert 'id="assigned-team"' in page, "GoodSentry did not offer team assignment"
        assert f'data-assigned-team-id="{teams["reference"]["id"]}"' in page
        assert teams["foreign"]["slug"] not in page
        assert item["event"] in page and f'data-issue-status="{item["status"]}"' in page
        action = issue + "/assignment"
        invalid = urlencode({"team_id": teams["foreign"]["id"]}).encode()
        try:
            http.open(Request(base + action, data=invalid, headers=headers), timeout=5)
            raise AssertionError("Assignment accepted a team from another organization")
        except HTTPError as error:
            assert error.code == 404
        team_id = teams["candidate"]["id"] if index == 0 else ""
        change = urlencode({"team_id": team_id or "unassigned"}).encode()
        with http.open(Request(base + action, data=change, headers=headers), timeout=5) as reply:
            assert reply.status == 200
            page = html.unescape(reply.read().decode())
        assert f'data-assigned-team-id="{team_id or 0}"' in page
        assert item["event"] in page and f'data-issue-status="{item["status"]}"' in page
        if team_id:
            assert f'#{teams["candidate"]["slug"]}' in page
    person = fixture["person"]
    issue = f"/projects/{person['id']}/issues/{person['issue']}"
    page = html.unescape(request(issue, headers=headers))
    assert f'>{person["name"]}</strong>' in page
    assert 'id="assigned-team" name="team_id" required' in page
    assert '<option value="" selected disabled>Current person assignment</option>' in page
    for form in (b"", b"team_id="):
        try:
            http.open(Request(base + issue + "/assignment", data=form, headers=headers), timeout=5)
            raise AssertionError("An implicit change cleared an existing person")
        except HTTPError as error:
            assert error.code == 400
    assert f'>{person["name"]}</strong>' in html.unescape(request(issue, headers=headers))
    with http.open(Request(base + issue + "/assignment", data=b"team_id=unassigned", headers=headers), timeout=5) as reply:
        assert 'data-assigned-person-id="0">Unassigned</strong>' in html.unescape(reply.read().decode())
    print("GoodSentry changed one team assignment and cleared the other while retaining issue state and events.")


def verify_team_assignment_on_return(state):
    fixture = state["team_assignment"]
    for index, record in enumerate(fixture["issues"]):
        item = reference_status(state, record["id"])
        assert item["status"] == record["status"]
        if index == 0:
            assert item["assignedTo"]["type"] == "team"
            assert item["assignedTo"]["id"] == fixture["teams"]["candidate"]["id"]
        else:
            assert item["assignedTo"] is None
        assert grouping_reference_event(state, fixture, record["event"]) == record["id"]
    person = fixture["person"]
    assert reference_status(state, person["issue"])["assignedTo"] is None
    assert grouping_reference_event(state, person, person["event"]) == person["issue"]
    print("GlitchTip read the changed team and the explicit clears on the original issues.")


def reference_resolve_in_release(state, fixture, version):
    item = json.loads(request(issue_detail_path(state, fixture["issue"]), method="PUT", payload={
        "status": "resolved", "statusDetails": {"inRelease": version},
    }))
    assert item["status"] == "resolved" and item["statusDetails"]["inRelease"] == version


def seed_named_release_resolution(state):
    org = state["org"]
    slug = "named-release-resolution"
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": "Named Release Resolution", "slug": slug, "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{org}/{slug}/keys/"))
    fixture = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"], "events": []}
    initial, reference_other = "named-reference@1", "named-reference@2"
    fixture["events"].append(send_exception(fixture, release=initial))
    fixture["issue"] = grouping_reference_event(state, fixture, fixture["events"][0])
    actor = update_reference_assignment(state, fixture["issue"], "team:backend")["assignedTo"]
    fixture["team"] = actor["id"]
    reference_resolve_in_release(state, fixture, initial)
    for version in (initial, None, reference_other):
        event = send_exception(fixture, release=version)
        fixture["events"].append(event)
        assert grouping_reference_event(state, fixture, event) == fixture["issue"]
        details = reference_status(state, fixture["issue"])
        status = "unresolved" if version == reference_other else "resolved"
        assert details["status"] == status
        assert details["statusDetails"].get("inRelease") == (initial if status == "resolved" else None)
    reference_resolve_in_release(state, fixture, initial)
    fixture["reference"] = initial
    fixture["available"] = reference_other
    state["named_resolution"] = fixture
    print("GlitchTip kept the named resolution for the same or absent release and reopened on a different release.")


def candidate_named_resolution_page(fixture, status, version):
    path = candidate_status_page(fixture, status, len(fixture["events"]))
    page = html.unescape(request(path, headers=candidate_authorization()))
    assert 'id="resolution-release"' in page, "GoodSentry did not offer named release resolution"
    assert f'data-assigned-team-id="{fixture["team"]}"' in page
    assert all(event in page for event in fixture["events"])
    if version is None:
        assert "data-resolved-release=" not in page
    else:
        assert f'data-resolved-release="{version}"' in page
    return path


def candidate_resolve_named(path, version, expected=200):
    data = urlencode({"version": version}).encode()
    headers = candidate_authorization()
    try:
        with http.open(Request(base + path + "/resolve-in-release", data=data, headers=headers), timeout=5) as reply:
            assert reply.status == expected
    except HTTPError as error:
        assert error.code == expected


def verify_candidate_named_resolution(state):
    fixture = state["named_resolution"]
    path = candidate_named_resolution_page(fixture, "resolved", fixture["reference"])
    unrelated = state["manual_release"]["reference"]["version"]
    candidate_resolve_named(path, unrelated, 404)
    candidate_named_resolution_page(fixture, "resolved", fixture["reference"])
    version = fixture["available"]
    candidate_resolve_named(path, version)
    candidate_named_resolution_page(fixture, "resolved", version)
    newer = "named-goodsentry@3"
    for release in (version, None, newer):
        fixture["events"].append(send_exception(fixture, release=release))
        if release == newer:
            candidate_named_resolution_page(fixture, "unresolved", None)
        else:
            candidate_named_resolution_page(fixture, "resolved", version)
    with ThreadPoolExecutor(max_workers=2) as executor:
        named = executor.submit(candidate_resolve_named, path, newer)
        ignored = executor.submit(set_candidate_status, path, "ignored")
        named.result()
        ignored.result()
    page = html.unescape(request(path, headers=candidate_authorization()))
    if 'data-issue-status="resolved"' in page:
        assert f'data-resolved-release="{newer}"' in page
    else:
        assert 'data-issue-status="ignored"' in page and "data-resolved-release=" not in page
    candidate_resolve_named(path, newer)
    candidate_named_resolution_page(fixture, "resolved", newer)
    fixture["candidate"] = newer
    print("GoodSentry resolved an issue in an existing release and reapplied that choice after recurrence.")


def verify_named_resolution_on_return(state):
    fixture = state["named_resolution"]
    issue = reference_status(state, fixture["issue"])
    assert issue["status"] == "resolved" and issue["statusDetails"]["inRelease"] == fixture["candidate"]
    assert issue["assignedTo"]["id"] == fixture["team"]
    for event in fixture["events"]:
        assert grouping_reference_event(state, fixture, event) == fixture["issue"]
    newer = "named-reference-return@4"
    event = send_exception(fixture, release=newer)
    assert grouping_reference_event(state, fixture, event) == fixture["issue"]
    issue = reference_status(state, fixture["issue"])
    assert issue["status"] == "unresolved" and issue["statusDetails"] == {}
    print("GlitchTip read the GoodSentry resolution, then reopened the same issue on a different SDK release.")


def reference_issue_comments_path(state, issue):
    return f"/api/0/organizations/{state['org']}/issues/{issue}/comments/"


def reference_issue_comments(state, issue):
    headers = {"Authorization": "Bearer " + state["token"]}
    return json.loads(request(reference_issue_comments_path(state, issue), headers=headers))


def seed_issue_comments(state):
    fixture = state["team_assignment"]
    item = fixture["issues"][0]
    issue = item["id"]
    texts = ("Review the event before triage.", "Keep <review> & notes.\nLink the decision to this issue.")
    comments = []
    for content in texts:
        comment = json.loads(request(reference_issue_comments_path(state, issue), 201, payload={
            "data": {"text": content},
        }))
        assert comment["data"]["text"] == content and comment["type"] == "note"
        assert comment["user"] and comment["dateCreated"]
        comments.append(comment)
    stored = reference_issue_comments(state, issue)
    assert [row["id"] for row in stored] == [row["id"] for row in reversed(comments)]
    state["issue_comments"] = {"reference": comments, "issue": item, "project": fixture["id"]}
    print("GlitchTip persisted two attributable comments in newest-first order.")


def expect_issue_comment(page, sample):
    row = re.search(r'<article[^>]*data-issue-comment-id="' + re.escape(str(sample["id"])) + r'"[^>]*>(.*?)</article>', page, re.S)
    assert row, "An existing issue comment was missing"
    body = html.unescape(row.group(1))
    assert sample["data"]["text"] in body
    assert (sample["user"].get("name") or sample["user"]["email"]) in body
    clock = datetime.fromisoformat(re.search(r'<time\b[^>]*\bdatetime="([^"]+)"', body).group(1))
    expect_same_release_date(datetime.fromisoformat(sample["dateCreated"]), clock)
    return row.start()


def verify_candidate_issue_comments(state):
    fixture = state["issue_comments"]
    issue = fixture["issue"]
    path = f"/projects/{fixture['project']}/issues/{issue['id']}"
    headers = candidate_authorization()
    page = request(path, headers=headers)
    assert 'id="issue-comment-text"' in page, "GoodSentry did not offer issue comments"
    positions = [expect_issue_comment(page, sample) for sample in reversed(fixture["reference"])]
    assert positions == sorted(positions)
    assert "&lt;review&gt; &amp; notes." in page
    text = "GoodSentry kept this discussion.\nSecond line & next step."
    payload = urlencode({"text": text}).encode()
    control = f"/projects/{state['projects']['control']}/issues/{issue['id']}/comments"
    try:
        http.open(Request(base + control, data=payload, headers=headers), timeout=5)
        raise AssertionError("Accepted a comment under the wrong project")
    except HTTPError as error:
        assert error.code == 404
    with http.open(Request(base + path + "/comments", data=payload, headers=headers), timeout=5) as reply:
        assert reply.status == 200
        updated = html.unescape(reply.read().decode())
    first = re.search(r'<article[^>]*data-issue-comment-id="([0-9]+)"[^>]*>(.*?)</article>', updated, re.S)
    assert first and text in first.group(2)
    author = fixture["reference"][0]["user"]
    assert (author.get("name") or author["email"]) in first.group(2)
    assert f'data-issue-status="{issue["status"]}"' in updated and issue["event"] in updated
    team = state["team_assignment"]["teams"]["candidate"]["id"]
    assert f'data-assigned-team-id="{team}"' in updated
    fixture["candidate"] = {"id": first.group(1), "text": text, "author": author}
    print("GoodSentry displayed the original comments and added one to the same issue.")


def verify_issue_comments_on_return(state):
    fixture = state["issue_comments"]
    rows = reference_issue_comments(state, fixture["issue"]["id"])
    candidate = fixture["candidate"]
    assert len(rows) == 3 and str(rows[0]["id"]) == candidate["id"]
    assert rows[0]["data"]["text"] == candidate["text"] and rows[0]["user"] == candidate["author"]
    assert [row["id"] for row in rows[1:]] == [row["id"] for row in reversed(fixture["reference"])]
    assert reference_status(state, fixture["issue"]["id"])["status"] == fixture["issue"]["status"]
    print("GlitchTip returned the GoodSentry comment with the mapped author and original issue history.")


def read_issue_record(state, issue):
    headers = {"Authorization": "Bearer " + state["token"]}
    client = session_check.Browser(base)
    scoped = client.document(f"/api/0/organizations/{state['org']}/issues/{issue}/", headers=headers)
    bare = client.document(f"/api/0/issues/{issue}/", headers=headers)
    assert bare == scoped and scoped["id"] == str(issue)
    return scoped


def seed_issue_record_detail(state):
    release = state["named_resolution"]
    comments = state["issue_comments"]
    released = read_issue_record(state, release["issue"])
    discussed = read_issue_record(state, comments["issue"]["id"])
    assert released["statusDetails"] == {"inRelease": release["reference"]}
    assert released["firstRelease"]["version"] == release["reference"]
    assert discussed["numComments"] == len(comments["reference"])
    state["issue_record_detail"] = {"originals": [released, discussed]}


def verify_original_issue_records_in_candidate(state):
    for expected in state["issue_record_detail"]["originals"]:
        actual = read_issue_record(state, expected["id"])
        different = sorted(key for key in actual.keys() | expected.keys()
                           if key not in actual or key not in expected or actual[key] != expected[key])
        assert not different, "Original issue record differs in " + ", ".join(different)
    print("GoodSentry returned the complete original issue documents through both REST routes.")


def verify_changed_issue_records_in_candidate(state):
    release = state["named_resolution"]
    comments = state["issue_comments"]
    released = read_issue_record(state, release["issue"])
    discussed = read_issue_record(state, comments["issue"]["id"])
    assert released["status"] == "resolved" and released["statusDetails"] == {"inRelease": release["candidate"]}
    assert released["count"] == str(len(release["events"]))
    assert released["firstRelease"]["version"] == release["reference"]
    assert released["lastRelease"]["version"] == release["candidate"]
    assert discussed["numComments"] == len(comments["reference"]) + 1
    state["issue_record_detail"]["changed"] = [released, discussed]


def verify_issue_records_on_return(state):
    for expected in state["issue_record_detail"]["changed"]:
        assert read_issue_record(state, expected["id"]) == expected
    print("Returning GlitchTip read the identical changed issue documents, with the new comments and SDK captures.")


def issue_commit_documents(state, issue):
    headers = release_bearer(state["token"])
    client = session_check.Browser(base)
    scoped = client.document(f"/api/0/organizations/{state['org']}/issues/{issue}/commits/", headers=headers)
    other = client.document(f"/api/0/issues/{issue}/commits/", headers=headers)
    assert scoped == other
    return scoped


def set_issue_commit_list(state, version, payload):
    client = session_check.Browser(base)
    endpoint = deployment_api(state, version) + "commits/"
    writer = release_bearer(state["deploy_api"]["tokens"]["project:write"])
    changed = client.document(endpoint, method="POST", payload=payload, headers=writer)
    assert changed["commitCount"] == len(payload)
    return client.document(endpoint, headers=writer)


def seed_issue_commit_routes(state):
    fixture = state["named_resolution"]
    latest = set_issue_commit_list(state, fixture["available"], [{"id": "8" * 40, "message": "Latest release only"}])
    assert issue_commit_documents(state, fixture["issue"]) == []
    first = set_issue_commit_list(state, fixture["reference"], [
        {"id": "7" * 40, "message": "First release metadata", "authorName": "Commit fixture"},
        {"id": "6" * 40},
    ])
    assert issue_commit_documents(state, fixture["issue"]) == first
    state["issue_commit_routes"] = {"first": first, "latest": latest}


def verify_issue_commit_routes_in_candidate(state):
    fixture = state["named_resolution"]
    recorded = state["issue_commit_routes"]
    assert issue_commit_documents(state, fixture["issue"]) == recorded["first"]
    header = release_bearer(state["deploy_api"]["tokens"]["project:write"])
    client = session_check.Browser(base)
    latest = deployment_api(state, fixture["available"]) + "commits/"
    assert client.document(latest, headers=header) == recorded["latest"]
    recorded["changed"] = set_issue_commit_list(state, fixture["reference"], [
        {"id": "9" * 40, "message": "Updated first release after another capture"},
    ])
    assert issue_commit_documents(state, fixture["issue"]) == recorded["changed"]
    assert client.document(latest, headers=header) == recorded["latest"]
    print("GoodSentry read only the first release's current ordered commits through both issue routes.")


def verify_issue_commit_routes_on_return(state):
    fixture = state["named_resolution"]
    assert issue_commit_documents(state, fixture["issue"]) == state["issue_commit_routes"]["changed"]
    print("Returning GlitchTip read the updated first-release issue commits from the same database.")


def seed_single_issue_status(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Single Issue Status", "slug": "single-issue-status", "platform": "go",
    }))
    root = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    headers = release_bearer(state["token"])
    sample = {"root": root, "key": key, "dsn": key["dsn"]["public"]}
    old = send_exception(sample, release="single-detail-status@1")
    issue = read_project_event_by_path(root, old, headers)["groupID"]
    bare = f"/api/0/issues/{issue}/"
    scoped = f"/api/0/organizations/{organization}/issues/{issue}/"
    client = session_check.Browser(base)
    writer = state["project_bulk_status"]["writer"]
    result = client.document(bare, method="PUT", payload={"status": "muted"}, headers=writer)
    assert result == read_issue_record(state, issue) and result["status"] == "ignored"
    sample.update(issue=issue, old=old, bare=bare, scoped=scoped, first=result)
    state["single_issue_status"] = sample


def verify_single_issue_status_in_candidate(state):
    sample = state["single_issue_status"]
    writer = state["project_bulk_status"]["writer"]
    headers = release_bearer(state["token"])
    client = session_check.Browser(base)
    assert read_issue_record(state, sample["issue"]) == sample["first"]
    client.request(sample["scoped"], 403, method="PUT", payload={"status": "resolved"}, headers=headers)
    for route, status, expected in ((sample["scoped"], "unresolved", "unresolved"),
                                    (sample["bare"], "resolved", "resolved")):
        result = client.document(route, method="PUT", payload={"status": status}, headers=writer)
        assert result == read_issue_record(state, sample["issue"]) and result["status"] == expected
        assert result["count"] == sample["first"]["count"] and result["firstRelease"] == sample["first"]["firstRelease"]
    new = send_exception(sample, release="single-detail-status@2")
    assert read_project_event_by_path(sample["root"], new, headers)["groupID"] == sample["issue"]
    current = read_issue_record(state, sample["issue"])
    assert current["status"] == "unresolved" and current["statusDetails"] == {}
    assert current["firstRelease"] == sample["first"]["firstRelease"]
    assert current["lastRelease"]["version"] == "single-detail-status@2" and int(current["count"]) == int(sample["first"]["count"]) + 1
    sample.update(new=new, current=current)
    print("GoodSentry returned the single issue's changed status through both REST routes and reopened it after another SDK capture.")


def verify_single_issue_status_on_return(state):
    sample = state["single_issue_status"]
    assert read_issue_record(state, sample["issue"]) == sample["current"]
    headers = release_bearer(state["token"])
    for selected in (sample["old"], sample["new"]):
        assert read_project_event_by_path(sample["root"], selected, headers)["groupID"] == sample["issue"]
    key, = json.loads(request(sample["root"] + "keys/", headers=headers))
    assert key["id"] == sample["key"]["id"] and key["dsn"]["public"] == sample["dsn"]
    print("Returning GlitchTip read the same single issue status record and both captures on the unchanged DSN.")


def seed_issue_named_release_status(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Single Issue Named Resolution", "slug": "single-issue-named-resolution", "platform": "go",
    }))
    path = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(path + "keys/"))
    writer = state["project_bulk_status"]["writer"]
    reader = release_bearer(state["token"])
    fixture = {"root": path, "key": key, "dsn": key["dsn"]["public"],
               "initial": "single-issue-named@1", "named": "single-issue-named@2", "following": "single-issue-named@3"}
    original = send_exception(fixture, release=fixture["initial"])
    issue = read_project_event_by_path(path, original, reader)["groupID"]
    scoped = f"/api/0/organizations/{organization}/issues/{issue}/"
    bare = f"/api/0/issues/{issue}/"
    created = json.loads(request(f"/api/0/organizations/{organization}/releases/", 201, payload={
        "version": fixture["named"], "projects": ["control"],
    }))
    assert created["version"] == fixture["named"]
    actor = session_check.Browser(base)
    observed = actor.document(scoped, method="PUT", payload={
        "status": "resolved", "statusDetails": {"inRelease": fixture["initial"]},
    }, headers=writer)
    assert observed["statusDetails"] == {"inRelease": fixture["initial"]}
    assert read_issue_record(state, issue) == observed
    fixture.update(issue=issue, old=original, scoped=scoped, bare=bare, original=observed)
    state["issue_named_release_status"] = fixture


def verify_issue_named_release_status_in_candidate(state):
    fixture = state["issue_named_release_status"]
    writer = state["project_bulk_status"]["writer"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    issue = fixture["issue"]
    assert read_issue_record(state, issue) == fixture["original"]
    for route, release in ((fixture["scoped"], fixture["named"]), (fixture["bare"], "unknown-named-release")):
        observed = client.document(route, method="PUT", payload={
            "status": "resolved", "statusDetails": {"inRelease": release},
        }, headers=writer)
        assert observed == read_issue_record(state, issue)
        assert observed["status"] == "resolved" and observed["statusDetails"] == {"inRelease": fixture["named"]}
    new_events = []
    for release, status in ((fixture["named"], "resolved"), (fixture["following"], "unresolved")):
        chosen = send_exception(fixture, release=release)
        assert read_project_event_by_path(fixture["root"], chosen, reader)["groupID"] == issue
        observed = read_issue_record(state, issue)
        assert observed["status"] == status and observed["lastRelease"]["version"] == release
        assert observed["firstRelease"]["version"] == fixture["initial"]
        assert observed["statusDetails"] == ({"inRelease": release} if status == "resolved" else {})
        new_events.append(chosen)
    fixture.update(new_events=new_events, observed=observed)
    print("GoodSentry returned the named REST resolution, kept it for a matching release, and reopened the issue for a different release.")


def verify_issue_named_release_status_on_return(state):
    fixture = state["issue_named_release_status"]
    reader = release_bearer(state["token"])
    assert read_issue_record(state, fixture["issue"]) == fixture["observed"]
    for selected in (fixture["old"], *fixture["new_events"]):
        assert read_project_event_by_path(fixture["root"], selected, reader)["groupID"] == fixture["issue"]
    key, = json.loads(request(fixture["root"] + "keys/", headers=reader))
    assert key["id"] == fixture["key"]["id"] and key["dsn"]["public"] == fixture["dsn"]
    print("Returning GlitchTip read the same named REST issue resolution history and three captures on the unchanged DSN.")


def verify_next_issue_resolution_api(state, *, candidate):
    forms = {"known": {"status": "resolvedInNextRelease"},
             "empty": {"status": "resolved", "statusDetails": {"inNextRelease": True}}}
    actor = session_check.Browser(base)
    writer = state["project_bulk_status"]["writer"]
    checked = {}
    for label, fixture in state["next_resolution"].items():
        issue = fixture["issue"]
        direct = f"/api/0/issues/{issue}/"
        scoped = f"/api/0/organizations/{state['org']}/issues/{issue}/"
        route = direct if label == "known" else scoped
        before = read_issue_record(state, issue)
        if candidate:
            after = actor.document(route, method="PUT", payload={"status": "unresolved"}, headers=writer)
            assert after["status"] == "unresolved" and after["statusDetails"] == {}
        current = actor.document(route, method="PUT", payload=forms[label], headers=writer)
        latest = fixture.get("candidate" if candidate else "reference")
        assert current == before == read_issue_record(state, issue)
        assert current["status"] == "resolved"
        assert current["statusDetails"] == ({"inRelease": latest} if label == "known" else {})
        assert current["assignedTo"]["id"] == fixture["team"]
        checked[label] = current
    if candidate:
        state["next_release_status_api"] = checked
        print("GoodSentry resolved issues through both next-release REST request forms and returned the original expected details.")


def verify_next_issue_resolution_api_on_return(state):
    for label, fixture in state["next_resolution"].items():
        assert read_issue_record(state, fixture["issue"]) == state["next_release_status_api"][label]
    print("Returning GlitchTip read identical next-release REST issue details for populated and empty project catalogs.")


def issue_team_assignment_facts(document):
    keys = ("id", "status", "project", "assignedTo", "count", "statusDetails", "firstRelease", "lastRelease")
    return {key: document[key] for key in keys}


def verify_issue_team_api_in_candidate(state):
    fixture = state["team_assignment"]
    first, second = fixture["issues"]
    route = issue_detail_path(state, first["id"])
    other = f"/api/0/issues/{second['id']}/"
    actor = session_check.Browser(base)
    writer = state["project_bulk_status"]["writer"]
    reader = release_bearer(state["token"])
    before = read_issue_record(state, first["id"])
    second_before = read_issue_record(state, second["id"])
    foreign = "team:" + fixture["teams"]["foreign"]["slug"]
    actor.request(route, 404, method="PUT", payload={"assignedTo": foreign}, headers=writer)
    actor.request(route, 403, method="PUT", payload={"assignedTo": None}, headers=reader)
    assert read_issue_record(state, first["id"]) == before
    for label in ("reference", "candidate"):
        chosen = fixture["teams"][label]
        current = actor.document(route, method="PUT", payload={"assignedTo": "team:" + chosen["slug"]}, headers=writer)
        assert current == read_issue_record(state, first["id"])
        assert current["assignedTo"]["id"] == chosen["id"]
        assert current["status"] == first["status"] and current["count"] == before["count"]
    changed = actor.document(other, method="PUT", payload={
        "assignedTo": "team:" + fixture["teams"]["reference"]["slug"],
    }, headers=writer)
    assert changed["assignedTo"]["id"] == fixture["teams"]["reference"]["id"]
    cleared = actor.document(other, method="PUT", payload={"assignedTo": None}, headers=writer)
    assert cleared == second_before == read_issue_record(state, second["id"])
    state["issue_team_api"] = {item["id"]: issue_team_assignment_facts(item) for item in (current, cleared)}
    print("GoodSentry assigned and cleared teams by REST while retaining both issue states and their capture counts.")


def verify_issue_team_api_on_return(state):
    fixture = state["team_assignment"]
    for record in fixture["issues"]:
        payload = read_issue_record(state, record["id"])
        assert issue_team_assignment_facts(payload) == state["issue_team_api"][record["id"]]
        assert grouping_reference_event(state, fixture, record["event"]) == record["id"]
    print("Returning GlitchTip read both REST team-assignment results and kept the original issues and occurrences.")


def verify_issue_person_api_in_candidate(state):
    actor = session_check.Browser(base)
    writer = state["project_bulk_status"]["writer"]
    snapshots = {}
    for fixture in state["person_assignments"]:
        scoped = {**state, "org": fixture["org"]}
        issue = fixture["issue"]
        endpoint = issue_detail_path(scoped, issue)
        bare = f"/api/0/issues/{issue}/"
        before = read_issue_record(scoped, issue)
        assert before["assignedTo"]["id"] == fixture["chosen"]["id"]
        actor.request(endpoint, 404, method="PUT", payload={"assignedTo": "user:" + fixture["foreign_id"]},
                      headers=writer)
        actor.request(endpoint, 400, method="PUT", payload={"assignedTo": "user:fixture-unknown"}, headers=writer)
        assert read_issue_record(scoped, issue) == before
        alternative = next(user for user in fixture["people"] if user["id"] != fixture["chosen"]["id"])
        other = actor.document(bare, method="PUT", payload={"assignedTo": "user:" + alternative["id"]}, headers=writer)
        assert other == read_issue_record(scoped, issue)
        assert other["assignedTo"]["email"] == alternative["email"] and other["count"] == before["count"]
        restored = actor.document(endpoint, method="PUT",
                                  payload={"assignedTo": fixture["chosen"]["email"].upper()}, headers=writer)
        assert restored == before == read_issue_record(scoped, issue)
        snapshots[issue] = issue_team_assignment_facts(restored)
    state["issue_person_api"] = snapshots
    print("GoodSentry assigned linked people through both REST routes by account id or case-insensitive email.")


def verify_issue_person_api_on_return(state):
    for fixture in state["person_assignments"]:
        scoped = {**state, "org": fixture["org"]}
        issue = fixture["issue"]
        assert issue_team_assignment_facts(read_issue_record(scoped, issue)) == state["issue_person_api"][issue]
    print("Returning GlitchTip read both REST person-assignment results from the original issue records.")


def read_project_issue_summaries(state, *, limit=None):
    fixture = state["project_bulk_status"]
    reader = release_bearer(state["token"])
    url = fixture["root"] + "issues/"
    if limit:
        url += "?" + urlencode({"limit": limit})
    return session_check.Browser(base).document(url, headers=reader)


def seed_project_issue_summaries(state):
    fixture = state["project_bulk_status"]
    rows = read_project_issue_summaries(state)
    expected = [item["issue"] for item in reversed(fixture["records"])]
    assert [item["id"] for item in rows] == expected
    for row in rows:
        detail = read_issue_record(state, row["id"])
        assert row == {name: value for name, value in detail.items() if name != "userReportCount"}
    state["project_issue_summaries"] = {"reference": rows}


def verify_original_project_issue_summaries_in_candidate(state):
    assert read_project_issue_summaries(state) == state["project_issue_summaries"]["reference"]


def verify_updated_project_issue_summaries_in_candidate(state):
    fixture = state["project_bulk_status"]
    first, second, other = fixture["records"]
    rows = read_project_issue_summaries(state)
    assert [entry["id"] for entry in rows] == [first["issue"], other["issue"], second["issue"]]
    assert [item["status"] for item in rows] == ["unresolved", "unresolved", "resolved"]
    assert [item["count"] for item in rows] == ["2", "1", "1"]
    assert read_project_issue_summaries(state, limit=1) == rows[:1]
    state["project_issue_summaries"]["changed"] = rows
    print("GoodSentry returned complete unfiltered project issue summaries in latest occurrence order.")


def verify_project_issue_summaries_on_return(state):
    assert read_project_issue_summaries(state) == state["project_issue_summaries"]["changed"]
    print("Returning GlitchTip read the identical reordered project issue summaries on the unchanged database.")


def verify_project_issue_status_queries(state, *, candidate):
    fixture = state["project_bulk_status"]
    records = state["project_issue_summaries"]["changed"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    for selected in ("unresolved", "resolved", "ignored"):
        endpoint = fixture["root"] + "issues/?" + urlencode({"query": f'is:"{selected}"'})
        observed = client.document(endpoint, headers=reader)
        assert observed == [item for item in records if item["status"] == selected]
        if observed:
            assert client.document(endpoint + "&limit=1", headers=reader) == observed[:1]
    if candidate:
        print("GoodSentry filtered project issues by unresolved, resolved or ignored while preserving the summary order.")
    else:
        print("Returning GlitchTip read the identical project issue status groups after replacement.")


def verify_project_issue_environment_rest(state, *, candidate):
    sample = state["environment_filter"]
    reader = release_bearer(state["token"])
    endpoint = f"/api/0/projects/{state['org']}/{sample['slug']}/issues/"
    client = session_check.Browser(base)
    configs = (
        (["filter-preprod"], "unresolved", {sample["ordinary"]: 3}),
        (["filter-preprod"], "resolved", {}),
        (["filter-production"], "ignored", {sample["different"]: 1}),
        (["filter-candidate"], "unresolved", {sample["ordinary"]: 3}),
        (["filter-preprod", "filter-production", "filter-preprod"], None,
         {sample["ordinary"]: 3, sample["different"]: 1}),
    )
    for environments, status, expected in configs:
        query = [("environment", value) for value in environments]
        if status:
            query.append(("query", f"is:{status}"))
        records = client.document(endpoint + "?" + urlencode(query), headers=reader)
        assert len(records) == len(expected)
        assert {item["id"]: int(item["count"]) for item in records} == expected
    if candidate:
        print("GoodSentry returned project REST issue environment sets and status intersections with unduplicated whole-issue counts.")
    else:
        print("Returning GlitchTip read the same project REST environment and status combinations on the shared database.")


def verify_project_issue_time_orders(state, *, candidate):
    fixture = state["project_bulk_status"]
    expected = state["project_issue_summaries"]["changed"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    for order in ("first_seen", "-first_seen", "last_seen", "-last_seen"):
        field = "firstSeen" if order.endswith("first_seen") else "lastSeen"
        rows = sorted(expected, key=lambda item: datetime.fromisoformat(item[field]), reverse=order.startswith("-"))
        endpoint = fixture["root"] + "issues/?" + urlencode({"sort": order})
        assert client.document(endpoint, headers=reader) == rows
        assert client.document(endpoint + "&limit=1", headers=reader) == rows[:1]
    if candidate:
        print("GoodSentry returned all four explicit project issue occurrence orders and their expected leading rows.")
    else:
        print("Returning GlitchTip returned identical first- and latest-occurrence orders on the shared database.")


def verify_project_issue_id_filter(state, *, candidate):
    fixture = state["project_bulk_status"]
    left, right, other = fixture["records"]
    foreign = state["project_status_selection"]["records"][0]["issue"]
    expected = state["project_issue_summaries"]["changed"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    route = fixture["root"] + "issues/?"
    ids = urlencode([("id", item) for item in (right["issue"], foreign, left["issue"], left["issue"])])
    selected = [item for item in expected if item["id"] in {left["issue"], right["issue"]}]
    assert client.document(route + ids, headers=reader) == selected
    assert client.document(route + ids + "&limit=1", headers=reader) == selected[:1]
    assert client.document(route + ids + "&" + urlencode({"query": "is:resolved"}), headers=reader) == selected[1:]
    assert client.document(route + urlencode({"id": foreign}), headers=reader) == []
    client.request(route + urlencode([("id", other["issue"]), ("id", "")]), 422, headers=reader)
    if candidate:
        print("GoodSentry listed only the selected scoped issue IDs and retained the active status predicate.")
    else:
        print("Returning GlitchTip read the same selected project issue IDs and status subset.")


def verify_project_issue_text_queries(state, *, candidate):
    fixture = state["environment_filter"]
    new = state["search_occurrence"]["issue_id"]
    old = fixture["different"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    endpoint = f"/api/0/projects/{state['org']}/{fixture['slug']}/issues/"
    cases = (
        ("is:ignored distinct synthetic", "filter-production", {old: 1}),
        ("is:ignored distin*", "filter-production", {old: 1}),
        ("distin", None, {}),
        ("blackcurrant checksum", "search-only", {new: 1}),
        ("blackc*", None, {new: 1}),
        ("is:resolved blackcurrant", None, {}),
    )
    for words, environment, expected in cases:
        parameters = {"query": words}
        if environment:
            parameters["environment"] = environment
        records = client.document(endpoint + "?" + urlencode(parameters), headers=reader)
        assert {item["id"]: int(item["count"]) for item in records} == expected
    if candidate:
        print("GoodSentry matched project REST issue text and wildcard searches within state and environment filters.")
    else:
        print("Returning GlitchTip found the identical old and new issues through project REST text search.")


def verify_project_issue_event_queries(state, *, candidate):
    fixture = state["environment_filter"]
    occurrence = state["search_occurrence"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/projects/{state['org']}/{fixture['slug']}/"
    control = f"/api/0/projects/{state['org']}/control/"

    def lookup(scope, selected, expected, **filters):
        query = urlencode({"query": selected, **filters})
        lookup_request = Request(base + scope + "issues/?" + query, headers=reader)
        with browser.open(lookup_request, timeout=5) as reply:
            rows = json.load(reply)
            assert reply.status == 200 and reply.headers["X-Sentry-Direct-Hit"] == "1"
            assert int(reply.headers["X-Hits"]) == (expected is not None)
        assert [(row["id"], row["matchingEventId"]) for row in rows] == (
            [(expected, selected)] if expected is not None else []
        )

    cases = (
        (fixture["original_event"], fixture["different"], "filter-production"),
        (occurrence["event_id"], occurrence["issue_id"], "search-only"),
    )
    for sdk_id, expected, environment in cases:
        event = read_project_event_by_path(root, sdk_id, reader)
        assert event["groupID"] == expected
        lookup(root, sdk_id, expected, environment=environment)
        lookup(root, event["id"], expected, id=expected)
        lookup(root, sdk_id, None, environment="missing-event-query-env")
        lookup(control, event["id"], None)
    if candidate:
        print("GoodSentry found old and new project issues through SDK and server event IDs.")
    else:
        print("Returning GlitchTip found the same issues by both project event ID forms.")


def verify_project_issue_short_queries(state, *, candidate):
    fixture = state["environment_filter"]
    occurrence = state["search_occurrence"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/projects/{state['org']}/{fixture['slug']}/"
    control = f"/api/0/projects/{state['org']}/control/"

    def lookup(scope, selected, opt_in, expected, **filters):
        query = urlencode({"query": selected, "shortIdLookup": opt_in, **filters})
        with browser.open(Request(base + scope + "issues/?" + query, headers=reader), timeout=5) as reply:
            rows = json.load(reply)
            assert reply.status == 200 and reply.headers.get("X-Sentry-Direct-Hit") == ("1" if expected else None)
            assert int(reply.headers["X-Hits"]) == (expected is not None)
        assert rows == ([expected] if expected else [])

    for issue in (fixture["different"], occurrence["issue_id"]):
        expected = read_issue_record(state, issue)
        expected.pop("userReportCount")
        short_id = expected["shortId"]
        assert expected["matchingEventId"] is None
        lookup(root, " " + short_id.lower() + " ", "1", expected, environment="unmatched-issue-short-lookup")
        lookup(root, short_id, "0", None, environment="unmatched-issue-short-lookup")
        lookup(control, short_id, "1", None)
    if candidate:
        print("GoodSentry found old and new project issues by opt-in short ID.")
    else:
        print("Returning GlitchTip found the same issues by project short ID.")


def verify_organization_issue_short_api(state, *, candidate):
    fixture = state["environment_filter"]
    occurrence = state["search_occurrence"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    org = state["org"]
    for issue in (fixture["different"], occurrence["issue_id"]):
        group = read_issue_record(state, issue)
        group.pop("userReportCount")
        short_id = group["shortId"]
        escaped = quote(" " + short_id.lower() + " ", safe="")
        path = f"/api/0/organizations/{org}/shortids/{escaped}/"
        result = client.document(path, headers=reader)
        assert result == {"organizationSlug": org, "projectSlug": fixture["slug"], "groupId": issue,
                          "group": group, "shortId": short_id}
        control = f"/api/0/organizations/{state['lookup_control_org']}/shortids/{escaped}/"
        client.request(control, 404, headers=reader)
    if candidate:
        print("GoodSentry returned old and new issue summaries from the organization short-ID endpoint.")
    else:
        print("Returning GlitchTip returned the same issue summaries from the organization short-ID endpoint.")


def capture_issue_level_event(state, fixture, level, label, tags=None, environment="issue-level-replacement"):
    event_id = send_legacy_exception(fixture, level=level, environment=environment, tags=json.dumps(tags or {}),
                                    value=f"severity fixture {label}", fingerprint=json.dumps(["severity", label]))
    reader = release_bearer(state["token"])
    return read_project_event_by_path(fixture["root"], event_id, reader)


def capture_issue_level(state, fixture, level, label, tags=None, environment="issue-level-replacement"):
    return capture_issue_level_event(state, fixture, level, label, tags, environment)["groupID"]


def seed_project_issue_level_query(state):
    org = state["org"]
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": "Issue Level Query", "slug": "issue-level-query", "platform": "python",
    }))
    root = f"/api/0/projects/{org}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    fixture = {"root": root, "dsn": key["dsn"]["public"]}
    fixture["warning"] = capture_issue_level(state, fixture, "warning", "alder", {"fixture_marker": "indexed  & blue"})
    untagged = capture_issue_level(state, fixture, "warning", "alder", {"other_marker": "without target"},
                                   environment="issue-level-secondary")
    assert untagged == fixture["warning"]
    fixture["error"] = capture_issue_level(state, fixture, "error", "birch")
    state["project_issue_level_query"] = fixture


def verify_project_issue_level_query(state, *, candidate):
    fixture = state["project_issue_level_query"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    if candidate:
        fixture["fatal"] = capture_issue_level(state, fixture, "fatal", "cobalt", {"fixture_marker": "delivered  & stored"})
    environment = "issue-level-replacement"
    cases = (
        ('is:unresolved level:"warning" alder', environment, [(fixture["warning"], "warning")]),
        ("level:error", environment, [(fixture["error"], "error")]),
        ("level:fatal is:unresolved cobalt", environment, [(fixture["fatal"], "fatal")]),
        ("level:warning", "unmatched-severity-fixture", []),
        ("level:WARNING", environment, []),
    )
    for query, selected_environment, expected in cases:
        path = fixture["root"] + "issues/?" + urlencode({"query": query, "environment": selected_environment})
        rows = client.document(path, headers=reader)
        assert [(row["id"], row["level"]) for row in rows] == expected
    control = f"/api/0/projects/{state['org']}/control/issues/"
    path = control + "?" + urlencode({"query": "level:warning", "id": fixture["warning"]})
    assert client.document(path, headers=reader) == []
    if candidate:
        print("GoodSentry selected old and new issues by stored project severity.")
    else:
        print("Returning GlitchTip selected the same old and new issues by stored project severity.")


def verify_project_issue_tag_presence(state, *, candidate):
    fixture = state["project_issue_level_query"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    old, new = fixture["warning"], fixture["fatal"]
    cases = (
        ("has:fixture_marker", None, {old: "2", new: "1"}),
        ('level:warning has:"fixture_marker" is:unresolved alder', "issue-level-secondary", {old: "2"}),
        ("has:fixture_marker", "unmatched-tag-presence", {}),
        ("has:FIXTURE_MARKER", None, {}),
    )
    for query, environment, expected in cases:
        parameters = {"query": query}
        if environment:
            parameters["environment"] = environment
        path = fixture["root"] + "issues/?" + urlencode(parameters)
        rows = client.document(path, headers=reader)
        assert len(rows) == len(expected)
        assert {row["id"]: row["count"] for row in rows} == expected
    control = f"/api/0/projects/{state['org']}/control/issues/"
    path = control + "?" + urlencode({"query": "has:fixture_marker", "id": old})
    assert client.document(path, headers=reader) == []
    if candidate:
        print("GoodSentry selected old and new project issues by tag presence with whole-issue counts.")
    else:
        print("Returning GlitchTip selected the same old and new project issues by tag presence.")


def verify_project_issue_tag_values(state, *, candidate):
    fixture = state["project_issue_level_query"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    old, new = fixture["warning"], fixture["fatal"]
    cases = (
        ('fixture_marker:"indexed  & blue"', None, {old: "2"}),
        ("has:fixture_marker fixture_marker:'indexed  & blue' is:unresolved alder", "issue-level-secondary", {old: "2"}),
        ('fixture_marker:"delivered  & stored" level:fatal cobalt', "issue-level-replacement", {new: "1"}),
        ('fixture_marker:"indexed & blue"', None, {}),
        ('FIXTURE_MARKER:"indexed  & blue"', None, {}),
    )
    for query, environment, expected in cases:
        parameters = {"query": query}
        if environment:
            parameters["environment"] = environment
        path = fixture["root"] + "issues/?" + urlencode(parameters)
        rows = client.document(path, headers=reader)
        assert len(rows) == len(expected)
        assert {row["id"]: row["count"] for row in rows} == expected
    control = f"/api/0/projects/{state['org']}/control/issues/"
    path = control + "?" + urlencode({"query": 'fixture_marker:"indexed  & blue"', "id": old})
    assert client.document(path, headers=reader) == []
    if candidate:
        print("GoodSentry found old and new project issues by exact tag values with preserved spaces.")
    else:
        print("Returning GlitchTip found the same old and new project issues by exact tag values.")


def verify_project_issue_first_seen_window(state, *, candidate):
    fixture = state["project_issue_level_query"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    endpoint = fixture["root"] + "issues/?"
    control = f"/api/0/projects/{state['org']}/control/issues/?"
    for issue, query in ((fixture["warning"], "level:warning alder"), (fixture["fatal"], "level:fatal cobalt")):
        date = datetime.fromisoformat(read_issue_record(state, issue)["firstSeen"])
        lower = date.astimezone(timezone(timedelta(hours=2))).isoformat()
        upper = (date + timedelta(milliseconds=1)).isoformat()
        params = {"start": lower, "end": upper, "query": query, "id": issue}
        rows = client.document(endpoint + urlencode(params), headers=reader)
        assert [row["id"] for row in rows] == [issue]
        assert client.document(control + urlencode(params), headers=reader) == []
        params["start"], params["end"] = upper, lower
        assert client.document(endpoint + urlencode(params), headers=reader) == []
    client.request(endpoint + urlencode({"start": "invalid-date"}), 422, headers=reader)
    if candidate:
        print("GoodSentry selected original and new issues by absolute project first-seen dates.")
    else:
        print("Returning GlitchTip selected the same project issues by absolute first-seen dates.")


def verify_project_issue_relative_window(state, *, candidate):
    fixture = state["project_issue_level_query"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    endpoint = fixture["root"] + "issues/?"
    control = f"/api/0/projects/{state['org']}/control/issues/?"
    for issue, query in ((fixture["warning"], "level:warning alder"), (fixture["fatal"], "level:fatal cobalt")):
        date = read_issue_record(state, issue)["firstSeen"]
        for start, end, expected in (("now - 60 m", "now", [issue]), (date, "now-0h", [issue]),
                                     ("now-2h", "now-1h", []), (None, "now-1d", [])):
            params = {"query": query, "id": issue, "end": end}
            if start:
                params["start"] = start
            tail = urlencode(params)
            rows = client.document(endpoint + tail, headers=reader)
            assert [row["id"] for row in rows] == expected
            assert client.document(control + tail, headers=reader) == []
    client.request(endpoint + urlencode({"start": "now+1h"}), 422, headers=reader)
    if candidate:
        print("GoodSentry selected old and new issues by relative project first-seen dates.")
    else:
        print("Returning GlitchTip selected the same project issues using rolling first-seen dates.")


def seed_project_issue_order_fixture(state, slug, name, issues):
    org = state["org"]
    project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
        "name": name, "slug": slug, "platform": "python",
    }))
    root = f"/api/0/projects/{org}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    fixture = {"root": root, "dsn": key["dsn"]["public"], "id": project["id"], "rows": []}
    for label, count in issues:
        group = capture_issue_level(state, fixture, "warning", label)
        for _ in range(count - 1):
            assert capture_issue_level(state, fixture, "warning", label) == group
        fixture["rows"].append((group, count))
    return fixture


def seed_project_issue_count_order(state):
    state["project_issue_count_order"] = seed_project_issue_order_fixture(
        state, "issue-count-order", "Issue Count Order", (("willow", 1), ("poplar", 2), ("juniper", 3)),
    )


def seed_project_issue_priority_order(state):
    state["project_issue_priority_order"] = seed_project_issue_order_fixture(
        state, "issue-priority-order", "Issue Priority Order", (("willow", 1), ("poplar", 1), ("juniper", 2)),
    )


def walk_issue_order(state, fixture, sort, expected, **filters):
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    params = {"sort": sort, "environment": "issue-level-replacement", "query": "level:warning", "limit": 1, **filters}
    path = fixture["root"] + "issues/?" + urlencode(params, doseq=True)
    for index in range(len(expected)):
        rows, links, total = read_catalog_page_with(browser, path, reader)
        assert total == len(expected)
        assert [(row["id"], int(row["count"])) for row in rows] == expected[index:index + 1]
        if index:
            prior, _, _ = read_catalog_page_with(browser, links["previous"], reader)
            assert [(row["id"], int(row["count"])) for row in prior] == expected[index - 1:index]
        path = links["next"]
    assert path is None


def verify_project_issue_count_order(state, *, candidate):
    fixture = state["project_issue_count_order"]

    def walk():
        for sort in ("count", "-count"):
            expected = sorted(map(tuple, fixture["rows"]), key=lambda entry: entry[1], reverse=sort.startswith("-"))
            walk_issue_order(state, fixture, sort, expected)

    walk()
    if candidate:
        issue, count = fixture["rows"][0]
        for _ in range(3):
            assert capture_issue_level(state, fixture, "warning", "willow") == issue
        fixture["rows"][0] = (issue, count + 3)
        walk()
        print("GoodSentry sorted project issues by occurrence count and paged the reordered results.")
    else:
        print("Returning GlitchTip sorted the same project issues by count after the GoodSentry recurrence.")


def verify_project_issue_priority_order(state, *, candidate):
    fixture = state["project_issue_priority_order"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)

    def check_order():
        for sort in ("priority", "-priority"):
            expected = list(map(tuple, fixture["rows"]))
            if sort.startswith("-"):
                expected.reverse()
            if candidate:
                walk_issue_order(state, fixture, sort, expected)
            else:
                params = {"sort": sort, "environment": "issue-level-replacement", "query": "level:warning"}
                rows = client.document(fixture["root"] + "issues/?" + urlencode(params), headers=reader)
                assert [(row["id"], int(row["count"])) for row in rows] == expected

    check_order()
    if candidate:
        issue, count = fixture["rows"].pop(0)
        assert capture_issue_level(state, fixture, "warning", "willow") == issue
        fixture["rows"].append((issue, count + 1))
        check_order()
        print("GoodSentry sorted project issues by priority and paged the reordered results.")
    else:
        print("Returning GlitchTip ranked the same project issues by priority after the GoodSentry recurrence.")


def seed_organization_issue_list(state):
    organization = json.loads(request("/api/0/organizations/", 201, payload={"name": "Issue Overview Fixtures"}))
    org = organization["slug"]
    team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "overview"}))
    projects, issues, environments = [], [], {}
    for label, environment in (("First", "overview-staging"), ("Second", "overview-production")):
        project = json.loads(request(f"/api/0/teams/{org}/{team['slug']}/projects/", 201, payload={
            "name": f"Issue Overview {label}", "platform": "python",
        }))
        root = f"/api/0/projects/{org}/{project['slug']}/"
        key, = json.loads(request(root + "keys/"))
        fixture = {"root": root, "dsn": key["dsn"]["public"]}
        fixture["id"] = project["id"]
        projects.append(fixture)
        level, value = ("warning", "indexed  & blue") if label == "First" else ("error", "branch")
        event = capture_issue_level_event(state, fixture, level, "overview-" + label.lower(),
                                          {"overview_marker": value}, environment=environment)
        fixture["event"] = event
        issue = event["groupID"]
        if label == "Second":
            request(f"/api/0/organizations/{org}/issues/{issue}/", method="PUT", payload={"status": "resolved"})
        issues.insert(0, issue)
        environments[issue] = environment
    state["organization_issue_list"] = {"organization": organization, "projects": projects,
                                        "issues": issues, "environments": environments}


def verify_organization_issue_list(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    scoped = {**state, "org": org["slug"]}

    def check():
        expected = [read_issue_record(scoped, issue) for issue in fixture["issues"]]
        for row in expected:
            row.pop("userReportCount")
        root = f"/api/0/organizations/{org['slug']}/issues/"
        numeric = f"/api/0/organizations/{org['id']}/issues/"
        for path in (root, numeric):
            rows, _, hits = read_catalog_page_with(browser, path, reader)
            assert rows == expected and hits == len(expected)
        first, links, hits = read_catalog_page_with(browser, root + "?limit=1", reader)
        assert first == expected[:1] and hits == len(expected)
        second, links, hits = read_catalog_page_with(browser, links["next"], reader)
        assert second == expected[1:2] and hits == len(expected)
        prior, _, _ = read_catalog_page_with(browser, links["previous"], reader)
        assert prior == expected[:1]
        empty = f"/api/0/organizations/{state['lookup_control_org']}/issues/"
        rows, _, hits = read_catalog_page_with(browser, empty, reader)
        assert rows == [] and hits == 0

    if candidate:
        check()
        event = capture_issue_level_event(state, fixture["projects"][1], "warning", "overview-new",
                                          {"overview_marker": "delivered  & ready"}, environment="overview-staging")
        fixture["new_event"] = event
        new = event["groupID"]
        fixture["issues"].insert(0, new)
        fixture["environments"][new] = "overview-staging"
        check()
        print("GoodSentry listed and paginated old and new issues across organization projects.")
    else:
        check()
        print("Returning GlitchTip listed the same issues and organization cursors across projects.")


def verify_organization_issue_project_selection(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    scoped = {**state, "org": org["slug"]}
    root = f"/api/0/organizations/{org['slug']}/issues/"
    expected = [read_issue_record(scoped, issue) for issue in fixture["issues"]]
    for row in expected:
        row.pop("userReportCount")

    def check(selected, limit=None):
        params = [("project", project_id) for project_id in selected]
        if limit:
            params.append(("limit", limit))
        return read_catalog_page_with(browser, root + "?" + urlencode(params), reader)

    first, second = [project["id"] for project in fixture["projects"]]
    for selected in (first, second):
        wanted = [row for row in expected if row["project"]["id"] == str(selected)]
        rows, _, hits = check([selected])
        assert rows == wanted and hits == len(wanted)
    unrelated = state["environment_filter"]["id"]
    rows, _, hits = check([second, unrelated, first, second, -1])
    assert rows == expected and hits == len(expected)
    rows, _, hits = check([unrelated, -1, 0])
    assert rows == [] and hits == 0
    wanted = [row for row in expected if row["project"]["id"] == str(second)]
    rows, links, hits = check([second, second], limit=1)
    assert rows == wanted[:1] and hits == len(wanted)
    following, _, hits = read_catalog_page_with(browser, links["next"], reader)
    assert following == wanted[1:] and hits == len(wanted)
    read_catalog_page_with(browser, root + "?" + urlencode({"project": "invalid"}), reader, 422)
    if candidate:
        print("GoodSentry preserved selected organization projects, scoped counts and cursors across new captures.")
    else:
        print("Returning GlitchTip returned the same selected organization projects and issue pages.")


def verify_organization_issue_environment(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/"
    scoped = {**state, "org": org["slug"]}
    expected = [read_issue_record(scoped, issue) for issue in fixture["issues"]]
    for row in expected:
        row.pop("userReportCount")
    staging = [row for row in expected if fixture["environments"][row["id"]] == "overview-staging"]
    production = [row for row in expected if fixture["environments"][row["id"]] == "overview-production"]

    def check(environments, wanted, *, projects=(), limit=None):
        params = [("environment", name) for name in environments] + [("project", project) for project in projects]
        if limit:
            params.append(("limit", limit))
        rows, links, hits = read_catalog_page_with(browser, root + "?" + urlencode(params), reader)
        assert rows == wanted[:limit] and hits == len(wanted)
        return links

    second = fixture["projects"][1]["id"]
    check(["overview-production"], production, projects=[second])
    check(["overview-staging"], staging)
    check(["overview-production", "overview-staging", "overview-staging"], expected)
    check(["OVERVIEW-STAGING", ""], [])
    check(["overview-production"], [], projects=[fixture["projects"][0]["id"]])
    links = check(["overview-staging"], staging, limit=1)
    rows, links, hits = read_catalog_page_with(browser, links["next"], reader)
    assert rows == staging[1:] and hits == len(staging)
    rows, _, _ = read_catalog_page_with(browser, links["previous"], reader)
    assert rows == staging[:1]
    if candidate:
        print("GoodSentry listed old and new organization issues by selected environments and projects.")
    else:
        print("Returning GlitchTip listed the same organization issues by environment.")


def verify_organization_issue_search(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/"
    scoped = {**state, "org": org["slug"]}
    new, second, first = (read_issue_record(scoped, issue) for issue in fixture["issues"])
    for row in (new, second, first):
        row.pop("userReportCount")

    def check(query, wanted, **filters):
        rows, links, hits = read_catalog_page_with(browser, root + "?" + urlencode({"query": query, **filters}), reader)
        assert rows == wanted[:filters.get("limit")] and hits == len(wanted)
        return links

    check("overview first", [first])
    check("overview-fir*", [first], environment="overview-staging")
    check('is:unresolved level:warning has:overview_marker overview', [new, first], environment="overview-staging")
    check('overview_marker:"indexed  & blue"', [first], project=fixture["projects"][0]["id"])
    check('overview_marker:"indexed & blue"', [])
    check("level:error is:resolved", [second], project=fixture["projects"][1]["id"])
    check('overview_marker:"delivered  & ready"', [new])
    check("level:warning overview", [], project=state["environment_filter"]["id"])
    links = check("has:overview_marker level:warning", [new, first], limit=1)
    rows, links, hits = read_catalog_page_with(browser, links["next"], reader)
    assert rows == [first] and hits == 2
    rows, _, _ = read_catalog_page_with(browser, links["previous"], reader)
    assert rows == [new]
    if candidate:
        print("GoodSentry searched and paginated scoped organization issues using stable query predicates.")
    else:
        print("Returning GlitchTip found the same organization issue query results across projects.")


def verify_organization_issue_event_query(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/"
    scoped = {**state, "org": org["slug"]}

    def lookup(selected, wanted, **filters):
        params = urlencode({"query": selected, **filters})
        with browser.open(Request(base + root + "?" + params, headers=reader), timeout=5) as reply:
            rows = json.load(reply)
            assert reply.headers["X-Sentry-Direct-Hit"] == "1"
            assert int(reply.headers["X-Hits"]) == len(wanted)
        assert rows == wanted

    first, second = fixture["projects"]
    cases = (
        (first["event"], first["id"], "overview-staging"),
        (second["event"], second["id"], "overview-production"),
        (fixture["new_event"], second["id"], "overview-staging"),
    )
    for event, project, environment in cases:
        row = read_issue_record(scoped, event["groupID"])
        row.pop("userReportCount")
        lookup(event["eventID"], [dict(row, matchingEventId=event["eventID"])], project=project)
        lookup(event["id"], [dict(row, matchingEventId=event["id"])], environment=environment)
        lookup(event["eventID"], [], environment="missing-overview-event-environment")
    lookup(state["before_event_document"]["eventID"], [])
    if candidate:
        print("GoodSentry found original and new organization issues by SDK and server event UUIDs.")
    else:
        print("Returning GlitchTip found the same organization issues by both event UUID forms.")


def verify_organization_issue_short_query(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/"
    scoped = {**state, "org": org["slug"]}

    def lookup(code, wanted, enabled, **filters):
        params = urlencode({"query": code, "shortIdLookup": enabled, **filters})
        with browser.open(Request(base + root + "?" + params, headers=reader), timeout=5) as reply:
            rows = json.load(reply)
            assert reply.headers.get("X-Sentry-Direct-Hit") == ("1" if wanted else None)
            assert int(reply.headers["X-Hits"]) == len(wanted)
        assert rows == wanted

    first, second = fixture["projects"]
    cases = ((first["event"], second["id"]), (second["event"], first["id"]),
             (fixture["new_event"], first["id"]))
    for event, other_project in cases:
        row = read_issue_record(scoped, event["groupID"])
        row.pop("userReportCount")
        assert row["matchingEventId"] is None
        code = " " + row["shortId"].lower() + " "
        filters = {"project": other_project, "environment": "missing-overview-short-query-environment"}
        lookup(code, [row], "1", **filters)
        lookup(code, [], "0", **filters)
    unrelated = read_issue_record(state, state["before_event_document"]["groupID"])
    lookup(unrelated["shortId"], [], "1", environment="missing-overview-short-query-environment")
    if candidate:
        print("GoodSentry returned old and new organization issues with scoped short-ID precedence.")
    else:
        print("Returning GlitchTip returned the same organization short-ID hits and fallbacks.")


def verify_organization_issue_date_window(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/?"
    scoped = {**state, "org": org["slug"]}
    for issue in (fixture["issues"][-1], fixture["issues"][0]):
        expected = read_issue_record(scoped, issue)
        expected.pop("userReportCount")
        displayed = datetime.fromisoformat(expected["firstSeen"])
        absolute = displayed.astimezone(timezone(timedelta(hours=2))).isoformat()
        upper = (displayed + timedelta(milliseconds=1)).isoformat()
        filters = {"project": expected["project"]["id"], "environment": fixture["environments"][issue]}
        for start, end, wanted in ((absolute, upper, [expected]), ("now - 60 m", "now", [expected]),
                                   (absolute, "now-0h", [expected]), (upper, absolute, [])):
            params = urlencode({"start": start, "end": end, **filters})
            rows, _, hits = read_catalog_page_with(browser, root + params, reader)
            assert rows == wanted and hits == len(wanted)
    read_catalog_page_with(browser, root + urlencode({"start": "now+1h"}), reader, 422)
    if candidate:
        print("GoodSentry selected old and new organization issues using absolute and relative first-seen windows.")
    else:
        print("Returning GlitchTip selected the same organization issues by first-seen windows.")


def send_structured_log_envelope(state, payload):
    dsn = urlsplit(state["dsn"])
    assert dsn.hostname == "127.0.0.1" and dsn.port == urlsplit(base).port
    headers = {"Content-Type": "application/x-sentry-envelope",
               "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}, sentry_client=goodsentry-log-fixture/1"}
    envelope = json.dumps({"dsn": state["dsn"]}).encode()
    item = json.dumps({"type": "log", "length": len(payload)}).encode()
    req = Request(base + "/api" + dsn.path + "/envelope/", b"\n".join((envelope, item, payload, b"")), headers)
    with build_opener(ProxyHandler({})).open(req, timeout=6) as response:
        assert response.status == 200


def configure_reference_log_policy(state):
    organization = state["org"]
    project = json.loads(request(f"/api/0/teams/{organization}/backend/projects/", 201, payload={
        "name": "Project Log Scrub Policy", "platform": "python",
    }))
    root = f"/api/0/projects/{organization}/{project['slug']}/"
    key, = json.loads(request(root + "keys/"))
    policy = {
        "enabled": True,
        "placeholder": "[Log hidden]",
        "scrub_emails": True,
        "sensitive_keys": ["log_private_marker"],
    }
    configure_reference_tag_policy(project["id"], policy)
    state["log_policy"] = {"project": int(project["id"]), "dsn": key["dsn"]["public"], "rows": []}
    check_log_policy(state, "reference")


def check_log_policy(state, label):
    fixture = state["log_policy"]
    marker = f"Project log scrub {label}"
    expected_body = marker + " [Log hidden]"
    payload = json.dumps({"items": [{
        "timestamp": int(time.time()) - 1 + 0.250,
        "level": "warn",
        "body": marker + " sample-log-policy@example.test",
        "attributes": {
            "log_private_marker": {"type": "string", "value": "synthetic-redact-me"},
            "visible_marker": {"type": "string", "value": "synthetic-keep-me"},
        },
        "fixture_context": {"log_private_marker": "synthetic-nested-value", "visible_marker": "nested-keep"},
    }]}).encode()
    send_structured_log_envelope(fixture, payload)
    root = f"/api/0/organizations/{state['org']}/logs/"
    read = release_bearer(state["token"])
    client = session_check.Browser(base)
    path = root + "?" + urlencode({"project": fixture["project"]})
    for attempt in range(45):
        matches = [row for row in client.document(path, headers=read) if row["body"].startswith(marker)]
        if matches:
            break
        if attempt == 44:
            raise AssertionError("The project-specific log policy fixture did not become visible")
        time.sleep(1)
    row, = matches
    assert row["body"] == expected_body, "The project-specific body scrubbing policy did not apply"
    assert row["data"]["log_private_marker"] == "[Log hidden]", "The typed attribute needs project scrubbing"
    assert row["data"]["visible_marker"] == "synthetic-keep-me"
    assert row["data"]["fixture_context"] == {"log_private_marker": "[Log hidden]", "visible_marker": "nested-keep"}
    assert client.document(root + row["id"] + "/", headers=read) == row
    fixture["rows"].append(row)


def check_otlp_sdk_logs(state, label):
    project = state["log_policy"]
    dsn = urlsplit(project["dsn"])
    assert dsn.hostname == "127.0.0.1" and dsn.port == urlsplit(base).port
    fixture = json.loads(subprocess.check_output([os.environ["GOODSENTRY_OTLP_LOG_FIXTURE"], label]))
    headers = {"Authorization": f"Bearer {dsn.username}", "Content-Type": "application/x-protobuf"}
    wire = base64.b64decode(fixture["wire"], validate=True)
    if label == "reference":
        wire = gzip.compress(wire)
        headers["Content-Encoding"] = "gzip"
    browser = session_check.Browser(base)
    browser.request("/v1/logs", 401, method="POST", headers={"Content-Type": "application/x-protobuf"})
    revoked_key = urlsplit(state["key_revoked_reference"]).username
    browser.request("/v1/logs", 401, method="POST",
                    headers={"Authorization": f"Bearer {revoked_key}", "Content-Type": "application/x-protobuf"})
    for paused in state["hard_pause"]:
        paused_key = urlsplit(paused["dsn"]).username
        pause_request = Request(base + "/v1/logs", data=wire,
                                headers={**headers, "Authorization": f"Bearer {paused_key}"}, method="POST")
        try:
            with browser.opener.open(pause_request, timeout=6):
                raise AssertionError("OTLP logs bypassed a paused organization or project")
        except HTTPError as response:
            assert response.code == 429 and int(response.headers["Retry-After"]) > 0
    wire_request = Request(base + "/v1/logs", data=wire, headers=headers, method="POST")
    with browser.opener.open(wire_request, timeout=6) as reply:
        assert reply.status == 200 and reply.headers["Content-Type"] == "application/x-protobuf"
        assert reply.read() == b""

    reader = release_bearer(state["token"])
    root = f"/api/0/organizations/{state['org']}/logs/"
    query = urlencode({"project": project["project"], "service": fixture["service"]})
    for attempt in range(45):
        rows = browser.document(root + "?" + query, headers=reader)
        if len(rows) == 2:
            break
        if attempt == 44:
            raise AssertionError("Two accepted protobuf log records did not become visible")
        time.sleep(1)
    warn, info = rows
    assert warn["body"] == f"OTLP {label} fixture [Log hidden]"
    assert warn["severityNumber"] == 13 and warn["traceID"].replace("-", "") == fixture["trace"]
    assert warn["spanID"] == fixture["span"]
    assert warn["data"] == {"fixture.override": "record", "log_private_marker": "[Log hidden]", "pool.size": 7}
    assert info["body"] == f"OTLP {label} companion" and info["severityNumber"] == 9
    assert info["traceID"] is None and info["spanID"] is None
    assert info["data"] == {"fixture.override": "resource"}
    for row, level, millis in ((warn, "warn", fixture["millis"]), (info, "info", fixture["millis"] - 1000)):
        assert row["level"] == level and row["projectId"] == project["project"]
        assert (row["service"], row["environment"], row["host"]) == (fixture["service"], "otlp-local", "otlp-linux")
        assert int(row["id"].replace("-", "")[:12], 16) == millis
        assert browser.document(root + row["id"] + "/", headers=reader) == row
    project["rows"].extend(rows)
    state.setdefault("otlp_sdk_rows", {})[label] = rows
    if label == "reference":
        print("Pinned GlitchTip accepted compressed OTLP protobuf logs and applied the target project scrub policy.")
    else:
        print("GoodSentry accepted protobuf OTLP logs and applied the same project scrub policy.")


def capture_otlp_json_logs(state, label):
    fixture = state["log_policy"]
    dsn = urlsplit(fixture["dsn"])
    assert dsn.hostname == "127.0.0.1" and dsn.port == urlsplit(base).port
    service = "otlp-json-" + label
    environment, host = "otlp-json-local", "otlp-json-linux"
    trace, span = uuid4(), "1820abcdef607080"
    millis = (int(time.time()) - 1) * 1000 + 187
    nanos = millis * 1_000_000
    first = f"OTLP JSON {label} inventory "
    companion = f"OTLP JSON {label} companion"

    def attribute(key, field, value):
        return {"key": key, "value": {field: value}}

    resource = {"attributes": [
        attribute("service.name", "stringValue", service),
        attribute("deployment.environment.name", "stringValue", environment),
        attribute("host.name", "stringValue", host),
        attribute("fixture.override", "stringValue", "resource"),
    ]}
    logs = [{
        "timeUnixNano": str(nanos), "severityNumber": 13,
        "body": {"stringValue": first + "local-person@example.test"},
        "traceId": trace.hex.upper(), "spanId": span.upper(),
        "attributes": [
            attribute("fixture.override", "stringValue", "record"),
            attribute("pool.size", "intValue", "7"),
            attribute("queue.depth", "intValue", 3),
            attribute("log_private_marker", "stringValue", "synthetic-redact-me"),
        ],
    }, {
        "observedTimeUnixNano": nanos - 1_000_000_000, "severityNumber": 9,
        "body": {"stringValue": companion},
    }]
    payload = json.dumps({"resourceLogs": [{"resource": resource, "scopeLogs": [{"logRecords": logs}]}]}).encode()
    headers = {"Content-Type": "application/json"}
    if label == "reference":
        payload = gzip.compress(payload)
        headers["Content-Encoding"] = "gzip"

    browser = session_check.Browser(base)
    endpoint = base + "/v1/logs?" + urlencode({"glitchtip_key": dsn.username})
    wire = Request(endpoint, data=payload, headers=headers, method="POST")
    with browser.opener.open(wire, timeout=6) as reply:
        assert reply.status == 200 and reply.headers["Content-Type"] == "application/json"
        assert json.loads(reply.read()) == {}
    reader = release_bearer(state["token"])
    root = f"/api/0/organizations/{state['org']}/logs/"
    query = urlencode({"project": fixture["project"], "service": service})
    for attempt in range(45):
        rows = browser.document(root + "?" + query, headers=reader)
        if len(rows) == 2:
            break
        if attempt == 44:
            raise AssertionError("Two accepted OTLP JSON records did not become visible")
        time.sleep(1)
    warn, info = rows
    assert warn["body"] == first + "[Log hidden]" and info["body"] == companion
    assert (warn["traceID"], warn["spanID"]) == (str(trace), span)
    assert info["traceID"] is None and info["spanID"] is None
    assert warn["data"] == {"fixture.override": "record", "pool.size": "7", "queue.depth": 3,
                            "log_private_marker": "[Log hidden]"}
    assert info["data"] == {"fixture.override": "resource"}
    for row, level, number, at in ((warn, "warn", 13, millis), (info, "info", 9, millis - 1000)):
        assert row["level"] == level and row["severityNumber"] == number
        assert (row["projectId"], row["service"], row["environment"], row["host"]) == (
            fixture["project"], service, environment, host)
        assert int(row["id"].replace("-", "")[:12], 16) == at
        assert browser.document(root + row["id"] + "/", headers=reader) == row
    fixture["rows"].extend(rows)
    state.setdefault("otlp_json_rows", {})[label] = rows
    print(f"{label} authenticated OTLP JSON with the existing project-key query field.")
    if label == "reference":
        print("Pinned GlitchTip accepted canonical OTLP JSON and preserved hexadecimal identifiers and decimal-string values.")
    else:
        print("GoodSentry accepted canonical OTLP JSON and applied the same project scrub policy.")


def verify_otlp_log_counts_on_return(state, captures):
    root = f"/api/0/organizations/{state['org']}/logs/"
    reader = release_bearer(state["token"])
    browser = session_check.Browser(base)
    for rows in captures.values():
        for row in rows:
            assert browser.document(root + row["id"] + "/", headers=reader) == row
            params = {"project": row["projectId"], "level": row["level"], "service": row["service"],
                      "environment": row["environment"]}
            stats = browser.document(root + "stats/?" + urlencode(params), headers=reader)
            assert stats["series"] == [{"name": row["level"], "data": [1]}]
            hour = datetime.fromisoformat(row["timestamp"]).astimezone(timezone.utc).replace(minute=0, second=0, microsecond=0)
            interval, = stats["intervals"]
            assert datetime.fromisoformat(interval) == hour

def verify_otlp_sdk_logs_on_return(state):
    verify_otlp_log_counts_on_return(state, state["otlp_sdk_rows"])
    print("Returning GlitchTip read original and candidate protobuf OTLP logs and hourly counts.")
    verify_otlp_log_counts_on_return(state, state["otlp_json_rows"])
    print("Returning GlitchTip read original and candidate OTLP JSON logs and hourly counts.")


def verify_log_policy_on_return(state):
    fixture = state["log_policy"]
    root = f"/api/0/organizations/{state['org']}/logs/"
    path = root + "?" + urlencode({"project": fixture["project"]})
    read = release_bearer(state["token"])
    client = session_check.Browser(base)
    expected = sorted(fixture["rows"], key=lambda row: row["id"], reverse=True)
    assert client.document(path, headers=read) == expected
    for row in expected:
        assert client.document(root + row["id"] + "/", headers=read) == row
    print("Returning GlitchTip confirmed project-specific scrubbing on original and GoodSentry log rows.")


def verify_candidate_log_envelope(state):
    trace = uuid4()
    # Both records must fit in the current UTC partition on a fresh DB.
    now = time.time()
    if now % 86400 < 3:
        time.sleep(3 - now % 86400)
    timestamp = int(time.time()) - 1 + 0.120
    body = "GoodSentry candidate structured batch"
    service, environment, host = "replacement-candidate-worker", "replacement-logs", "candidate-local"
    payload = json.dumps({"items": [
        {"timestamp": timestamp, "level": "warn", "body": body, "trace_id": trace.hex,
         "span_id": "93456789abcdef01", "attributes": {
             "sentry.service": {"value": service, "type": "string"},
             "sentry.environment": {"value": environment, "type": "string"},
             "host.name": {"value": host, "type": "string"},
             "sentry.severity_number": {"value": 13, "type": "integer"},
             "fixture.batch": {"value": 7, "type": "integer"},
         }},
        {"timestamp": int(timestamp) - 1, "level": "info", "body": body + " companion"},
    ]}).encode()
    send_structured_log_envelope(state, payload)
    root = f"/api/0/organizations/{state['org']}/logs/"
    project = int(state["projects"][project_slug])
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    path = root + "?" + urlencode({"project": project})
    rows = client.document(path, headers=reader)
    written = [row for row in rows if row["body"] in (body, body + " companion")]
    assert len(written) == 2
    first, second = written
    assert first["body"] == body and first["severityNumber"] == 13 and first["level"] == "warn"
    assert first["service"] == service and first["environment"] == environment and first["host"] == host
    assert first["spanID"] == "93456789abcdef01" and first["traceID"] == str(trace) and first["data"]["fixture.batch"] == 7
    assert second["level"] == "info" and second["traceID"] is None and second["spanID"] is None
    old = state["hot_log_detail"]["list"]
    assert rows == sorted(old + written, key=lambda row: row["id"], reverse=True)
    for row in written:
        assert row["projectId"] == project and client.document(root + row["id"] + "/", headers=reader) == row
    assert client.document(root + "?" + urlencode({"project": state["projects"]["control"]}), headers=reader) == []
    state["written_logs"] = written
    print("GoodSentry captured the structured SDK log envelope and returned both newly stored records.")


def verify_candidate_window_log(state, *, previous_day=False):
    now = datetime.now(timezone.utc)
    midnight = now.replace(hour=0, minute=0, second=0, microsecond=0)
    until_rollover = (midnight + timedelta(days=1) - now).total_seconds()
    if until_rollover < 5:
        time.sleep(until_rollover + 0.1)
        midnight = datetime.now(timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
    if previous_day:
        when = midnight - timedelta(milliseconds=750)
        body = "Synthetic GoodSentry log before the UTC rollover"
    else:
        when = datetime.now(timezone.utc)
        when = when.replace(microsecond=when.microsecond // 1000 * 1000)
        body = "Synthetic GoodSentry log in the current UTC range"
    resource = "daily-partition-fixture"
    payload = json.dumps({"items": [{
        "timestamp": when.timestamp(), "level": "warn", "body": body,
        "service": resource, "environment": resource, "host": resource,
    }]}).encode()
    send_structured_log_envelope(state, payload)
    root = f"/api/0/organizations/{state['org']}/logs/"
    project = int(state["projects"][project_slug])
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    rows = client.document(root + "?" + urlencode({"project": project}), headers=reader)
    found, = [row for row in rows if row["body"] == body]
    assert datetime.fromisoformat(found["timestamp"].replace("Z", "+00:00")) == when
    assert client.document(root + found["id"] + "/", headers=reader) == found
    state["written_logs"].append(found)
    state["window_log"] = found
    print("GoodSentry captured the time-filter log with its exact timestamp and detail.")


def verify_organization_log_stats(state, *, candidate):
    organization = state["org"]
    root = f"/api/0/organizations/{organization}/logs/stats/"
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    first_project = int(state["projects"][project_slug])
    second_project = state["log_policy"]["project"]
    current = state["hot_log_detail"]["list"] + state["written_logs"]
    policy = state["log_policy"]["rows"]

    def expected(rows):
        def hour(row):
            value = datetime.fromisoformat(row["timestamp"].replace("Z", "+00:00"))
            return value.replace(minute=0, second=0, microsecond=0).strftime("%Y-%m-%dT%H:%M:%SZ")

        pairs = [(hour(row), row["level"]) for row in rows]
        intervals = sorted({timestamp for timestamp, _ in pairs})
        levels = {level for _, level in pairs}
        series = [{"name": level, "data": [pairs.count((timestamp, level)) for timestamp in intervals]}
                  for level in ("trace", "debug", "info", "warn", "error", "fatal") if level in levels]
        return {"intervals": intervals, "series": series}

    assert client.document(root, headers=reader) == expected(current + policy)
    for selected, rows in (
        ([first_project], current),
        ([second_project], policy),
        ([second_project, first_project, first_project, -1], current + policy),
        ([int(state["projects"]["control"]), -1], []),
    ):
        query = urlencode({"project": selected}, doseq=True)
        assert client.document(root + "?" + query, headers=reader) == expected(rows)
    level_cases = (
        ({"level": ["WARNING", "warn", "unknown"], "project": first_project},
         [row for row in current if row["level"] == "warn"]),
        ({"level": ["INFO", "warning"], "project": [first_project, second_project]},
         [row for row in current + policy if row["level"] in ("info", "warn")]),
        ({"level": ["invalid", ""]}, current + policy),
        ({"level": ["trace", "fatal"], "project": second_project}, []),
    )
    for filters, rows in level_cases:
        assert client.document(root + "?" + urlencode(filters, doseq=True), headers=reader) == expected(rows)
    def bucket(value):
        return md5(value.encode(), usedforsecurity=False).digest()[0] if value else 0

    before = state["hot_log_detail"]["document"]
    after = state["written_logs"][0]
    resource_cases = (
        ([before["service"], before["service"]], [before["environment"]], None),
        ([before["service"], after["service"]], [], "warn"),
        ([], [before["environment"], after["environment"]], None),
        ([after["service"]], [before["environment"]], None),
    )
    for services, environments, level in resource_cases:
        service_buckets = {bucket(name) for name in services}
        environment_buckets = {bucket(name) for name in environments}
        query = {"project": first_project}
        if services:
            query["service"] = services
        if environments:
            query["environment"] = environments
        if level:
            query["level"] = level
        selected = [row for row in current
                    if (not service_buckets or bucket(row["service"]) in service_buckets)
                    and (not environment_buckets or bucket(row["environment"]) in environment_buckets)
                    and (level is None or row["level"] == level)]
        assert client.document(root + "?" + urlencode(query, doseq=True), headers=reader) == expected(selected)
    prior = state["window_log"]
    hour = datetime.fromisoformat(prior["timestamp"].replace("Z", "+00:00")).replace(minute=0, second=0, microsecond=0)
    selected_filter = {"project": first_project, "service": prior["service"],
                       "environment": prior["environment"], "level": prior["level"]}
    old_start = (hour - timedelta(days=100)).isoformat()
    cap_end = hour + timedelta(days=90)
    time_cases = (
        (hour.isoformat(), (hour + timedelta(hours=1)).isoformat(), [prior]),
        ((hour + timedelta(milliseconds=1)).isoformat(), (hour + timedelta(hours=1)).isoformat(), []),
        (old_start, cap_end.isoformat(), [prior]),
        (old_start, (cap_end + timedelta(milliseconds=1)).isoformat(), []),
    )
    for start, end, rows in time_cases:
        query = urlencode({"start": start, "end": end, **selected_filter})
        assert client.document(root + "?" + query, headers=reader) == expected(rows)
    if candidate:
        print("GoodSentry returned hourly log statistics within explicit bounds and the pinned ninety-day cap.")
    else:
        print("Returning GlitchTip returned the same date-window hourly log statistics.")


def verify_window_log_on_return(state):
    root = f"/api/0/organizations/{state['org']}/logs/"
    project = int(state["projects"][project_slug])
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    row = state["window_log"]
    assert client.document(root + row["id"] + "/", headers=reader) == row
    filters = {"project": project, "service": row["service"], "environment": row["environment"], "level": "warn"}
    hourly = client.document(root + "stats/?" + urlencode(filters), headers=reader)
    assert hourly["series"] == [{"name": "warn", "data": [1]}]
    hour = datetime.fromisoformat(row["timestamp"].replace("Z", "+00:00")).replace(minute=0, second=0, microsecond=0)
    interval, = hourly["intervals"]
    assert datetime.fromisoformat(interval.replace("Z", "+00:00")) == hour
    print("Returning GlitchTip read the time-filter log and its hourly count from the shared range.")


def verify_log_envelope_on_return(state):
    root = f"/api/0/organizations/{state['org']}/logs/"
    project = int(state["projects"][project_slug])
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    written = state["written_logs"]
    expected = sorted(state["hot_log_detail"]["list"] + written, key=lambda row: row["id"], reverse=True)
    assert client.document(root + "?" + urlencode({"project": project}), headers=reader) == expected
    for row in written:
        assert client.document(root + row["id"] + "/", headers=reader) == row
    first = written[0]
    filters = {"project": project, "level": "warn", "service": first["service"], "environment": first["environment"]}
    volume = client.document(root + "stats/?" + urlencode(filters), headers=reader)
    assert volume["series"] == [{"name": "warn", "data": [1]}]
    timestamp = datetime.fromisoformat(first["timestamp"].replace("Z", "+00:00"))
    hour = timestamp.replace(minute=0, second=0, microsecond=0)
    interval, = volume["intervals"]
    assert datetime.fromisoformat(interval.replace("Z", "+00:00")) == hour
    for resource in ("service", "environment", "host"):
        entries = client.document(root + "resources/?" + urlencode({"resource_type": resource}), headers=reader)
        match = [item for item in entries if item["name"] == first[resource]]
        assert len(match) == 1 and match[0]["type"] == resource
    print("Returning GlitchTip read the GoodSentry log records, hourly counts and resource entries.")


def seed_hot_log_detail(state):
    root = f"/api/0/organizations/{state['org']}/logs/"
    project = state["projects"][project_slug]
    trace = uuid4()
    body = "Existing structured log detail fixture"
    earlier = body + " companion"
    payload = json.dumps({"items": [{
        "timestamp": int(time.time()) - 2 + 0.120,
        "level": "warn",
        "body": body,
        "trace_id": trace.hex,
        "span_id": "8a01020304b0c0d0",
        "attributes": {
            "sentry.service": {"value": "batch-worker", "type": "string"},
            "sentry.environment": {"value": "replacement-local", "type": "string"},
            "host.name": {"value": "local", "type": "string"},
            "sentry.severity_number": {"value": 13, "type": "integer"},
            "fixture.accepted": {"value": True, "type": "boolean"},
        },
    }, {"timestamp": int(time.time()) - 3, "level": "info", "body": earlier}]}).encode()
    send_structured_log_envelope(state, payload)
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    path = root + "?" + urlencode({"project": project, "query": body})
    for attempt in range(45):
        rows = [row for row in client.document(path, headers=reader) if row["body"] in (body, earlier)]
        if len(rows) == 2:
            break
        if attempt == 44:
            raise AssertionError("The accepted structured log did not become visible")
        time.sleep(1)
    document, companion = rows
    assert document["body"] == body and companion["body"] == earlier
    assert document["projectId"] == int(project) and document["level"] == "warn"
    assert document["traceID"] == str(trace) and document["spanID"] == "8a01020304b0c0d0"
    assert document["severityNumber"] == 13 and document["data"]["fixture.accepted"] is True
    assert document["service"] == "batch-worker" and document["environment"] == "replacement-local"
    assert document["host"] == "local"
    detail = root + document["id"] + "/"
    assert client.document(detail, headers=reader) == document
    state["hot_log_detail"] = {"path": detail, "document": document, "list": rows}
    print("Pinned GlitchTip exposed an authorized structured log detail after envelope capture.")


def verify_hot_log_detail(state, *, candidate):
    saved = state["hot_log_detail"]
    client = session_check.Browser(base)
    reader = release_bearer(state["token"])
    assert client.document(saved["path"], headers=reader) == saved["document"]
    client.request(saved["path"], 401)
    foreign = saved["path"].replace("/" + state["org"] + "/", "/" + state["lookup_control_org"] + "/", 1)
    assert foreign != saved["path"]
    client.request(foreign, 404, headers=reader)
    if candidate:
        print("GoodSentry read the original structured log detail through the shared PostgreSQL schema.")
    else:
        print("Returning GlitchTip read the same original structured log detail.")


def verify_hot_log_list(state, *, candidate):
    stored = state["hot_log_detail"]
    expected = stored["list"] if candidate else sorted(stored["list"] + state["written_logs"],
                                                      key=lambda row: row["id"], reverse=True)
    first, second = expected[:2]
    root = f"/api/0/organizations/{state['org']}/logs/?"
    selected = [state["projects"][project_slug], state["projects"]["control"]]
    params = urlencode({"project": [*selected, selected[0]], "limit": 1}, doseq=True)
    browser = build_opener(ProxyHandler({}))
    reader = release_bearer(state["token"])
    rows, links, hits = read_catalog_page_with(browser, root + params, reader)
    assert rows == [first] and hits == len(expected) and links["previous"] is None
    rows, links, hits = read_catalog_page_with(browser, links["next"], reader)
    assert rows == [second] and hits == 1 and links["previous"] is None
    assert (links["next"] is not None) == (len(expected) > 2)
    empty, _, hits = read_catalog_page_with(browser, root + urlencode({"project": selected[1]}), reader)
    assert empty == [] and hits == 0
    for values, wanted in (
        (["WARNING", "warn", "unknown"], [row for row in expected if row["level"] == "warn"]),
        (["INFO", "info"], [row for row in expected if row["level"] == "info"]),
        (["invalid", ""], expected),
        (["fatal", "trace"], []),
    ):
        query = urlencode({"project": selected, "level": values, "limit": 1}, doseq=True)
        rows, links, hits = read_catalog_page_with(browser, root + query, reader)
        assert rows == wanted[:1] and hits == len(wanted) and links["previous"] is None
        if len(wanted) > 1:
            rows, _, hits = read_catalog_page_with(browser, links["next"], reader)
            assert rows == wanted[1:2] and hits == 1
        else:
            assert links["next"] is None
    resource_row = stored["document"]
    for resource in ("service", "environment", "host"):
        value = resource_row[resource]
        for query_value, wanted in (
            (value, [row for row in expected if row[resource] == value]),
            (value.upper(), []),
            (["missing-selector", value], [row for row in expected if row[resource] == value]),
            ([value, ""], expected),
        ):
            query = urlencode({"project": selected, resource: query_value, "limit": 1}, doseq=True)
            rows, links, hits = read_catalog_page_with(browser, root + query, reader)
            assert rows == wanted[:1] and hits == len(wanted) and links["previous"] is None
            if len(wanted) > 1:
                following = wanted[1:2]
                next_path = links["next"]
                if query_value == [value, ""]:
                    link_values = parse_qs(urlsplit(next_path).query, keep_blank_values=True)
                    assert link_values[resource] == [value]
                    following = [row for row in expected[1:] if row[resource] == value][:1]
                rows, _, hits = read_catalog_page_with(browser, next_path, reader)
                assert rows == following and hits == len(following), (resource, query_value)
            else:
                assert links["next"] is None
    query = urlencode({"project": selected, "level": "warning",
                       **{resource: resource_row[resource] for resource in ("service", "environment", "host")}},
                      doseq=True)
    rows, _, hits = read_catalog_page_with(browser, root + query, reader)
    assert rows == [resource_row] and hits == 1
    if candidate:
        print("GoodSentry filtered stored log records by exact service, environment and host.")
    else:
        for written in (state["written_logs"][0], state["window_log"]):
            query = urlencode({"project": selected, "level": "warning",
                               **{resource: written[resource] for resource in ("service", "environment", "host")}},
                              doseq=True)
            rows, _, hits = read_catalog_page_with(browser, root + query, reader)
            assert rows == [written] and hits == 1
        print("Returning GlitchTip returned the same exact resource-filtered log records.")
    traced = [row for row in expected if row["traceID"]]
    assert len(traced) == (1 if candidate else 2)
    for document in traced:
        trace = document["traceID"]
        for selector in (trace, trace.upper(), trace.replace("-", "")):
            query = urlencode({"project": selected, "traceId": selector, "level": "warning"}, doseq=True)
            rows, _, hits = read_catalog_page_with(browser, root + query, reader)
            assert rows == [document] and hits == 1
    for selector, wanted in (("", expected), (str(uuid4()), [])):
        query = urlencode({"project": selected, "traceId": selector}, doseq=True)
        rows, _, hits = read_catalog_page_with(browser, root + query, reader)
        assert rows == wanted and hits == len(wanted)
    matching = [row for row in expected if "structured" in row["body"].lower()]
    assert len(matching) >= 2
    for value, wanted in (
        ("sTRucTURed", matching), (" structured ", matching),
        (["never-matches", "structured"], matching), ("", expected),
        ("%", []), ("_", []), (chr(92), []),
    ):
        query = urlencode({"project": selected, "query": value, "limit": 1}, doseq=True)
        rows, links, hits = read_catalog_page_with(browser, root + query, reader)
        assert rows == wanted[:1] and hits == len(wanted) and links["previous"] is None
        if len(wanted) > 1:
            rows, _, hits = read_catalog_page_with(browser, links["next"], reader)
            assert rows == wanted[1:2] and hits == 1
        else:
            assert links["next"] is None
    sample = stored["document"]
    first_ms = int(sample["id"].replace("-", "")[:12], 16)
    start = datetime.fromtimestamp(first_ms / 1000, timezone.utc)
    next_ms = start + timedelta(milliseconds=1)
    within_millisecond = start + timedelta(microseconds=500)
    for bounds, wanted in (
        ({"start": start.isoformat(), "end": next_ms.isoformat()},
         [row for row in expected if int(row["id"].replace("-", "")[:12], 16) == first_ms]),
        ({"start": start.isoformat(), "end": within_millisecond.isoformat()}, []),
        ({"end": start.isoformat()},
         [row for row in expected if int(row["id"].replace("-", "")[:12], 16) < first_ms]),
        ({"start": start.isoformat()},
         [row for row in expected if int(row["id"].replace("-", "")[:12], 16) >= first_ms]),
    ):
        query = urlencode({"project": selected, **bounds}, doseq=True)
        rows, links, hits = read_catalog_page_with(browser, root + query, reader)
        assert rows == wanted and hits == len(wanted) and links["next"] is None
    if candidate:
        print("GoodSentry matched inclusive and exclusive hot log time bounds.")
    else:
        print("Returning GlitchTip returned the same time-windowed hot log records.")
    if candidate:
        print("GoodSentry searched stored log bodies as literal text and continued filtered pages.")
    else:
        print("Returning GlitchTip returned the same literal log body matches and filtered pages.")
    if candidate:
        print("GoodSentry selected the original log trace by its exact ID.")
    else:
        print("Returning GlitchTip selected original and candidate log traces by exact ID.")
    if candidate:
        print("GoodSentry listed severity-filtered structured logs and continued their forward pages.")
    else:
        print("Returning GlitchTip returned the same severity-filtered log list and forward pages.")


def read_organization_log_resources(state, *, organization=None, kind=None):
    organization = organization or state["org"]
    root = f"/api/0/organizations/{organization}/logs/resources/"
    if kind is not None:
        root += "?" + urlencode({"resource_type": kind})
    reader = release_bearer(state["token"])
    rows = session_check.Browser(base).document(root, headers=reader)
    result = {(row["type"], row["name"]): row["lastSeen"] for row in rows}
    assert len(result) == len(rows)
    timestamps = [datetime.fromisoformat(row["lastSeen"].replace("Z", "+00:00")) for row in rows]
    assert timestamps == sorted(timestamps, reverse=True)
    return sorted((kind, name, seen) for (kind, name), seen in result.items())


def seed_organization_log_resource_rows(state):
    rows = state["hot_log_detail"]["list"] + state["otlp_sdk_rows"]["reference"] + state["otlp_json_rows"]["reference"]
    expected = {(kind, row[kind]) for row in rows
                for kind in ("service", "environment", "host") if row[kind]}
    for attempt in range(45):
        rows = read_organization_log_resources(state)
        if {(kind, name) for kind, name, _ in rows} == expected:
            state["original_log_resources"] = rows
            return
        if attempt == 44:
            raise AssertionError("The original structured log resources did not become visible")
        time.sleep(1)


def verify_organization_log_resources(state, *, candidate):
    old_otlp = state["otlp_sdk_rows"]["reference"] + state["otlp_json_rows"]["reference"]
    new_otlp = state["otlp_sdk_rows"]["candidate"] + state["otlp_json_rows"]["candidate"]
    rows = state["hot_log_detail"]["list"] + state["written_logs"] + old_otlp + new_otlp
    kinds = ("service", "environment", "host")
    expected_keys = {(kind, row[kind]) for row in rows for kind in kinds if row[kind]}
    actual = read_organization_log_resources(state)
    seen_by_key = {(kind, name): seen for kind, name, seen in actual}
    assert set(seen_by_key) == expected_keys
    updated = {(kind, row[kind]) for row in new_otlp for kind in kinds if row[kind]}
    for kind, name, original in state["original_log_resources"]:
        observed = seen_by_key[(kind, name)]
        if (kind, name) in updated:
            assert datetime.fromisoformat(observed) >= datetime.fromisoformat(original)
        else:
            assert observed == original
    for kind in ("service", "environment", "host"):
        wanted = [row for row in actual if row[0] == kind]
        assert read_organization_log_resources(state, kind=kind) == wanted
    assert read_organization_log_resources(state, kind="") == actual
    assert read_organization_log_resources(state, kind="unlisted") == []
    assert read_organization_log_resources(state, organization=state["lookup_control_org"]) == []
    if candidate:
        state["replacement_log_resources"] = actual
        print("GoodSentry listed original and newly recorded log resources by observation and type.")
    else:
        assert actual == list(map(tuple, state["replacement_log_resources"]))
        print("Returning GlitchTip returned the same scoped log resources and timestamps.")


def verify_organization_issue_ids(state, *, candidate):
    fixture = state["organization_issue_list"]
    org = fixture["organization"]
    reader = release_bearer(state["token"])
    browser = build_opener(ProxyHandler({}))
    root = f"/api/0/organizations/{org['slug']}/issues/?"
    scoped = {**state, "org": org["slug"]}
    expected = [read_issue_record(scoped, issue) for issue in fixture["issues"]]
    for row in expected:
        row.pop("userReportCount")

    first, second = fixture["projects"]
    first_row = next(row for row in expected if row["id"] == first["event"]["groupID"])
    second_row = next(row for row in expected if row["id"] == second["event"]["groupID"])
    unrelated = state["before_event_document"]["groupID"]

    def page(ids, **filters):
        params = urlencode({"id": ids, **filters}, doseq=True)
        return read_catalog_page_with(browser, root + params, reader)

    rows, _, hits = page(first_row["id"])
    assert rows == [first_row] and hits == 1
    ids = [row["id"] for row in expected]
    rows, _, hits = page([*ids, ids[0], unrelated, -1], environment="overview-staging",
                         query="level:warning", sort="-first_seen")
    wanted = [row for row in expected if fixture["environments"][row["id"]] == "overview-staging"]
    assert rows == wanted and hits == len(wanted)
    rows, _, hits = page([*ids, unrelated], project=second["id"], environment="overview-production")
    assert rows == [second_row] and hits == 1
    rows, _, hits = page([unrelated, 0])
    assert rows == [] and hits == 0

    rows, links, hits = page([*ids, ids[0], unrelated], sort="-first_seen", limit=1)
    assert rows == expected[:1] and hits == len(expected)
    rows, links, hits = read_catalog_page_with(browser, links["next"], reader)
    assert rows == expected[1:2] and hits == len(expected)
    rows, _, hits = read_catalog_page_with(browser, links["previous"], reader)
    assert rows == expected[:1] and hits == len(expected)

    direct_cases = (
        ({"query": second_row["shortId"], "shortIdLookup": 1}, [second_row]),
        ({"query": second["event"]["eventID"]}, []),
    )
    for filters, wanted in direct_cases:
        query = urlencode({"id": first_row["id"], **filters})
        with browser.open(Request(base + root + query, headers=reader), timeout=5) as reply:
            assert reply.headers.get("X-Sentry-Direct-Hit") == "1"
            assert int(reply.headers["X-Hits"]) == len(wanted)
            assert json.load(reply) == wanted
    read_catalog_page_with(browser, root + urlencode({"id": [ids[0], "invalid"]}, doseq=True), reader, 422)
    if candidate:
        print("GoodSentry selected old and new organization issues by explicit numeric IDs.")
    else:
        print("Returning GlitchTip selected the same explicit organization issue IDs and pages.")


def verify_organization_issue_sort(state, *, candidate):
    count_fixture = state["project_issue_count_order"]
    priority_fixture = state["project_issue_priority_order"]
    reader = release_bearer(state["token"])
    client = session_check.Browser(base)
    root = f"/api/0/organizations/{state['org']}/"
    coalesced = [*count_fixture["rows"], *priority_fixture["rows"]]
    documents = {item: read_issue_record(state, item) for item, _ in coalesced}

    def key(row, family):
        issue, count = row
        if family == "count":
            return count
        if family == "first_seen":
            return datetime.fromisoformat(documents[issue]["firstSeen"])
        observed = datetime.fromisoformat(documents[issue]["lastSeen"])
        if family == "last_seen":
            return observed
        return log10(count) + observed.timestamp() / 300000

    for family in ("first_seen", "last_seen", "count", "priority"):
        rows = count_fixture["rows"] if family == "count" else coalesced
        selected = [count_fixture["id"]] if family == "count" else [count_fixture["id"], priority_fixture["id"]]
        for sort in (family, "-" + family):
            expected = sorted(map(tuple, rows), key=lambda row: key(row, family), reverse=sort.startswith("-"))
            if candidate or family != "priority":
                walk_issue_order(state, {"root": root}, sort, expected, project=selected)
            else:
                params = {"sort": sort, "project": selected, "environment": "issue-level-replacement", "query": "level:warning"}
                observed = client.document(root + "issues/?" + urlencode(params, doseq=True), headers=reader)
                assert [(row["id"], int(row["count"])) for row in observed] == expected
    if candidate:
        print("GoodSentry sorted organization issue results by time, count and priority with scoped pages.")
    else:
        print("Returning GlitchTip ranked the same organization issues and continued time and count pages.")


def login_comment_author():
    author = session_check.Browser(base)
    author.request(session_check.SESSION_API, 401)
    author.request(session_check.ACCOUNT_API + "/login", method="POST", payload={
        "email": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    return author


def seed_comment_moderation(state):
    author = login_comment_author()
    fixtures = []
    for org, reviewer_role in (("comment-member", "member"), ("comment-manager", "manager")):
        team = author.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "moderation"})
        slug = "moderated-issue"
        project = author.document(f"/api/0/teams/{org}/{team['slug']}/projects/", 201, method="POST",
                                  payload={"name": "Moderated Issue", "slug": slug, "platform": "go"})
        keys = author.document(f"/api/0/projects/{org}/{slug}/keys/")
        group = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"]}
        scoped = {**state, "org": org}
        event = send_exception(group)
        issue = grouping_reference_event(scoped, group, event)
        endpoint = reference_issue_comments_path(scoped, issue)
        samples = {}
        for identity in ("operator", "other"):
            for use in ("edit", "delete"):
                content = {"data": {"text": f"{identity} keeps a {use} note.\nOriginal line."}}
                if identity == "operator":
                    note = json.loads(request(endpoint, 201, payload=content))
                else:
                    note = author.document(endpoint, 201, method="POST", payload=content)
                samples[f"{identity}-{use}"] = note
        permitted = "operator" if reviewer_role == "member" else "other"
        editable = samples[permitted + "-edit"]
        edited = json.loads(request(endpoint + str(editable["id"]) + "/", method="PUT", payload={
            "data": {"text": "GlitchTip edited the permitted note."},
        }))
        assert edited["id"] == editable["id"] and edited["user"] == editable["user"]
        assert edited["dateCreated"] == editable["dateCreated"]
        samples[permitted + "-edit"] = edited
        if reviewer_role == "member":
            forbidden = endpoint + str(samples["other-edit"]["id"]) + "/"
            request(forbidden, 403, method="PUT", payload={"data": {"text": "Rejected edit"}})
            request(forbidden, 403, method="DELETE", payload={})
        if reviewer_role == "manager":
            gone = author.document(endpoint, 201, method="POST", payload={"data": {"text": "Reference-only discard"}})
        else:
            gone = json.loads(request(endpoint, 201, payload={"data": {"text": "Reference-only discard"}}))
        request(endpoint + str(gone["id"]) + "/", 204, method="DELETE", payload={})
        results = reference_issue_comments(scoped, issue)
        assert {item["id"] for item in results} == {item["id"] for item in samples.values()}
        fixtures.append({"org": org, "scope": reviewer_role, "group": group, "issue": issue,
                         "event": event, "permitted": permitted, "samples": samples})
    state["comment_moderation"] = fixtures
    print("GlitchTip applied canonical author and moderator permissions to comment edits and deletions.")


def submit_comment_moderation(path, action, data, expected=200):
    headers = candidate_authorization()
    try:
        with http.open(Request(base + path + "/" + action, data=data, headers=headers), timeout=5) as reply:
            assert reply.status == expected
            return reply.read().decode()
    except HTTPError as error:
        assert error.code == expected
        return ""


def verify_candidate_comment_moderation(state):
    for fixture in state["comment_moderation"]:
        group, issue = fixture["group"], fixture["issue"]
        path = f"/projects/{group['id']}/issues/{issue}"
        page = request(path, headers=candidate_authorization())
        assert fixture["event"] in page and 'data-issue-status="unresolved"' in page
        for label, item in fixture["samples"].items():
            prefix = f"{path}/comments/{item['id']}"
            row = re.search(r'data-issue-comment-id="' + str(item["id"]) + r'"[^>]*>(.*?)</article>', page, re.S)
            assert row and item["data"]["text"] in html.unescape(row.group(1))
            can_change = label.startswith("operator") or fixture["scope"] == "manager"
            assert (f'action="{prefix}/edit"' in row.group(1)) == can_change, "Comment edit control did not match its permissions"
            assert (f'action="{prefix}/delete"' in row.group(1)) == can_change
        if fixture["scope"] == "member":
            other = fixture["samples"]["other-edit"]
            prefix = f"{path}/comments/{other['id']}"
            submit_comment_moderation(prefix, "edit", b"text=Rejected", 403)
            submit_comment_moderation(prefix, "delete", b"", 403)
        target = fixture["permitted"]
        edited = fixture["samples"][target + "-edit"]
        removed = fixture["samples"][target + "-delete"]
        wrong = f"/projects/{state['projects']['control']}/issues/{issue}/comments/{edited['id']}"
        submit_comment_moderation(wrong, "edit", b"text=Rejected", 404)
        submit_comment_moderation(wrong, "delete", b"", 404)
        text = "GoodSentry edited the authorized note.\nPreserve <review> & history."
        target_path = f"{path}/comments/{edited['id']}"
        submit_comment_moderation(target_path, "edit", b"text=", 400)
        page = submit_comment_moderation(target_path, "edit", urlencode({"text": text}).encode())
        expected = {**edited, "data": {"text": text}}
        expect_issue_comment(page, expected)
        page = submit_comment_moderation(f"{path}/comments/{removed['id']}", "delete", b"")
        assert f'data-issue-comment-id="{removed["id"]}"' not in page and fixture["event"] in page
        submit_comment_moderation(f"{path}/comments/{removed['id']}", "delete", b"", 404)
        fixture["samples"][target + "-edit"] = expected
        del fixture["samples"][target + "-delete"]
    print("GoodSentry applied author and manager moderation and denied unauthorized comment changes.")


def verify_comment_moderation_on_return(state):
    for fixture in state["comment_moderation"]:
        scoped = {**state, "org": fixture["org"]}
        actual = reference_issue_comments(scoped, fixture["issue"])
        expected = {str(item["id"]): item for item in fixture["samples"].values()}
        assert {str(item["id"]): item for item in actual} == expected
        assert grouping_reference_event(scoped, fixture["group"], fixture["event"]) == fixture["issue"]
    print("GlitchTip read the preserved comment metadata, edits, and deletions after replacement.")


def reference_resolve_next(state, fixture, version):
    result = json.loads(request(issue_detail_path(state, fixture["issue"]), method="PUT", payload={
        "status": "resolvedInNextRelease",
    }))
    assert result["status"] == "resolved"
    assert result["statusDetails"].get("inRelease") == version


def seed_next_release_resolution(state):
    org = state["org"]
    fixtures = {}
    for label in ("known", "empty"):
        slug = "next-release-" + label
        project = json.loads(request(f"/api/0/teams/{org}/backend/projects/", 201, payload={
            "name": slug, "slug": slug, "platform": "go",
        }))
        keys = json.loads(request(f"/api/0/projects/{org}/{slug}/keys/"))
        fixture = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"], "events": []}
        fixture["events"].append(send_exception(fixture, release=None))
        fixture["issue"] = grouping_reference_event(state, fixture, fixture["events"][0])
        actor = update_reference_assignment(state, fixture["issue"], "team:backend")["assignedTo"]
        fixture["team"] = actor["id"]
        fixtures[label] = fixture

    known = fixtures["known"]
    oldest, latest = "next-reference@9", "next-reference@1"
    for version in (oldest, latest):
        request(manual_release_endpoint(state, known), 201, payload={"version": version})
    reference_resolve_next(state, known, latest)
    for supplied in (latest, None, "next-reference@2"):
        event = send_exception(known, release=supplied)
        known["events"].append(event)
        assert grouping_reference_event(state, known, event) == known["issue"]
        expected = "unresolved" if supplied == "next-reference@2" else "resolved"
        assert reference_status(state, known["issue"])["status"] == expected
    known["reference"] = "next-reference@2"
    reference_resolve_next(state, known, known["reference"])

    empty = fixtures["empty"]
    assert project_release_versions(state, empty["slug"]) == {}
    reference_resolve_next(state, empty, None)
    event = send_exception(empty, release=None)
    empty["events"].append(event)
    assert grouping_reference_event(state, empty, event) == empty["issue"]
    assert reference_status(state, empty["issue"])["status"] == "unresolved"
    reference_resolve_next(state, empty, None)
    state["next_resolution"] = fixtures
    print("GlitchTip chose the latest registered release, and used ordinary resolution when there were none.")


def candidate_next_release_page(fixture, status, version):
    path = candidate_status_page(fixture, status, len(fixture["events"]))
    page = html.unescape(request(path, headers=candidate_authorization()))
    assert f'action="{path}/resolve-in-next-release"' in page, "GoodSentry did not offer next-release resolution"
    assert f'data-assigned-team-id="{fixture["team"]}"' in page
    if version is None:
        assert "data-resolved-release=" not in page
    else:
        assert f'data-resolved-release="{version}"' in page
    assert all(event in page for event in fixture["events"])
    return path


def candidate_resolve_next(path):
    form = Request(base + path + "/resolve-in-next-release", data=b"", headers=candidate_authorization())
    with http.open(form, timeout=5) as reply:
        assert reply.status == 200


def verify_candidate_next_resolution(state):
    fixtures = state["next_resolution"]
    known, empty = fixtures["known"], fixtures["empty"]
    path = candidate_next_release_page(known, "resolved", known["reference"])
    latest = "next-goodsentry@0"
    register_candidate_release(known, latest, "refs/tags/next-goodsentry-0")
    candidate_resolve_next(path)
    candidate_next_release_page(known, "resolved", latest)
    for supplied in (latest, None, "next-goodsentry@3"):
        known["events"].append(send_exception(known, release=supplied))
        if supplied == "next-goodsentry@3":
            candidate_next_release_page(known, "unresolved", None)
        else:
            candidate_next_release_page(known, "resolved", latest)
    candidate_resolve_next(path)
    known["candidate"] = "next-goodsentry@3"
    candidate_next_release_page(known, "resolved", known["candidate"])

    empty_path = candidate_next_release_page(empty, "resolved", None)
    set_candidate_status(empty_path, "unresolved")
    candidate_resolve_next(empty_path)
    candidate_next_release_page(empty, "resolved", None)
    empty["events"].append(send_exception(empty, release=None))
    candidate_next_release_page(empty, "unresolved", None)
    candidate_resolve_next(empty_path)
    candidate_next_release_page(empty, "resolved", None)
    print("GoodSentry resolved automatically for both populated and empty release catalogs.")


def verify_next_resolution_on_return(state):
    for label, fixture in state["next_resolution"].items():
        details = reference_status(state, fixture["issue"])
        assert details["status"] == "resolved"
        assert details["statusDetails"].get("inRelease") == fixture.get("candidate")
        assert details["assignedTo"]["id"] == fixture["team"]
        for event in fixture["events"]:
            assert grouping_reference_event(state, fixture, event) == fixture["issue"]
        next_event = send_exception(fixture, release="next-after-switch@" + label)
        assert grouping_reference_event(state, fixture, next_event) == fixture["issue"]
        assert reference_status(state, fixture["issue"])["status"] == "unresolved"
    print("GlitchTip read both automatic resolutions and reopened the original issues after the next SDK release.")


def seed_person_assignment(state):
    account = state["session_fixture"]["account"]
    foreign_id = account["user_id"]
    fixtures = []
    for sample in state["comment_moderation"]:
        scoped = {**state, "org": sample["org"]}
        issue = sample["issue"]
        operator = sample["samples"]["operator-edit"]["user"]
        other = sample["samples"]["other-edit"]["user"]
        initial = other["email"] if sample["scope"] == "member" else "team:moderation"
        result = update_reference_assignment(scoped, issue, initial)
        assert result["status"] == "unresolved"
        assert result["assignedTo"]["type"] == ("user" if sample["scope"] == "member" else "team")
        if sample["scope"] == "member":
            assert result["assignedTo"]["id"] == other["id"]
        update_reference_assignment(scoped, issue, "user:" + foreign_id, 404)
        chosen = operator if sample["scope"] == "member" else other
        fixtures.append({
            "org": sample["org"], "project": sample["group"]["id"], "issue": issue,
            "event": sample["event"], "initial": result["assignedTo"], "chosen": chosen,
            "people": [operator, other], "foreign_email": account["credentials"]["email"], "foreign_id": foreign_id,
        })
    state["person_assignments"] = fixtures
    print("GlitchTip assigned a current member and rejected a person outside the organization.")


def update_candidate_person(path, user_id, expected=200):
    data = urlencode({"person_id": user_id}).encode()
    headers = candidate_authorization()
    try:
        with http.open(Request(base + path + "/assignment/person", data=data, headers=headers), timeout=5) as reply:
            assert reply.status == expected
            return html.unescape(reply.read().decode())
    except HTTPError as error:
        assert error.code == expected
        return ""


def verify_candidate_person_assignment(state):
    for fixture in state["person_assignments"]:
        path = f"/projects/{fixture['project']}/issues/{fixture['issue']}"
        page = html.unescape(request(path, headers=candidate_authorization()))
        assert 'id="assigned-person"' in page, "GoodSentry did not offer organization members as assignees"
        initial = fixture["initial"]
        key = "person" if initial["type"] == "user" else "team"
        assert f'data-assigned-{key}-id="{initial["id"]}"' in page
        options = re.search(r'<select id="assigned-person"[^>]*>(.*?)</select>', page, re.S).group(1)
        for person in fixture["people"]:
            assert f'value="{person["id"]}"' in options and person["email"] in options
        assert f'value="{fixture["foreign_id"]}"' not in options and fixture["foreign_email"] not in options
        update_candidate_person(path, fixture["foreign_id"], 404)
        update_candidate_person(path, "", 400)
        assert f'data-assigned-{key}-id="{initial["id"]}"' in request(path, headers=candidate_authorization())

        chosen = fixture["chosen"]
        page = update_candidate_person(path, chosen["id"])
        assert f'data-assigned-person-id="{chosen["id"]}"' in page and 'data-assigned-team-id="0"' in page
        assert fixture["event"] in page and 'data-issue-status="unresolved"' in page
        if key == "team":
            submit_comment_moderation(path, "assignment", b"team_id=unassigned")
            page = request(path, headers=candidate_authorization())
            assert 'data-assigned-person-id="0"' in page and 'data-assigned-team-id="0"' in page
            update_candidate_person(path, chosen["id"])
    print("GoodSentry assigned existing people, retained issue events, and denied a foreign account.")


def verify_person_assignment_on_return(state):
    for fixture in state["person_assignments"]:
        scoped = {**state, "org": fixture["org"]}
        result = reference_status(scoped, fixture["issue"])
        assert result["status"] == "unresolved" and result["assignedTo"]["type"] == "user"
        assert result["assignedTo"]["id"] == fixture["chosen"]["id"]
        assert result["assignedTo"]["email"] == fixture["chosen"]["email"]
        group = next(sample["group"] for sample in state["comment_moderation"] if sample["org"] == fixture["org"])
        assert grouping_reference_event(scoped, group, fixture["event"]) == fixture["issue"]
    print("GlitchTip read the same user IDs assigned by GoodSentry on the original issues.")


def expect_reference_status_filter(state, group, status, environment, expected):
    filters = {"project": group["id"], "query": "is:" + status}
    if environment:
        filters["environment"] = environment
    path = f"/api/0/organizations/{state['org']}/issues/?" + urlencode(filters)
    headers = {"Authorization": "Bearer " + state["token"]}
    document = json.loads(request(path, headers=headers))
    assert {str(issue["id"]): int(issue["count"]) for issue in document} == expected


def seed_issue_status_filter(state):
    group = state["environment_filter"]
    reference_status(state, group["ordinary"], "resolved")
    reference_status(state, group["different"], "ignored")
    expect_reference_status_filter(state, group, "resolved", "filter-preprod", {group["ordinary"]: 2})
    expect_reference_status_filter(state, group, "ignored", "filter-production", {group["different"]: 1})
    expect_reference_status_filter(state, group, "ignored", "filter-preprod", {})
    expect_reference_status_filter(state, group, "unresolved", "", {})
    print("GlitchTip intersected issue state with environment and kept the issue's total occurrence count.")


def expect_candidate_status_filter(state, status, environment, expected):
    group = state["environment_filter"]
    prefix = f"/projects/{group['id']}"
    query = urlencode({"status": status, "environment": environment})
    page = html.unescape(request(prefix + "?" + query, headers=candidate_authorization()))
    assert 'id="issue-status-filter"' in page, "GoodSentry did not offer issue status filtering"
    assert f'value="{status}" selected' in page
    if environment:
        assert f'value="{environment}" selected' in page
    rows = re.findall(
        r'<a class="table-link" href="' + re.escape(prefix) + r'/issues/([0-9]+)">.*?</td>\s*<td>([0-9]+)</td>',
        page, re.S,
    )
    assert {issue_id: int(count) for issue_id, count in rows} == expected
    if not rows:
        assert "No issues match these filters" in page


def verify_candidate_status_filters_before_event(state):
    group = state["environment_filter"]
    expect_candidate_status_filter(state, "resolved", "filter-preprod", {group["ordinary"]: 2})
    expect_candidate_status_filter(state, "ignored", "filter-production", {group["different"]: 1})
    expect_candidate_status_filter(state, "ignored", "filter-preprod", {})
    expect_candidate_status_filter(state, "unresolved", "", {})


def verify_candidate_status_filters_after_event(state):
    group = state["environment_filter"]
    expect_candidate_status_filter(state, "resolved", "filter-preprod", {})
    expect_candidate_status_filter(state, "unresolved", "filter-preprod", {group["ordinary"]: 3})
    expect_candidate_status_filter(state, "ignored", "filter-production", {group["different"]: 1})
    print("GoodSentry moved the reopened issue into the unresolved filter with its original issue ID and all occurrences.")


def verify_status_filters_on_return(state):
    group = state["environment_filter"]
    expect_reference_status_filter(state, group, "resolved", "filter-preprod", {})
    expect_reference_status_filter(state, group, "unresolved", "filter-preprod", {group["ordinary"]: 3})
    expect_reference_status_filter(state, group, "ignored", "filter-production", {group["different"]: 1})
    print("GlitchTip retained status and environment filtering over GoodSentry's new occurrence.")


def verify_issue_order(state, candidate=False, recurred=False):
    group = state["environment_filter"]
    primary = (group["ordinary"], 3 if recurred else 2)
    secondary = (group["different"], 1)
    primary_first = [primary, secondary]
    secondary_first = [secondary, primary]
    by_sort = {
        "-last_seen": primary_first if recurred else secondary_first,
        "first_seen": primary_first,
        "-count": primary_first,
        "count": secondary_first,
        "-priority": primary_first,
        "priority": secondary_first,
    }
    prefix = f"/projects/{group['id']}"
    for sort, expected in by_sort.items():
        if candidate:
            query = urlencode({"sort": sort, "environment": "filter-production"})
            page = html.unescape(request(prefix + "?" + query, headers=candidate_authorization()))
            assert 'id="issue-sort"' in page, "GoodSentry did not offer issue ordering"
            assert f'value="{sort}" selected' in page
            assert 'value="filter-production" selected' in page
            rows = re.findall(
                r'<a class="table-link" href="' + re.escape(prefix) + r'/issues/([0-9]+)">.*?</td>\s*<td>([0-9]+)</td>',
                page, re.S,
            )
            actual = [(issue_id, int(count)) for issue_id, count in rows]
        else:
            query = urlencode({"project": group["id"], "sort": sort, "environment": "filter-production"})
            headers = {"Authorization": "Bearer " + state["token"]}
            path = f"/api/0/organizations/{state['org']}/issues/?" + query
            actual = [(str(issue["id"]), int(issue["count"])) for issue in json.loads(request(path, headers=headers))]
        assert actual == expected, (sort, actual, expected)
    if candidate:
        request(prefix + "?sort=unsupported", 400, headers=candidate_authorization())
    service = "GoodSentry" if candidate else "GlitchTip"
    phase = "after recurrence" if recurred else "before recurrence"
    print(f"{service} verified all six issue orders {phase}, with the same IDs and totals.")


def search_reference_issues(state, project_id, query, environment=""):
    filters = {"project": project_id, "query": query}
    if environment:
        filters["environment"] = environment
    params = urlencode(filters)
    headers = {"Authorization": "Bearer " + state["token"]}
    path = f"/api/0/organizations/{state['org']}/issues/?{params}"
    return {str(row["id"]): int(row["count"]) for row in json.loads(request(path, headers=headers))}


def search_candidate_issues(project_id, query, **filters):
    prefix = f"/projects/{project_id}"
    params = urlencode({"query": query, **filters})
    page = html.unescape(request(prefix + "?" + params, headers=candidate_authorization()))
    assert 'id="issue-search"' in page, "GoodSentry did not offer issue text search"
    assert f'value="{query}"' in page
    rows = re.findall(
        r'<a class="table-link" href="' + re.escape(prefix) + r'/issues/([0-9]+)">.*?</td>\s*<td>([0-9]+)</td>',
        page, re.S,
    )
    if not rows:
        assert "No issues match these filters" in page
    return {issue_id: int(count) for issue_id, count in rows}


def verify_reference_issue_search(state):
    group = state["environment_filter"]
    expected = {group["different"]: 1}
    for query in ("distinct synthetic", "distin*"):
        assert search_reference_issues(state, group["id"], "is:ignored " + query, "filter-production") == expected
    assert search_reference_issues(state, group["id"], "distin") == {}
    assert search_reference_issues(state, group["id"], "is:resolved distinct") == {}
    assert search_reference_issues(state, state["projects"]["control"], "distinct") == {}
    print("GlitchTip found title words and wildcards within project, status, and environment.")


def verify_candidate_issue_search(state):
    group = state["environment_filter"]
    expected = {group["different"]: 1}
    for query in ("distinct synthetic", "distin*"):
        assert search_candidate_issues(group["id"], query, status="ignored", environment="filter-production",
                                       sort="-count") == expected
    assert search_candidate_issues(group["id"], "distin") == {}
    assert search_candidate_issues(group["id"], "distinct", status="resolved") == {}
    assert search_candidate_issues(state["projects"]["control"], "distinct") == {}
    event_id = send_exception(group, "search-only", variant="search")
    issue_id = next(issue_id for issue_id, events in grouping_candidate_issues(group).items() if event_id in events)
    expected = {issue_id: 1}
    assert search_candidate_issues(group["id"], "blackcurrant checksum", environment="search-only") == expected
    assert search_candidate_issues(group["id"], "blackc*") == expected
    assert search_candidate_issues(state["projects"]["control"], "blackcurrant") == {}
    state["search_occurrence"] = {"event_id": event_id, "issue_id": issue_id}
    print("GoodSentry searched reference issues and its own SDK exception within the chosen project.")


def verify_issue_search_on_return(state):
    group = state["environment_filter"]
    occurrence = state["search_occurrence"]
    assert grouping_reference_event(state, group, occurrence["event_id"]) == occurrence["issue_id"]
    expected = {occurrence["issue_id"]: 1}
    assert search_reference_issues(state, group["id"], "blackcurrant checksum", "search-only") == expected
    assert search_reference_issues(state, group["id"], "blackc*") == expected
    assert search_reference_issues(state, state["projects"]["control"], "blackcurrant") == {}
    print("GlitchTip found the exception indexed by GoodSentry through word and wildcard searches.")


def issue_tags_path(state, issue_id, organization=None, key=""):
    organization = state["org"] if organization is None else organization
    path = f"/api/0/organizations/{organization}/issues/{issue_id}/tags/"
    return path + ("?" + urlencode({"key": key}) if key else "")


def issue_tag_document(client, path, headers):
    tags = client.document(path, headers=headers)
    for tag in tags:
        assert set(tag) == {"key", "name", "topValues", "uniqueValues", "totalValues"}
        assert tag["name"] == tag["key"]
        values = tag["topValues"]
        assert tag["uniqueValues"] == len(values)
        assert tag["totalValues"] == sum(value["count"] for value in values)
        assert [value["count"] for value in values] == sorted((value["count"] for value in values), reverse=True)
        for value in values:
            assert set(value) == {"key", "name", "value", "count"}
            assert value["key"] == tag["key"] and value["name"] == value["value"]
        tag["topValues"] = sorted(values, key=lambda value: (-value["count"], value["value"]))
    return {tag["key"]: tag for tag in tags}


def verify_issue_tag_api(state, *, candidate=False, recurred=False):
    fixture = state["issue_tag_api"]
    issue_id = state["environment_filter"]["ordinary"]
    path = issue_tags_path(state, issue_id)
    client = session_check.Browser(base)
    auth = release_bearer(state["token"])
    full = issue_tag_document(client, path, auth)
    environment = full["environment"]
    expected = {"filter-preprod": 1, "filter-production": 1}
    if recurred:
        expected["filter-candidate"] = 1
    assert {value["value"]: value["count"] for value in environment["topValues"]} == expected
    key_path = issue_tags_path(state, issue_id, state["release_api"]["org_id"], "environment")
    for scope in ("writer", "admin"):
        assert issue_tag_document(client, key_path, release_bearer(fixture[scope])) == {"environment": environment}
    assert issue_tag_document(client, path + "?key=", auth) == full
    assert issue_tag_document(client, issue_tags_path(state, issue_id, key="unknown-key"), auth) == {}
    if not recurred:
        for headers, status in (
            ({}, 401 if candidate else (401, 403)),
            (release_bearer(state["release_api"]["revoked"]), 401 if candidate else (401, 403)),
            (release_bearer(state["release_api"]["insufficient"]), 403),
            (release_bearer(fixture["outsider"]), 404),
        ):
            client.request(path, status, headers=headers)
        client.request(issue_tags_path(state, issue_id, state["lookup_control_org"]), 404, headers=auth)
        if candidate:
            client.request(path + "?key=%00", 400, headers=auth)
            client.request(path + "?key=%00", 401, headers=release_bearer(state["release_api"]["revoked"]))
    snapshot = "new_snapshot" if recurred else "original_snapshot"
    if candidate == recurred:
        fixture[snapshot] = full
    else:
        assert full == fixture[snapshot]
    service = "GoodSentry" if candidate else "GlitchTip"
    phase = "after recurrence and retry" if recurred else "for reference occurrences"
    print(f"{service} verified exact issue tag counts and values {phase}.")


def seed_issue_tag_api(state):
    tokens = {}
    for name, scope in (("writer", "event:write"), ("admin", "event:admin")):
        token = json.loads(request("/api/0/api-tokens/", 201, payload={
            "scopes": [scope], "label": f"issue tag {name} scope verifier",
        }))
        tokens[name] = token["token"]
    outsider = session_check.Browser(base)
    outsider.request(session_check.SESSION_API, 401)
    outsider.request(session_check.ACCOUNT_API + "/login", method="POST",
                     payload=state["session_fixture"]["account"]["credentials"])
    other = outsider.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["event:read"], "label": "separate organization issue verifier",
    })
    state["issue_tag_api"] = {**tokens, "outsider": other["token"]}
    verify_issue_tag_api(state)


def verify_portal_issue_tags(state, recurred=False):
    group = state["environment_filter"]
    issue_id = group["ordinary"]
    project = f"/projects/{group['id']}"
    headers = candidate_authorization()
    body = request(project + f"/issues/{issue_id}", headers=headers)
    panel = re.search(r'<section[^>]+aria-labelledby="issue-tags-heading"[^>]*>(.*?)</section>', body, re.S)
    assert panel, "GoodSentry issue detail did not offer tag counts"
    source = state["issue_tag_api"]["new_snapshot" if recurred else "original_snapshot"]
    for key, expected in source.items():
        table = re.search(r"<h3>" + re.escape(html.escape(key)) + r"</h3>.*?<tbody>(.*?)</tbody>", panel[1], re.S)
        assert table, f"Issue detail omitted tag {key}"
        rows = re.findall(r"<tr>\s*<th[^>]*>(.*?)</th>\s*<td>([0-9]+)</td>\s*<td>([0-9]+)%</td>", table[1], re.S)
        expected_rows = {item["value"]: item["count"] for item in expected["topValues"]}
        actual_rows = {html.unescape(re.sub(r"<[^>]+>", "", text)).strip(): int(count) for text, count, _ in rows}
        assert actual_rows == expected_rows
        for _, count, percent in rows:
            assert int(percent) == (200 * int(count) + expected["totalValues"]) // (2 * expected["totalValues"])
    target = "filter-candidate" if recurred else "filter-preprod"
    href = project + "?" + urlencode({"environment": target})
    assert f'href="{href}"' in panel[1]
    filtered = request(href, headers=headers)
    assert f'value="{target}" selected' in filtered
    assert f'{project}/issues/{issue_id}"' in filtered
    assert f'{project}/issues/{group["different"]}"' not in filtered
    print(f"GoodSentry displayed reference tag counts and linked the {target} environment in the same project.")


def verify_reference_tag_filters(state, recurred=False):
    group = state["environment_filter"]
    issue_id = group["different"]
    query = 'is:ignored "parity_feature":"indexed & blue" distinct'
    assert search_reference_issues(state, group["id"], query, "filter-production") == {issue_id: 1}
    assert search_reference_issues(state, state["projects"]["control"], query) == {}
    assert search_reference_issues(state, group["id"], 'release:"filter-secondary@1"') == {issue_id: 1}
    if recurred:
        query = 'release:"goodsentry-reference-fixture@1"'
        assert search_reference_issues(state, group["id"], query, "filter-candidate") == {group["ordinary"]: 3}
    print("GlitchTip filtered exact release and custom tag values while preserving issue totals.")


def verify_candidate_tag_filters(state, recurred=False):
    group = state["environment_filter"]
    project = f"/projects/{group['id']}"
    issue_id = group["different"]
    detail = html.unescape(request(project + f"/issues/{issue_id}", headers=candidate_authorization()))
    tag = {"tag_key": "parity_feature", "tag_value": "indexed & blue"}
    tag_link = project + "?" + urlencode(tag)
    assert f'href="{tag_link}"' in detail, "GoodSentry did not link the existing custom tag value"
    primary_filters = {
        "status": "ignored", "environment": "filter-production", "sort": "-count", "query": "distinct",
    }
    query = urlencode({**tag, **primary_filters})
    filtered = html.unescape(request(project + "?" + query, headers=candidate_authorization()))
    assert f'{project}/issues/{issue_id}"' in filtered
    assert f'{project}/issues/{group["ordinary"]}"' not in filtered
    assert 'name="tag_key" value="parity_feature"' in filtered
    assert 'name="tag_value" value="indexed & blue"' in filtered
    clear = re.search(r'href="([^"]+)">Clear tag</a>', filtered)
    assert clear and urlsplit(clear[1]).path == project
    assert parse_qs(urlsplit(clear[1]).query) == {key: [val] for key, val in primary_filters.items()}
    no_matches = [
        (project, {**tag, "tag_value": "indexed"}),
        (project, {**tag, "status": "resolved"}),
        (f"/projects/{state['projects']['control']}", tag),
    ]
    for prefix, params in no_matches:
        page = request(prefix + "?" + urlencode(params), headers=candidate_authorization())
        assert "No issues match these filters" in page
    release = {"tag_key": "release", "tag_value": "filter-secondary@1"}
    assert f'href="{project}?' + urlencode(release) + '"' in detail
    assert search_candidate_issues(group["id"], "distinct", **release) == {issue_id: 1}
    if recurred:
        release["tag_value"] = "goodsentry-reference-fixture@1"
        assert search_candidate_issues(group["id"], "synthetic", environment="filter-candidate", **release) == {group["ordinary"]: 3}
    print("GoodSentry opened exact custom and release tags in the project and preserved other filters on clear.")


custom_sdk_tags = {
    "parity_feature": "sdk capture",
    "authToken": "sample-sensitive-value",
    "safe_token": "safe-value",
    "author": "sample-writer",
    "label": "sample@example.test",
    "unicode_label": "é@exemple.test",
    "tenant_code": "local-fictitious-code",
    "billing_marker": "4111 1111 1111 1111",
    "pem_marker": "-----BEGIN PRIVATE KEY-----\nfixture-only-text\n-----END PRIVATE KEY-----",
}


def save_reference_admin_fields(path, form, fields):
    fields["_save"] = "Save"
    payload = urlencode(fields, doseq=True).encode()
    with http.open(Request(base + path, data=payload, headers={"Referer": base + path}), timeout=5) as reply:
        assert reply.status == 200
        if urlsplit(reply.geturl()).path == path:
            errors = re.findall(r'<ul class="errorlist[^"]*"[^>]*>(.*?)</ul>', reply.read().decode(), re.S)
            messages = [html.unescape(re.sub(r"<[^>]+>", " ", error)).strip() for error in errors]
            raise AssertionError("Reference admin did not save fixture settings: " + " ".join(messages))
    return AdminForm(request(path), form).fields


def configure_reference_project(project_id, changes, *, disable_ip_scrub=False):
    path = f"/admin/projects/project/{project_id}/change/"
    fields = AdminForm(request(path), "project_form").fields
    assert set(changes).issubset(fields)
    assert "first_event_0" in fields and "first_event_1" in fields
    if not fields["first_event_0"] and not fields["first_event_1"]:
        # The reference admin requires this split date/time even on a new project.
        fields.update(first_event_0="2026-11-30", first_event_1="00:00:00")
    fields.update(changes)
    if disable_ip_scrub:
        assert fields.pop("scrub_ip_addresses") == "on"
    return save_reference_admin_fields(path, "project_form", fields)


def configure_reference_tag_policy(project_id, policy):
    saved = configure_reference_project(project_id, {"scrub_config": json.dumps(policy)})
    assert json.loads(saved["scrub_config"]) == policy

def check_reference_sdk_event_tags(state, fixture, event_id, count):
    issue_id = grouping_reference_event(state, fixture, event_id)
    path = f"/api/0/projects/{state['org']}/{fixture['slug']}/events/{event_id}/"
    headers = release_bearer(state["token"])
    event = json.loads(request(path, headers=headers))
    if fixture["slug"] == "tag-override":
        entries = {entry["type"]: entry["data"] for entry in event["entries"]}
        assert entries["exception"]["values"][-1]["type"] == "[Hidden]"
        assert "[Hidden]" in event["title"]
    observed = {tag["key"]: tag["value"] for tag in event["tags"]}
    client = session_check.Browser(base)
    summary = issue_tag_document(client, issue_tags_path(state, issue_id), headers)
    for key, expected in fixture["tags"].items():
        assert observed.get(key) == expected, (fixture["slug"], key, observed.get(key), expected)
        assert [(value["value"], value["count"]) for value in summary[key]["topValues"]] == [(expected, count)]
    return issue_id


def verify_network_ip(state, phase):
    if phase == "reference":
        state["network_ip"] = []
        for org_mode in ("on", "off"):
            org = json.loads(request("/api/0/organizations/", 201, payload={"name": "Network IP " + org_mode}))["slug"]
            if org_mode == "off":
                org_id = json.loads(request(f"/api/0/organizations/{org}/"))["id"]
                path = f"/admin/organizations_ext/organization/{org_id}/change/"
                fields = AdminForm(request(path), "organization_form").fields
                assert fields.pop("scrub_ip_addresses") == "on"
                assert "scrub_ip_addresses" not in save_reference_admin_fields(path, "organization_form", fields)
            team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "network"}))["slug"]
            for project_mode in ("on", "off"):
                slug = f"network-{org_mode}-{project_mode}"
                fixture = ingest_fixture_project(org, team, slug)
                if project_mode == "off":
                    saved = configure_reference_project(fixture["id"], {}, disable_ip_scrub=True)
                    assert "scrub_ip_addresses" not in saved
                state["network_ip"].append({**fixture, "events": []})

    for fixture in state["network_ip"]:
        slug = fixture["slug"]
        root = f"/api/0/projects/{fixture['org']}/{slug}/"
        if phase != "return":
            for transport in ("envelope", "store", "security"):
                for version, address in (("v4", "93.184.216.34"), ("v6", "2606:2800:220:1:248:1893:25c8:1946")):
                    user = {"id": "sample", "ip_address": "192.0.2.42"} if version == "v4" and transport != "security" else None
                    marker = f"network-{phase}-{transport}-{version}"
                    event_id, status, _, _ = send_ingest(fixture, transport, marker, client_ip=address, user=user)
                    if transport == "security":
                        assert status == 201
                        if phase == "reference":
                            event_id = read_glitchtip_csp({**state, "org": fixture["org"]}, marker, slug)
                        else:
                            event_id = read_wire_capture_candidate(fixture, transport, event_id, marker)
                    else:
                        assert status == 200
                    fixture["events"].append((event_id, transport, version))
        for event_id, transport, version in fixture["events"]:
            event = read_project_event_by_path(root, event_id, release_bearer(state["token"]))
            exported = issue_event_export({**state, "org": fixture["org"]}, event)
            user = event.get("user") or {}
            ip = user.get("ip_address")
            print("Network IP", phase, slug, transport, version, ip, event_id, flush=True)
            assert ip == (exported.get("user") or {}).get("ip_address")
            if slug == "network-off-off":
                expected = "93.184.216.34" if version == "v4" else "2606:2800:220:1:248:1893:25c8:1946"
            else:
                expected = "93.184.216.0" if version == "v4" else "2606:2800:220:1::"
            if version == "v4" and transport != "security":
                assert user["id"] == "sample"
            assert ip == expected, (phase, slug, transport, version, ip, expected)


def verify_event_data_policy(state, phase):
    client = session_check.Browser(base)
    headers = release_bearer(state["token"])
    for fixture in state["sdk_tag_roundtrip"]:
        slug = fixture["slug"]
        extra = {"nested": {"authToken": "synthetic", "tenant_code": "orchard", "safe_token": "allowed"},
                 "items": [False, 17, {"owner": "pear@example.test"}]}
        user = {"id": "case-42", "username": "orchard", "email": "operator@example.test",
                "ip_address": "192.0.2.42", "geo": {"city": "Example", "country_code": "MX"},
                "data": {"authToken": "synthetic", "safe_token": "allowed", "tenant_code": "pear"}}
        request_data = {
            "method": "POST", "url": "https://app.example.test/checkout",
            "env": {"SERVER_NAME": "test-server", "REGION": "west"},
            "headers": {"Content-Type": "application/json", "Authorization": "fixture-value"},
            "query_string": "topic=red+apple&category=orchard&topic=pear",
            "data": {"owner": "pear@example.test", "units": 2, "tenant_code": "orchard", "authToken": "synthetic"},
        }
        expected_request = {**request_data,
            "headers": [["Authorization", "fixture-value"], ["Content-Type", "application/json"]],
            "query_string": [["category", "orchard"], ["topic", "pear"], ["topic", "red apple"]],
            "data": dict(request_data["data"])}
        expected_user = json.loads(json.dumps(user))
        expected = json.loads(json.dumps(extra))
        if slug == "tag-default":
            expected_request["headers"][0][1] = "[Filtered]"
            expected_request["data"].update(owner="[Filtered]", authToken="[Filtered]")
            expected_user["email"] = "[Filtered]"
            expected_user["data"]["authToken"] = "[Filtered]"
            expected["nested"]["authToken"] = "[Filtered]"
            expected["items"][2]["owner"] = "[Filtered]"
        elif slug == "tag-override":
            expected_request["data"]["tenant_code"] = "[Hidden]"
            expected_user["data"]["tenant_code"] = "[Hidden]"
            expected["nested"]["tenant_code"] = "[Hidden]"
        records = fixture.setdefault("extra_records", [])
        if phase != "return":
            for transport in ("envelope", "store"):
                marker = f"extra-{phase}-{transport}"
                event_id, status, _, _ = send_ingest(fixture, transport, marker, extra=extra, user=user, request_data=request_data)
                assert status == 200, (slug, transport, status)
                records.append(event_id)
        root = f"/api/0/projects/{state['org']}/{slug}/"
        counts = {}
        for event_id in records:
            event = read_project_event_by_path(root, event_id, headers)
            issue = str(event["groupID"])
            counts[issue] = counts.get(issue, 0) + 1
            assert event.get("context") == expected, (phase, slug, event_id, "context", event.get("context"))
            exported = issue_event_export(state, event)
            assert exported.get("extra") == expected, (phase, slug, event_id, "extra", exported.get("extra"))
            assert event.get("user") == expected_user, (phase, slug, event_id, "detail user", event.get("user"))
            assert exported.get("user") == expected_user, (phase, slug, event_id, "export user", exported.get("user"))
            tags = {item["key"]: item["value"] for item in event["tags"]}
            for key in ("id", "username", "email"):
                assert tags.get("user." + key) == expected_user[key], (phase, slug, key, tags.get("user." + key))
            assert exported.get("request") == expected_request, (phase, slug, "export request", exported.get("request"))
            entries = [entry["data"] for entry in event["entries"] if entry["type"] == "request"]
            assert len(entries) == 1, (phase, slug, "request entries", len(entries))
            for key, value in expected_request.items():
                assert entries[0]["query" if key == "query_string" else key] == value, (key, entries[0])
            assert entries[0]["inferredContentType"] == "application/json"
        for issue, count in counts.items():
            summary = issue_tag_document(client, issue_tags_path(state, issue), headers)
            for key in ("id", "username", "email"):
                row = summary["user." + key]
                assert [(item["value"], item["count"]) for item in row["topValues"]] == [(expected_user[key], count)]
        for key in ("id", "username", "email"):
            query = f'user.{key}:"{expected_user[key]}"'
            actual = search_reference_issues(state, fixture["id"], query)
            assert actual == counts, (phase, slug, key, actual, counts)
        if slug == "tag-default":
            assert search_reference_issues(state, fixture["id"], 'user.email:"operator@example.test"') == {}
        print(phase, "issue user filters", slug, len(records), len(counts), flush=True)
        print(phase, "event request policy", slug, len(records), records[-1], flush=True)
        print(phase, "event user policy", slug, len(records), records[-1], flush=True)
        print(phase, "event extra policy", slug, len(records), records[-1], flush=True)


def seed_sdk_tag_roundtrip(state):
    cases = (
        ("tag-default", None, {"authToken": "[Filtered]", "label": "[Filtered]",
                               "unicode_label": "[Filtered]",
                               "billing_marker": "[Filtered]", "pem_marker": "[Filtered]"}),
        ("tag-opt-out", {"enabled": False}, {}),
        ("tag-empty-policy", {}, {}),
        ("tag-override", {"enabled": True, "scrub_defaults": False, "sensitive_keys": ["tenant_code", "type", "blocked_uri", "script_sample", "filename"],
                          "safe_keys": ["authToken"], "placeholder": "[Hidden]"},
         {"tenant_code": "[Hidden]", "billing_marker": "[Hidden]", "pem_marker": "[Hidden]"}),
    )
    state["sdk_tag_roundtrip"] = []
    for slug, policy, differences in cases:
        project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
            "name": slug, "slug": slug, "platform": "go",
        }))
        if policy is not None:
            configure_reference_tag_policy(project["id"], policy)
        keys = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
        assert keys and keys[0]["dsn"].get("public"), "Reference fixture requires an SDK key"
        fixture = {"id": project["id"], "slug": slug, "dsn": keys[0]["dsn"]["public"],
                   "security_url": keys[0]["dsn"]["security"], "tags": {**custom_sdk_tags, **differences}}
        fixture["reference_event"] = send_exception(fixture, "sdk-tags", tags=custom_sdk_tags, verify_receipt=True)
        fixture["issue"] = check_reference_sdk_event_tags(state, fixture, fixture["reference_event"], 1)
        state["sdk_tag_roundtrip"].append(fixture)
    print("GlitchTip stored custom SDK tags under the global policy and explicit project overrides.")


def verify_candidate_sdk_tag_roundtrip(state):
    client = session_check.Browser(base)
    headers = release_bearer(state["token"])
    for fixture in state["sdk_tag_roundtrip"]:
        issue_id = fixture["issue"]
        path = f"/projects/{fixture['id']}/issues/{issue_id}"
        event_id = send_exception(fixture, "sdk-tags", tags=custom_sdk_tags, verify_receipt=True)
        assert send_exception(fixture, "sdk-tags", retry=event_id, tags=custom_sdk_tags) == event_id
        issue_events = grouping_candidate_issues(fixture)
        assert event_id in issue_events[issue_id], (fixture["slug"], event_id, issue_id, issue_events)
        summary = issue_tag_document(client, issue_tags_path(state, issue_id), headers)
        event = request(path + f"/events/{event_id}", headers=candidate_authorization())
        if fixture["slug"] == "tag-override":
            assert re.search(r'<dt>Type</dt>\s*<dd>\s*\[Hidden\]\s*</dd>', event)
            assert "errors.errorString" not in event
        panel = re.search(r'<section[^>]+aria-labelledby="event-tags-heading"[^>]*>(.*?)</section>', event, re.S)
        assert panel, "GoodSentry occurrence did not show the captured SDK tags"
        for key, expected in fixture["tags"].items():
            assert [(value["value"], value["count"]) for value in summary[key]["topValues"]] == [(expected, 2)]
            assert html.escape(expected, quote=False) in panel[1]
            if expected != custom_sdk_tags[key]:
                assert html.escape(custom_sdk_tags[key], quote=False) not in panel[1]
        matches = search_candidate_issues(fixture["id"], "synthetic", tag_key="parity_feature", tag_value="sdk capture")
        assert matches == {issue_id: 2}
        fixture["candidate_event"] = event_id
    print("GoodSentry stored and indexed custom tags under the same policies and counted each retry once.")


def verify_sdk_tag_roundtrip_on_return(state):
    for fixture in state["sdk_tag_roundtrip"]:
        for origin in ("reference_event", "candidate_event"):
            assert check_reference_sdk_event_tags(state, fixture, fixture[origin], 2) == fixture["issue"]
    print("GlitchTip found both origins and the exact scrubbed tag aggregates after switching back.")


def scrubbed_sdk_reference(state, group, event_id):
    issue_id = grouping_reference_event(state, group, event_id)
    path = f"/api/0/projects/{state['org']}/{group['slug']}/events/{event_id}/"
    headers = release_bearer(state["token"])
    event = json.loads(request(path, headers=headers))
    entries = {entry["type"]: entry["data"] for entry in event["entries"]}
    assert entries["exception"]["values"][-1]["value"] == "fixture orchard diagnostic [Filtered]"
    assert "fixture orchard diagnostic [Filtered]" in event["title"]
    return issue_id


def seed_sdk_text_scrub(state):
    group = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-default")
    fixture = {"project": group["id"], "slug": group["slug"], "dsn": group["dsn"]}
    probes = ["pearpilot@example.test", "quincepilot@example.test"]
    fixture["reference_events"] = [send_exception(fixture, "text-scrub", text_probe=probe) for probe in probes]
    issues = {scrubbed_sdk_reference(state, fixture, event_id) for event_id in fixture["reference_events"]}
    assert len(issues) == 1
    fixture["issue"] = next(iter(issues))
    assert search_reference_issues(state, fixture["project"], "orchard diagnostic") == {fixture["issue"]: 2}
    for word in ("pearpilot", "quincepilot"):
        assert search_reference_issues(state, fixture["project"], word) == {}
    state["sdk_text_scrub"] = fixture
    print("GlitchTip grouped both SDK exceptions by their redacted title and omitted the raw text from search.")


def verify_candidate_sdk_text_scrub(state):
    fixture = state["sdk_text_scrub"]
    group = {"id": fixture["project"], **fixture}
    project = f"/projects/{group['id']}"
    issue = project + f"/issues/{fixture['issue']}"
    headers = candidate_authorization()
    event_id = send_exception(group, "text-scrub", text_probe="plumpilot@example.test", verify_receipt=True)
    ids = [*fixture["reference_events"], event_id]
    detail = html.unescape(request(issue, headers=headers))
    for item in ids:
        assert f"{issue}/events/{item}" in detail
        page = html.unescape(request(issue + f"/events/{item}", headers=headers))
        assert "fixture orchard diagnostic [Filtered]" in page
    assert search_candidate_issues(group["id"], "orchard diagnostic") == {fixture["issue"]: 3}
    for word in ("pearpilot", "quincepilot", "plumpilot"):
        assert word not in detail and search_candidate_issues(group["id"], word) == {}
    fixture["candidate_event"] = event_id
    print("GoodSentry kept all three SDK occurrences in one scrubbed issue and its safe title remained searchable.")


def verify_sdk_text_scrub_on_return(state):
    fixture = state["sdk_text_scrub"]
    for event_id in (*fixture["reference_events"], fixture["candidate_event"]):
        assert scrubbed_sdk_reference(state, fixture, event_id) == fixture["issue"]
    assert search_reference_issues(state, fixture["project"], "orchard diagnostic") == {fixture["issue"]: 3}
    assert search_reference_issues(state, fixture["project"], "plumpilot") == {}
    print("GlitchTip read the new exception with redacted text under the original issue ID.")


def csp_policy_expectation(fixture, marker, directive):
    email = "[Filtered]" if fixture["slug"] == "tag-default" else "fixturecsp@example.test"
    blocked = f"https://{marker}.assets.example.test/theme.css?contact={email}"
    sample = f"fixture sample {email}"
    document = f"https://app.example.test/csp/{marker}?contact={email}"
    original = "style-src 'self'"
    if fixture["slug"] == "tag-override":
        blocked = sample = "[Hidden]"
    elif fixture["slug"] == "csp-fallback-policy":
        blocked = sample = document = original = directive = "[Filtered]"
    title = f"Blocked '{directive.replace('-src', '')}' from '{urlsplit(blocked).netloc}'"
    return title, {
        "blocked_uri": blocked,
        "document_uri": document,
        "script_sample": sample,
        "original_policy": original,
        "effective_directive": directive,
        "disposition": "report",
        "status_code": 200,
    }


def read_reference_csp_policy(state, fixture, marker, directive):
    title, fields = csp_policy_expectation(fixture, marker, directive)
    org = state["org"]
    headers = release_bearer(state["token"])
    path = f"/api/0/projects/{org}/{fixture['slug']}/issues/"
    for _ in range(25):
        issues = json.loads(request(path, headers=headers))
        matching = [issue for issue in issues if issue["type"] == "csp" and issue["title"] == title]
        if matching:
            break
        time.sleep(1)
    assert len(matching) == 1, (fixture["slug"], title)
    issue_id = matching[0]["id"]
    details = json.loads(request(f"/api/0/organizations/{org}/issues/{issue_id}/events/latest/", headers=headers))
    report = next(entry["data"] for entry in details["entries"] if entry["type"] == "csp")
    assert {key: report[key] for key in fields} == fields, (fixture["slug"], marker, report)
    return details["eventID"]


def read_candidate_csp_policy(fixture, marker, directive):
    title, fields = csp_policy_expectation(fixture, marker, directive)
    project = f"/projects/{fixture['id']}"
    headers = candidate_authorization()
    page = html.unescape(request(project, headers=headers))
    issue = re.search(r'<a class="table-link" href="(' + re.escape(project) +
                      r'/issues/[0-9]+)">' + re.escape(title) + r'</a>', page)
    assert issue, (fixture["slug"], title, "CSP issue title")
    detail = request(issue[1], headers=headers)
    events = re.findall(r'href="(' + re.escape(issue[1]) + r'/events/[0-9a-f]{32})"', detail)
    assert len(events) == 1
    occurrence = html.unescape(request(events[0], headers=headers))
    assert "Content Security Policy report" in occurrence
    for key, label in {
        "blocked_uri": "Blocked URI", "document_uri": "Document URI", "script_sample": "Script sample",
        "effective_directive": "Effective directive", "disposition": "Disposition",
        "status_code": "HTTP status", "original_policy": "Policy",
    }.items():
        pattern = r"<dt>" + label + r"</dt>\s*<dd[^>]*>(.*?)</dd>"
        observed = re.search(pattern, occurrence, re.S)
        actual = re.sub(r"<[^>]+>", "", observed[1]).strip() if observed else None
        assert actual == str(fields[key]), (fixture["slug"], marker, label, actual)
    return events[0].rsplit("/", 1)[1]


def seed_csp_fallback_fixture(state):
    slug = "csp-fallback-policy"
    project = json.loads(request(f"/api/0/teams/{state['org']}/backend/projects/", 201, payload={
        "name": slug, "slug": slug, "platform": "go",
    }))
    configure_reference_tag_policy(project["id"], {"enabled": "invalid"})
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{slug}/keys/"))
    state["csp_fallback"] = {"id": project["id"], "slug": slug, "security_url": keys[0]["dsn"]["security"]}


def verify_csp_policy_roundtrip(state, phase):
    fixtures = [item for item in state["sdk_tag_roundtrip"] if item["slug"] != "tag-empty-policy"]
    before, after = ("policybefore", "style-src-elem"), ("policyafter", "script-src-elem")
    for fixture in fixtures:
        if phase == "reference":
            send_csp_report(fixture, *before)
            fixture["csp_before"] = read_reference_csp_policy(state, fixture, *before)
        elif phase == "candidate":
            assert read_candidate_csp_policy(fixture, *before) == fixture["csp_before"]
            send_csp_report(fixture, *after)
            fixture["csp_after"] = read_candidate_csp_policy(fixture, *after)
        else:
            assert read_reference_csp_policy(state, fixture, *before) == fixture["csp_before"]
            assert read_reference_csp_policy(state, fixture, *after) == fixture["csp_after"]
    if phase == "reference":
        seed_csp_fallback_fixture(state)
    elif phase == "candidate":
        fixture = state["csp_fallback"]
        send_csp_report(fixture, "fallback", "style-src-elem")
        fixture["event"] = read_candidate_csp_policy(fixture, "fallback", "style-src-elem")
    else:
        fixture = state["csp_fallback"]
        assert read_reference_csp_policy(state, fixture, "fallback", "style-src-elem") == fixture["event"]
    print(f"CSP policies preserved exact report fields, issue titles and event IDs in {phase}.")


def frame_policy_expectation(fixture, value):
    text = "[Filtered]" if fixture["slug"] == "tag-default" else value
    filename = "[Hidden]" if fixture["slug"] == "tag-override" else f"fixture/frames/{text}"
    return {"function": f"fixtureStackSymbol {text}", "filename": filename,
            "module": f"fixture/module/{text}", "lineNo": 731}


def read_reference_frame_policy(state, fixture, event_id, value):
    issue = grouping_reference_event(state, fixture, event_id)
    headers = release_bearer(state["token"])
    path = f"/api/0/projects/{state['org']}/{fixture['slug']}/events/{event_id}/"
    event = json.loads(request(path, headers=headers))
    entries = {entry["type"]: entry["data"] for entry in event["entries"]}
    frames = entries["exception"]["values"][-1]["stacktrace"]["frames"]
    observed = next(frame for frame in frames if frame.get("lineNo") == 731)
    expected = frame_policy_expectation(fixture, value)
    assert {name: observed.get(name) for name in expected} == expected, (fixture["slug"], observed)
    assert event["culprit"] == expected["module"] + " in " + expected["function"]
    return issue


def read_candidate_frame_policy(fixture, event_id, value):
    project = f"/projects/{fixture['id']}"
    path = project + f"/issues/{fixture['frame_issue']}/events/{event_id}"
    page = html.unescape(request(path, headers=candidate_authorization()))
    expected = frame_policy_expectation(fixture, value)
    assert expected["function"] in page and expected["filename"] in page and ":731" in page
    if fixture["slug"] == "tag-default":
        assert value not in page
    return event_id


def verify_frame_variables(state, phase):
    for fixture in state["sdk_tag_roundtrip"]:
        slug = fixture["slug"]
        variables = {"step": "checkout", "cart": {"tenant_code": "pear", "authToken": "sample"},
                     "rows": ["user@example.test", 3, True], "large": "a" * 16385}
        records = fixture.setdefault("frame_variables", [])
        if phase != "return":
            records.append(send_legacy_exception(fixture, frame_vars=json.dumps(variables), value="sample frame variables"))
        variables["large"] = "[Truncated: 16385 bytes]"
        if slug == "tag-default":
            variables["cart"]["authToken"] = "[Filtered]"
            variables["rows"][0] = "[Filtered]"
        if slug == "tag-override":
            variables["cart"]["tenant_code"] = "[Hidden]"
        root = f"/api/0/projects/{state['org']}/{slug}/"
        for event_id in records:
            detail = read_project_event_by_path(root, event_id, release_bearer(state["token"]))
            exported = issue_event_export(state, detail)
            raw = exported["exception"]["values"][0]["stacktrace"]["frames"][0]
            assert raw.get("vars") == variables, ("Frame variables", phase, slug, event_id, "export", sorted(raw.get("vars") or {}))
            for doc in (detail, issue_event_detail_document(state, detail)):
                entry = next(item["data"] for item in doc["entries"] if item["type"] == "exception")
                frame = entry["values"][0]["stacktrace"]["frames"][0]
                assert frame.get("vars") == variables, ("Frame variables", phase, slug, event_id, "detail", sorted(frame))
            if phase == "candidate":
                path = f"/projects/{fixture['id']}/issues/{detail['groupID']}/events/{event_id}"
                page = request(path, headers=candidate_authorization())
                panel = re.search(r'<details class="frame-variables">.*?<pre>(.*?)</pre>', page, re.S)
                assert panel and json.loads(html.unescape(panel[1])) == variables, ("Variables UI", slug, event_id)
        if slug == "tag-default" and os.environ.get("PLAYWRIGHT_CORE_PATH") and os.environ.get("GOODSENTRY_TEST_CHROMIUM"):
            session = "" if phase == "candidate" else next(c.value for c in cookies if c.name == "sessionid")
            subprocess.run(["node", repo / "verify/replacement/frame-vars-browser.mjs", phase, base, run,
                            state["org"], str(fixture["id"]), str(detail["groupID"]), records[-1], str(detail["id"])],
                           input=session, text=True, check=True, timeout=60)
        print("Frame variables", phase, slug, len(records), records[-1], flush=True)


def verify_frame_policy_roundtrip(state, phase):
    verify_frame_variables(state, phase)
    fixtures = [item for item in state["sdk_tag_roundtrip"] if item["slug"] != "tag-empty-policy"]
    reference_value = "firstframe@example.test"
    for fixture in fixtures:
        candidate_value = "secondframe@example.test" if fixture["slug"] == "tag-default" else reference_value
        if phase == "reference":
            event_id = send_exception(fixture, "frame-scrub", frame_probe=reference_value, verify_receipt=True)
            fixture["frame_before"] = event_id
            fixture["frame_issue"] = read_reference_frame_policy(state, fixture, event_id, reference_value)
        elif phase == "candidate":
            read_candidate_frame_policy(fixture, fixture["frame_before"], reference_value)
            event_id = send_exception(fixture, "frame-scrub", frame_probe=candidate_value, verify_receipt=True)
            fixture["frame_after"] = read_candidate_frame_policy(fixture, event_id, candidate_value)
        else:
            for event_id, value in ((fixture["frame_before"], reference_value), (fixture["frame_after"], candidate_value)):
                assert read_reference_frame_policy(state, fixture, event_id, value) == fixture["frame_issue"]
    print(f"SDK frame scrubbing preserved visible fields, original line and issue location in {phase}.")


def verify_frame_search(state, phase):
    target = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-default")
    filtered = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-override")
    first = "firsthaystack.go"
    second = "secondhaystack.go"
    control = state["projects"]["control"]

    if phase == "reference":
        event_id = send_exception(target, "frame-search", search_file="privatefolder/" + first, verify_receipt=True)
        target["frame_search_before"] = event_id
        target["frame_search_issue"] = grouping_reference_event(state, target, event_id)
        expected = {target["frame_search_issue"]: 1}
        assert search_reference_issues(state, target["id"], first, "frame-search") == expected
        assert search_reference_issues(state, target["id"], "privatefolder") == {}
        assert search_reference_issues(state, control, first) == {}
    elif phase == "candidate":
        issue_id = target["frame_search_issue"]
        assert search_candidate_issues(target["id"], first, environment="frame-search") == {issue_id: 1}
        event_id = send_exception(target, "frame-search", search_file="privatefolder/" + second, verify_receipt=True)
        target["frame_search_after"] = event_id
        assert event_id in grouping_candidate_issues(target)[issue_id]
        for name in (first, second):
            assert search_candidate_issues(target["id"], name, environment="frame-search") == {issue_id: 2}
            assert search_candidate_issues(control, name) == {}
        assert search_candidate_issues(target["id"], "privatefolder") == {}
        filtered["frame_search_event"] = send_exception(
            filtered, "frame-search", search_file="privatefolder/shieldedhaystack.go", verify_receipt=True,
        )
        assert search_candidate_issues(filtered["id"], "shieldedhaystack.go") == {}
    else:
        issue_id = target["frame_search_issue"]
        for event_id in (target["frame_search_before"], target["frame_search_after"]):
            assert grouping_reference_event(state, target, event_id) == issue_id
        for name in (first, second):
            assert search_reference_issues(state, target["id"], name, "frame-search") == {issue_id: 2}
            assert search_reference_issues(state, control, name) == {}
        assert search_reference_issues(state, target["id"], "privatefolder") == {}
        assert grouping_reference_event(state, filtered, filtered["frame_search_event"])
        assert search_reference_issues(state, filtered["id"], "shieldedhaystack.go") == {}
    print(f"Stack basename search verified over the public issue list during {phase}.")


def ingest_fixture_project(org, team, slug):
    project = json.loads(request(f"/api/0/teams/{org}/{team}/projects/", 201, payload={
        "name": slug, "slug": slug, "platform": "go",
    }))
    keys = json.loads(request(f"/api/0/projects/{org}/{slug}/keys/"))
    return {"id": project["id"], "slug": slug, "org": org, "dsn": keys[0]["dsn"]["public"],
            "security_url": keys[0]["dsn"]["security"]}


def configure_hard_pause_organization(organization_id, mode):
    path = f"/admin/organizations_ext/organization/{organization_id}/change/"
    fields = AdminForm(request(path), "organization_form").fields
    if mode == "disabled":
        assert fields.pop("is_accepting_events") == "on"
    else:
        assert "event_throttle_rate" in fields
        fields["event_throttle_rate"] = "100"
    saved = save_reference_admin_fields(path, "organization_form", fields)
    if mode == "disabled":
        assert "is_accepting_events" not in saved
    else:
        assert saved["event_throttle_rate"] == "100"


def try_paused_ingest(fixture, transport, phase):
    event_id, status, headers, body = send_ingest(fixture, transport, "pause-" + phase)
    assert status == 429 and headers.get("Retry-After") == "600", (
        fixture["mode"], transport, status, headers.get("Retry-After"),
    )
    return event_id, headers.get_content_type(), body

def verify_hard_pause(state, phase):
    if phase == "reference":
        state["hard_pause"] = []
        for mode in ("project", "organization", "disabled"):
            org, team = state["org"], "backend"
            if mode != "project":
                document = json.loads(request("/api/0/organizations/", 201, payload={"name": "Hard Pause " + mode}))
                org = document["slug"]
                org_id = json.loads(request(f"/api/0/organizations/{org}/"))["id"]
                team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "pause-team"}))["slug"]
            fixture = ingest_fixture_project(org, team, "pause-" + mode)
            fixture["mode"] = mode
            fixture["before"] = send_exception(fixture, "pause-before", verify_receipt=True)
            fixture["issue"] = grouping_reference_event({**state, "org": org}, fixture, fixture["before"])
            if mode == "project":
                saved = configure_reference_project(fixture["id"], {"event_throttle_rate": "100"})
                assert saved["event_throttle_rate"] == "100"
            else:
                configure_hard_pause_organization(org_id, mode)
            state["hard_pause"].append(fixture)
        state["hard_pause_control"] = ingest_fixture_project(state["org"], "backend", "pause-control")

    for fixture in state["hard_pause"]:
        responses = {}
        for transport in ("envelope", "store", "security"):
            event_id, mime, body = try_paused_ingest(fixture, transport, phase)
            responses[transport] = [mime, body]
            if transport != "security" and phase != "candidate":
                path = f"/api/0/projects/{fixture['org']}/{fixture['slug']}/events/{event_id}/"
                request(path, 404, headers=release_bearer(state["token"]))
        if phase == "reference":
            fixture["responses"] = responses
            print(f"Pinned hard-pause response for {fixture['mode']}: {responses}")
        else:
            assert responses == fixture["responses"], (fixture["mode"], responses, fixture["responses"])
        if phase == "candidate":
            grouped = grouping_candidate_issues(fixture)
            assert grouped == {fixture["issue"]: {fixture["before"]}}
        else:
            path = f"/api/0/projects/{fixture['org']}/{fixture['slug']}/issues/"
            issues = json.loads(request(path, headers=release_bearer(state["token"])))
            assert {str(issue["id"]): int(issue["count"]) for issue in issues} == {fixture["issue"]: 1}
    control = state["hard_pause_control"]
    if phase in ("reference", "candidate"):
        control[phase] = send_exception(control, f"pause-control-{phase}", verify_receipt=True)
    if phase == "candidate":
        assert set().union(*grouping_candidate_issues(control).values()) == {control["reference"], control["candidate"]}
    elif phase == "return":
        assert grouping_reference_event(state, control, control["reference"]) == grouping_reference_event(state, control, control["candidate"])
    else:
        grouping_reference_event(state, control, control["reference"])
    print(f"Hard pause preserved prior records and allowed the active control project in {phase}.")


def read_wire_capture_reference(state, fixture, transport, event_id, marker):
    if transport == "security":
        return read_glitchtip_csp(state, marker, fixture["slug"])
    grouping_reference_event(state, fixture, event_id)
    headers = release_bearer(state["token"])
    path = f"/api/0/projects/{state['org']}/{fixture['slug']}/events/{event_id}/"
    event = json.loads(request(path, headers=headers))
    assert event["eventID"] == event_id and event["title"] == "local wire " + marker
    return event_id


def read_wire_capture_candidate(fixture, transport, event_id, marker):
    root = f"/projects/{fixture['id']}"
    title = csp_title(marker) if transport == "security" else "local wire " + marker
    headers = candidate_authorization()
    project = html.unescape(request(root, headers=headers))
    pattern = r'<a class="table-link" href="(' + re.escape(root) + r'/issues/[0-9]+)">' + re.escape(title) + r'</a>'
    issue = re.search(pattern, project)
    assert issue, (transport, marker, "missing issue")
    detail = request(issue[1], headers=headers)
    ids = re.findall(r'href="' + re.escape(issue[1]) + r'/events/([0-9a-f]{32})"', detail)
    assert len(ids) == 1 and (transport == "security" or ids[0] == event_id)
    event = html.unescape(request(issue[1] + "/events/" + ids[0], headers=headers))
    if transport == "security":
        assert "Content Security Policy report" in event
        assert f"https://{marker}.assets.example.test/theme.css" in event
    else:
        assert title in event
    return ids[0]


def verify_wire_capture_totals(state, fixture, phase):
    expected = {event_id for _, event_id, _ in fixture["events"]}
    if phase == "candidate":
        issues = grouping_candidate_issues(fixture)
        assert set().union(*issues.values()) == expected
        return
    path = f"/api/0/projects/{state['org']}/{fixture['slug']}/issues/"
    issues = json.loads(request(path, headers=release_bearer(state["token"])))
    assert len(issues) == len(expected) and all(int(issue["count"]) == 1 for issue in issues)


def seed_partial_throttle(state):
    fixtures = []
    for mode, org_rate, project_rate, retry in (("project", 0, 43, "115"), ("organization", 40, 0, "97"), ("both", 40, 43, "115")):
        organization = json.loads(request("/api/0/organizations/", 201, payload={"name": f"Partial Rate {mode}"}))
        org = organization["slug"]
        org_id = json.loads(request(f"/api/0/organizations/{org}/"))["id"]
        team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "rate-team"}))["slug"]
        fixture = ingest_fixture_project(org, team, "partial-" + mode)
        fixture.update(mode=mode, events=[], retry_after=retry)
        marker = "partialbefore-" + mode
        event_id, status, _, _ = send_ingest(fixture, "envelope", marker)
        assert status == 200, (mode, status)
        scoped = {**state, "org": org}
        assert read_wire_capture_reference(scoped, fixture, "envelope", event_id, marker) == event_id
        fixture["events"].append(["envelope", event_id, marker])
        if org_rate:
            path = f"/admin/organizations_ext/organization/{org_id}/change/"
            fields = AdminForm(request(path), "organization_form").fields
            fields["event_throttle_rate"] = str(org_rate)
            saved = save_reference_admin_fields(path, "organization_form", fields)
            assert saved["event_throttle_rate"] == str(org_rate)
        if project_rate:
            saved = configure_reference_project(fixture["id"], {"event_throttle_rate": str(project_rate)})
            assert saved["event_throttle_rate"] == str(project_rate)
        fixtures.append(fixture)
    return fixtures


def verify_partial_throttle(state, phase):
    if phase == "reference":
        state["partial_throttle"] = seed_partial_throttle(state)
    transports = ("envelope", "store", "security")
    rejected_transports = set()
    for fixture in state["partial_throttle"]:
        scoped = {**state, "org": fixture["org"]}
        mode = fixture["mode"]
        if phase == "return":
            for transport, event_id, marker in fixture["events"]:
                assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
            verify_wire_capture_totals(scoped, fixture, phase)
            continue
        if phase == "candidate":
            for transport, event_id, marker in fixture["events"]:
                assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
        accepted = 0
        rejected = {}
        for i in range(30):
            transport = transports[i % len(transports)]
            marker = f"partial{phase}-{mode}-{transport}-{i}"
            event_id, status, headers, body = send_ingest(fixture, transport, marker)
            if status == 429:
                assert headers.get("Retry-After") == fixture["retry_after"], (mode, transport, headers.get("Retry-After"))
                response = (headers.get_content_type(), body)
                expected = (("text/html", "Too Many Requests") if transport == "envelope" else
                            ("application/json", '{"message": "Please retry later"}'))
                assert response == expected, (mode, transport, response)
                rejected[transport] = rejected.get(transport, 0) + 1
                continue
            assert status == (201 if transport == "security" else 200), (mode, transport, status)
            if phase == "candidate":
                observed = read_wire_capture_candidate(fixture, transport, event_id, marker)
            else:
                observed = read_wire_capture_reference(scoped, fixture, transport, event_id, marker)
            fixture["events"].append([transport, observed, marker])
            accepted += 1
        print(f"Partial throttle in {phase}, {mode}: accepted {accepted}/30; rejected {rejected}; Retry-After {fixture['retry_after']}")
        assert accepted and rejected, (phase, mode, accepted, rejected)
        rejected_transports.update(rejected)
        verify_wire_capture_totals(scoped, fixture, phase)
    if phase == "return":
        print("GlitchTip read the exact partial-throttle captures written by both services.")
    else:
        assert rejected_transports == set(transports), (phase, rejected_transports)


def verify_body_sizes(state, phase):
    verify_wire_size(state, phase, "plain", PLAIN_WIRE_LIMITS)
    verify_wire_size(state, phase, "gzip", GZIP_DECODED_LIMITS, encoding="gzip")


def verify_wire_size(state, phase, name, limits, encoding=""):
    if phase == "reference":
        fixture = ingest_fixture_project(state["org"], "backend", name + "-body-limit")
        fixture["events"] = []
        state[name + "_limit"] = fixture
    fixture = state[name + "_limit"]
    if phase == "return":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(state, fixture, transport, event_id, marker) == event_id
        verify_wire_capture_totals(state, fixture, phase)
        print(f"GlitchTip read both generations of accepted {name} requests at the measured boundary.")
        return
    if phase == "candidate":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id

    for transport, limit in limits.items():
        for size in range(limit - 1, limit + 2):
            marker = f"{name}{phase}-{transport}-{size}"
            event_id, status, _, _ = send_ingest(fixture, transport, marker, encoding, body_size=size)
            print(f"{name} request in {phase}, {transport}/{size}: HTTP {status}")
            success = 201 if transport == "security" else 200
            exceeds_limit = 400 if encoding and transport != "envelope" else 413
            assert status == (success if size <= limit else exceeds_limit), (transport, size, status)
            if size <= limit:
                if phase == "reference":
                    observed = read_wire_capture_reference(state, fixture, transport, event_id, marker)
                else:
                    observed = read_wire_capture_candidate(fixture, transport, event_id, marker)
                fixture["events"].append([transport, observed, marker])
    verify_wire_capture_totals(state, fixture, phase)


def seed_project_key_detail(state):
    org = "tied-catalog"
    organization = json.loads(request(f"/api/0/organizations/{org}/"))
    team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "key-detail"}))["slug"]
    fixture = ingest_fixture_project(org, team, "client-key-detail")
    root = f"/api/0/projects/{org}/{fixture['slug']}/keys/"
    default = json.loads(request(root))[0]
    quota = {"window": 60, "count": 2}
    tokens = state["deploy_api"]["tokens"]
    limited = json.loads(request(root, 201, payload={"name": "SDK key with saved limit", "rateLimit": quota},
                                 headers=release_bearer(tokens["project:admin"])))
    assert limited["rateLimit"] == quota and limited["name"] == "SDK key with saved limit"
    assert default["rateLimit"] is None
    for document in (default, limited):
        assert document["projectID"] == int(fixture["id"])
        assert "isActive" not in document
        assert document["id"] == document["public"] and document["label"] == document["name"]
        assert document["dsn"]["public"] == document["dsn"]["secret"]
        assert urlsplit(document["dsn"]["public"]).path == f"/{fixture['id']}"
        assert urlsplit(document["dsn"]["security"]).path == f"/api/{fixture['id']}/security/"
    member = login_comment_author()
    member_read = member.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["project:read"], "label": "project key membership fixture",
    })["token"]
    other = json.loads(request(f"/api/0/projects/{state['org']}/control/keys/"))[0]
    return {
        "root": root, "numeric_root": root.replace(f"/{org}/", f"/{organization['id']}/"),
        "default": default, "limited": limited, "member_read": member_read,
        "unrelated": f"/api/0/projects/{state['org']}/control/keys/{other['id']}/",
    }


def read_project_key_detail(path, token, expected):
    observed = json.loads(request(path, headers=release_bearer(token)))
    assert_project_key_document(observed, expected)


def assert_project_key_document(observed, expected):
    observed = dict(observed)
    expected = dict(expected)
    # Both APIs serialize UTC timestamps. Compare their instants across JSON encoders.
    observed["dateCreated"] = datetime.fromisoformat(observed["dateCreated"].replace("Z", "+00:00"))
    expected["dateCreated"] = datetime.fromisoformat(expected["dateCreated"].replace("Z", "+00:00"))
    mismatched = sorted(
        name for name in set(observed) | set(expected)
        if name not in observed or name not in expected or observed[name] != expected[name]
    )
    assert not mismatched, mismatched


def verify_project_key_detail(state, phase):
    if phase == "reference":
        state["key_detail_api"] = seed_project_key_detail(state)
    fixture = state["key_detail_api"]
    tokens = state["deploy_api"]["tokens"]
    normal_path = fixture["root"] + fixture["default"]["id"] + "/"
    quota_path = fixture["root"] + fixture["limited"]["id"] + "/"
    read_project_key_detail(normal_path, state["token"], fixture["default"])
    for token in (state["token"], tokens["project:write"], tokens["project:admin"], fixture["member_read"]):
        read_project_key_detail(quota_path, token, fixture["limited"])
    read_project_key_detail(fixture["numeric_root"] + fixture["limited"]["id"] + "/", state["token"], fixture["limited"])
    request(quota_path, 403, headers=release_bearer(tokens["member-project:write"]))
    request(quota_path, 403, headers=release_bearer(tokens["member-project:releases"]))
    request(fixture["unrelated"], 404, headers=release_bearer(fixture["member_read"]))
    request(quota_path.replace("/client-key-detail/", "/unrelated-project/"), 404, headers=release_bearer(state["token"]))
    request(fixture["root"] + "d999f6ce-7bd9-4efa-afe3-dc7d6f0629af/", 404, headers=release_bearer(state["token"]))
    no_browser = session_check.Browser(base)
    no_browser.request(quota_path, 401 if phase == "candidate" else (401, 403))
    print(f"Project key detail in {phase} preserved DSN, CSP URL, and quota metadata with scoped project and role isolation.")


def verify_project_key_create(state, phase):
    detail = state["key_detail_api"]
    root = detail["root"]
    read_token = state["token"]
    tokens = state["deploy_api"]["tokens"]
    if phase == "reference":
        member = login_comment_author()
        combined = member.document("/api/0/api-tokens/", 201, method="POST", payload={
            "scopes": ["project:read", "project:write"], "label": "key creation role ceiling fixture",
        })["token"]
        state["key_create_api"] = {
            "id": detail["default"]["projectID"], "slug": "client-key-detail", "org": "tied-catalog",
            "keys": [detail["default"], detail["limited"]], "events": [], "member_combined": combined,
        }
    fixture = state["key_create_api"]
    scoped = {**state, "org": fixture["org"]}
    if phase == "return":
        keys = json.loads(request(root, headers=release_bearer(read_token)))
        assert {document["id"] for document in keys} == {document["id"] for document in fixture["keys"]}
        for document in fixture["keys"]:
            read_project_key_detail(root + document["id"] + "/", read_token, document)
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
        verify_wire_capture_totals(scoped, fixture, phase)
        print("GlitchTip read both generations of REST-created project keys and their captures.")
        return
    if phase == "candidate":
        for document in fixture["keys"]:
            read_project_key_detail(root + document["id"] + "/", read_token, document)
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id

    client = session_check.Browser(base)
    named = "SDK REST fixture " + phase
    quota = {"count": 2, "window": 60}
    limited = client.document(root, 201, method="POST", headers=release_bearer(tokens["project:write"]), payload={
        "name": named, "rateLimit": {"count": "2", "window": "60"},
    })
    empty = client.document(root, 201, method="POST", headers=release_bearer(tokens["project:admin"]), payload={
        "name": "", "rateLimit": {"count": 0, "window": 0},
    })
    assert limited["name"] == limited["label"] == named and limited["rateLimit"] == quota
    assert empty["name"] == empty["label"] == "" and empty["rateLimit"] is None
    assert len({document["id"] for document in [*fixture["keys"], limited, empty]}) == len(fixture["keys"]) + 2
    for document in (limited, empty):
        assert document["projectID"] == fixture["id"] and document["public"] == document["id"]
        assert document["dsn"]["public"] == document["dsn"]["secret"]
        read_project_key_detail(root + document["id"] + "/", read_token, document)
    fixture["keys"].extend((limited, empty))
    forbidden = {"name": "Unexpected fixture key"}
    for token in (read_token, tokens["member-project:write"], fixture["member_combined"]):
        client.request(root, 403, method="POST", headers=release_bearer(token), payload=forbidden)
    client.request(root.replace("/client-key-detail/", "/unrelated-project/"), 404, method="POST",
                   headers=release_bearer(tokens["project:write"]), payload=forbidden)
    client.request(root, 422, method="POST", headers=release_bearer(tokens["project:write"]),
                   payload={**forbidden, "rateLimit": {"count": 2}})

    key_fixture = {**fixture, "dsn": limited["dsn"]["public"]}
    for index in range(3):
        marker = f"restkey-{phase}-{index}"
        event_id, status, _, _ = send_ingest(key_fixture, "envelope", marker)
        assert status == 200, (phase, index, status)
        if phase == "reference":
            assert read_wire_capture_reference(scoped, fixture, "envelope", event_id, marker) == event_id
        else:
            assert read_wire_capture_candidate(fixture, "envelope", event_id, marker) == event_id
        fixture["events"].append(["envelope", event_id, marker])
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"REST key creation in {phase} persisted quota metadata and all three ordinary captures.")
    if phase == "reference":
        return member


def expect_project_key_catalog(path, token, documents, count):
    page, links, hits = read_catalog_page(path, token)
    assert hits == count and len(page) == len(documents), (path, hits, len(page), count, len(documents))
    for observed, expected in zip(page, documents):
        assert_project_key_document(observed, expected)
    return links


def verify_project_key_catalog(state, phase, member=None):
    detail = state["key_detail_api"]
    root = detail["root"]
    token = state["token"]
    tokens = state["deploy_api"]["tokens"]
    documents = list(reversed(state["key_create_api"]["keys"]))
    count = len(documents)
    service = "candidate" if phase == "candidate-swap" else phase
    def login(email, password):
        return sign_in_for_account_token_catalog({"credentials": {
            "email": email, "password": password.read_text().strip(),
        }}, service)

    owner = http if phase == "reference" else login("reference@example.com", run / "admin-password").opener
    if member is None:
        member = login("deployment-member@example.com", scratch / "deploy-member-password")
    for opener, path in ((owner, root), (member.opener, detail["numeric_root"])):
        rows, _, hits = read_catalog_page_with(opener, path, {}, no_store=service == "candidate")
        assert len(rows) == hits == count
        for observed, expected in zip(rows, documents):
            assert_project_key_document(observed, expected)
    other = detail["unrelated"].rsplit("/", 2)[0] + "/"
    assert read_catalog_page_with(owner, other, {})[0]
    assert member.document(other) == []
    read_catalog_page_with(build_opener(ProxyHandler({})), root, {}, 401)
    print("KeySession", phase, "verified", count, flush=True)
    if phase in ("candidate-swap", "return"):
        producer = "reference" if phase == "candidate-swap" else "candidate"
        link = state["key_catalog_api"][producer]
        page, cursors, total = read_catalog_page_with(member.opener, link, {})
        assert len(page) == 2 and total == count
        for observed, expected in zip(page, documents[2:4]):
            assert_project_key_document(observed, expected)
        previous = read_catalog_page_with(owner, cursors["previous"], {})[0]
        assert len(previous) == 2
        for observed, expected in zip(previous, documents[:2]):
            assert_project_key_document(observed, expected)
        print("KeySession cursor", producer, "to", phase, flush=True)
        links = expect_project_key_catalog(link, token, documents[2:4], count)
        expect_project_key_catalog(links["previous"], token, documents[:2], count)
        print(f"Project key catalogue resumed the {producer} cursor in {phase}.")
        return member
    if phase == "reference":
        state["key_catalog_api"] = {}
    first = expect_project_key_catalog(root + "?limit=2&status=active", token, documents[:2], count)
    assert first["previous"] is None and first["next"]
    query = parse_qs(urlsplit(first["next"]).query)
    assert query["limit"] == ["2"] and query["status"] == ["active"]
    second = expect_project_key_catalog(first["next"], token, documents[2:4], count)
    expect_project_key_catalog(second["previous"], token, documents[:2], count)
    if count > 4:
        expect_project_key_catalog(second["next"], token, documents[4:], count)
    else:
        assert second["next"] is None
    state["key_catalog_api"][phase] = first["next"]

    for allowed in (tokens["project:write"], tokens["project:admin"], detail["member_read"]):
        expect_project_key_catalog(detail["numeric_root"], allowed, documents, count)
    read_catalog_page(root, tokens["member-project:releases"], 403)
    expect_project_key_catalog(root, tokens["member-project:write"], [], 0)
    expect_project_key_catalog(root.replace("/client-key-detail/", "/missing-project/"), token, [], 0)
    unrelated = detail["unrelated"].rsplit("/", 2)[0] + "/"
    expect_project_key_catalog(unrelated, detail["member_read"], [], 0)
    print(f"Project key catalogue in {phase} verified documents, total, scope, and both cursor directions.")
    return member


def read_revocation_capture(state, fixture, phase, key, marker):
    event_id, status, _, _ = send_ingest({**fixture, "dsn": key["dsn"]["public"]}, "envelope", marker)
    assert status == 200, (phase, marker, status)
    if phase == "reference":
        observed = read_wire_capture_reference(state, fixture, "envelope", event_id, marker)
    else:
        observed = read_wire_capture_candidate(fixture, "envelope", event_id, marker)
    assert observed == event_id
    fixture["events"].append(["envelope", event_id, marker])


def seed_project_key_revoke(state):
    org = "tied-catalog"
    fixture = ingest_fixture_project(org, "key-detail", "rest-key-revoke")
    scoped = {**state, "org": org}
    root = f"/api/0/projects/{org}/{fixture['slug']}/keys/"
    tokens = state["deploy_api"]["tokens"]
    client = session_check.Browser(base)
    control = json.loads(request(root, headers=release_bearer(state["token"])))[0]
    keys = [control]
    fixture.update(root=root, keys=keys, removed=[], events=[])
    for side in ("reference", "candidate"):
        document = client.document(root, 201, method="POST", headers=release_bearer(tokens["project:admin"]),
                                   payload={"name": f"Disposable key for {side}"})
        keys.append(document)
        read_revocation_capture(scoped, fixture, "reference", document, f"before-key-revoke-{side}")
    member = login_comment_author()
    fixture["member_admin"] = member.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["project:read", "project:admin"], "label": "project key revocation role fixture",
    })["token"]
    return fixture


def verify_project_key_revoke(state, phase):
    if phase == "reference":
        state["key_revoke_api"] = seed_project_key_revoke(state)
    fixture = state["key_revoke_api"]
    scoped = {**state, "org": fixture["org"]}
    root = fixture["root"]
    read_token = state["token"]
    tokens = state["deploy_api"]["tokens"]
    client = session_check.Browser(base)
    if phase == "candidate":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
    if phase in ("reference", "candidate"):
        target = fixture["keys"][1 if phase == "reference" else 2]
        path = root + target["id"] + "/"
        for token in (read_token, tokens["project:write"], fixture["member_admin"]):
            client.request(path, 403, method="DELETE", headers=release_bearer(token))
        wrong = path.replace("/rest-key-revoke/", "/different-project/")
        client.request(wrong, 404, method="DELETE", headers=release_bearer(tokens["project:admin"]))
        read_project_key_detail(path, read_token, target)
        client.request(path, 204, method="DELETE", headers=release_bearer(tokens["project:admin"]))
        client.request(path, 404, method="DELETE", headers=release_bearer(tokens["project:admin"]))
        fixture["removed"].append(target["id"])
        read_revocation_capture(scoped, fixture, phase, fixture["keys"][0], f"key-revoke-control-{phase}")
    for key in fixture["keys"]:
        if key["id"] in fixture["removed"]:
            request(root + key["id"] + "/", 404, headers=release_bearer(read_token))
            rejected_key(key["dsn"]["public"])
    remaining = [key for key in reversed(fixture["keys"]) if key["id"] not in fixture["removed"]]
    expect_project_key_catalog(root, read_token, remaining, len(remaining))
    if phase == "return":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"REST key revocation in {phase} preserved historical captures and the control key.")


def rotate_portal_key(scoped, item, root, owner, member):
    project = f"/projects/{item['id']}"
    action = project + "/keys"
    _, before = owner.request(project)
    assert "Create key" in before and "Revoke key" in before
    _, readonly = member.request(project)
    assert "Create key" not in readonly and "Revoke key" not in readonly
    assert item["dsn"] in readonly
    form = {"name": "Portal staging"}
    foreign = {"Origin": "https://other.invalid"}
    member.request(action, 404, method="POST", form=form)
    owner.request(action, 403, method="POST", form=form, headers=foreign)
    owner.request(action, 400, method="POST", form={"name": "x" * 65})
    _, page = owner.request(action, method="POST", form=form)
    keys = owner.document(root)
    assert len(keys) == 3
    added, = [key for key in keys if key["name"] == form["name"]]
    assert added["dsn"]["public"] in page
    match = re.search(r'<h3>Portal staging</h3>.*?action="(/projects/\d+/keys/\d+/revoke)"', page, re.S)
    assert match and match[1].startswith(action + "/")
    revoke = match[1]
    read_revocation_capture(scoped, item, "candidate", added, "portal-staging")
    member.request(revoke, 404, method="POST", form={})
    owner.request(revoke, 403, method="POST", form={}, headers=foreign)
    other = f"/projects/{scoped['projects']['synthetic-backend']}"
    owner.request(revoke.replace(project + "/", other + "/"), 404, method="POST", form={})
    assert_project_key_document(owner.document(root + added["id"] + "/"), added)
    _, page = owner.request(revoke, method="POST", form={})
    assert added["dsn"]["public"] not in page and item["dsn"] in page
    owner.request(revoke, 404, method="POST", form={})
    rejected_key(added["dsn"]["public"])
    item["portal_revoked"] = added
    print("PortalKeys candidate revoked", item["events"][-1][1], flush=True)


def verify_session_keys(state, phase, owner, member):
    if phase == "reference":
        item = ingest_fixture_project("tied-catalog", "key-detail", "session-key-rotation")
        item.update(events=[], revoked=[])
        state["session_key_rotation"] = item
    item = state["session_key_rotation"]
    scoped = {**state, "org": item["org"]}
    root = f"/api/0/projects/{item['org']}/{item['slug']}/keys/"
    if phase == "reference":
        item["original"], = owner.document(root)
    original = item["original"]
    assert original["dsn"]["public"] == item["dsn"]
    assert_project_key_document(owner.document(root + original["id"] + "/"), original)
    for transport, event_id, marker in item["events"]:
        if phase == "candidate":
            assert read_wire_capture_candidate(item, transport, event_id, marker) == event_id
        else:
            assert read_wire_capture_reference(scoped, item, transport, event_id, marker) == event_id
    if phase != "reference":
        old = item.pop("secondary")
        path = root + old["id"] + "/"
        for actor in (owner, member):
            assert_project_key_document(actor.document(path), old)
        member.request(path, 403, method="DELETE")
        session_check.Browser(base).request(path, 403, method="DELETE")
        other = state["key_detail_api"]["root"] + old["id"] + "/"
        owner.request(other, 404)
        owner.request(other, 404, method="DELETE")
        if phase == "candidate":
            owner.request(path, 403, method="DELETE", headers={"Origin": "https://other.invalid"})
        assert_project_key_document(owner.document(path), old)
        owner.request(path, 204, method="DELETE")
        owner.request(path, 404, method="DELETE")
        item["revoked"].append(old)
    for key in item["revoked"]:
        owner.request(root + key["id"] + "/", 404)
        rejected_key(key["dsn"]["public"])
    remaining, = owner.document(root)
    assert_project_key_document(remaining, original)
    record_project_api_event(scoped, item, phase, "session-original-" + phase)
    if phase != "return":
        data = {"name": "Session " + phase, "rateLimit": {"count": 15, "window": 60}}
        member.request(root, 403, method="POST", payload=data)
        session_check.Browser(base).request(root, 403, method="POST", payload=data)
        if phase == "candidate":
            owner.request(root, 403, method="POST", payload=data, headers={"Origin": "https://other.invalid"})
        key = owner.document(root, 201, method="POST", payload=data)
        assert key["name"] == data["name"] and key["rateLimit"] == data["rateLimit"]
        assert key["projectID"] == int(item["id"]) and key["dsn"]["public"] != item["dsn"]
        assert_project_key_document(owner.document(root + key["id"] + "/"), key)
        assert len(owner.document(root)) == 2
        item["secondary"] = key
        read_revocation_capture(scoped, item, phase, key, "session-secondary-" + phase)
    if phase == "candidate":
        rotate_portal_key(scoped, item, root, owner, member)
    elif phase == "return":
        revoked = item["portal_revoked"]
        owner.request(root + revoked["id"] + "/", 404)
        rejected_key(revoked["dsn"]["public"])
        print("PortalKeys return retained", item["events"][-2][1], flush=True)
    verify_wire_capture_totals(scoped, item, phase)
    print("SessionKeys", phase, "revoked", len(item["revoked"]), [e[1] for e in item["events"]], flush=True)


def project_rest_document(path, token):
    return json.loads(request(path, headers=release_bearer(token)))


def assert_project_rest_document(observed, expected):
    def normalized(document):
        project = dict(document)
        dates = [(project, ("dateCreated", "firstEvent"))]
        if "organization" in project:
            project["organization"] = dict(project["organization"])
            dates.append((project["organization"], ("dateCreated",)))
        for item, fields in dates:
            for field in fields:
                if item[field] is not None:
                    item[field] = datetime.fromisoformat(item[field].replace("Z", "+00:00"))
        return project

    actual, original = normalized(observed), normalized(expected)
    mismatched = sorted(
        field for field in set(actual) | set(original)
        if field not in actual or field not in original or actual[field] != original[field]
    )
    assert not mismatched, mismatched


def seed_project_detail_read(state):
    token = state["token"]
    member_read = state["key_detail_api"]["member_read"]
    org = "tied-catalog"
    existing = f"/api/0/projects/{org}/client-key-detail/"
    assert project_rest_document(existing, member_read)["isMember"] is False
    member = login_comment_author()
    member.request(f"/api/0/organizations/{org}/members/me/teams/key-detail/", 201, method="POST", payload={})
    joined = project_rest_document(existing, member_read)
    assert joined["isMember"] is True and joined["firstEvent"] is not None
    team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "project-detail-control"}))["slug"]
    empty = ingest_fixture_project(org, team, "rest-project-without-events")
    unjoined = f"/api/0/projects/{org}/{empty['slug']}/"
    unjoined_doc = project_rest_document(unjoined, member_read)
    assert unjoined_doc["isMember"] is False and unjoined_doc["firstEvent"] is None

    throttled = next(item for item in state["partial_throttle"] if item["mode"] == "both")
    admin_path = f"/admin/projects/project/{throttled['id']}/change/"
    fields = AdminForm(request(admin_path), "project_form").fields
    assert fields.pop("scrub_ip_addresses") == "on"
    assert "scrub_ip_addresses" not in save_reference_admin_fields(admin_path, "project_form", fields)
    rate_path = f"/api/0/projects/{throttled['org']}/{throttled['slug']}/"
    rate = project_rest_document(rate_path, token)
    assert rate["eventThrottleRate"] == 43 and rate["organization"]["eventThrottleRate"] == 40
    assert rate["scrubIPAddresses"] is False and rate["platform"] == "go"

    stopped = next(item for item in state["hard_pause"] if item["mode"] == "disabled")
    stopped_path = f"/api/0/projects/{stopped['org']}/{stopped['slug']}/"
    disabled = project_rest_document(stopped_path, token)
    assert disabled["organization"]["isAcceptingEvents"] is False
    return {
        "joined": [existing, joined], "unjoined": [unjoined, unjoined_doc],
        "rates": [rate_path, rate], "disabled": [stopped_path, disabled],
        "owner": project_rest_document(existing, token),
        "other_org": f"/api/0/projects/{state['org']}/control/",
    }


def verify_project_detail_read(state, phase):
    if phase == "reference":
        state["project_detail_read"] = seed_project_detail_read(state)
    fixture = state["project_detail_read"]
    token = state["token"]
    member_read = state["key_detail_api"]["member_read"]
    tokens = state["deploy_api"]["tokens"]
    for case in ("joined", "unjoined"):
        path, expected = fixture[case]
        assert_project_rest_document(project_rest_document(path, member_read), expected)
    for case in ("rates", "disabled"):
        path, expected = fixture[case]
        assert_project_rest_document(project_rest_document(path, token), expected)
    path, expected = fixture["joined"][0], fixture["owner"]
    for permitted in (token, tokens["project:write"], tokens["project:admin"]):
        assert_project_rest_document(project_rest_document(path, permitted), expected)
    org_id = expected["organization"]["id"]
    numeric = path.replace("/tied-catalog/", f"/{org_id}/")
    assert_project_rest_document(project_rest_document(numeric, token), expected)
    for denied in (tokens["member-project:write"], tokens["member-project:releases"]):
        request(path, 403, headers=release_bearer(denied))
    request(fixture["other_org"], 404, headers=release_bearer(member_read))
    request(path.replace("/client-key-detail/", "/missing-rest-project/"), 404, headers=release_bearer(token))
    print(f"Project REST detail in {phase} preserved settings, first event, and actor team membership.")


def record_project_api_event(state, fixture, phase, marker):
    event_id, status, _, _ = send_ingest(fixture, "envelope", marker)
    if phase == "return" and status == 429:
        print("Waiting for GlitchTip's 30-second cached pause to expire.")
        time.sleep(31)
        event_id, status, _, _ = send_ingest(fixture, "envelope", marker)
    assert status == 200, (phase, status)
    if phase == "candidate":
        observed = read_wire_capture_candidate(fixture, "envelope", event_id, marker)
    else:
        observed = read_wire_capture_reference(state, fixture, "envelope", event_id, marker)
    assert observed == event_id
    fixture["events"].append(["envelope", event_id, marker])


def verify_project_metadata_update(state, phase, member):
    token = state["token"]
    tokens = state["deploy_api"]["tokens"]
    if phase == "reference":
        fixture = ingest_fixture_project("tied-catalog", "key-detail", "rest-metadata")
        fixture["events"] = []
        state["project_metadata_api"] = fixture
        record_project_api_event({**state, "org": fixture["org"]}, fixture, phase, "project-metadata-first")
    fixture = state["project_metadata_api"]
    scoped = {**state, "org": fixture["org"]}
    root = f"/api/0/projects/{fixture['org']}/"
    path = root + fixture["slug"] + "/"
    current = project_rest_document(path, token)
    assert int(current["id"]) == int(fixture["id"]) and current["firstEvent"] is not None
    if phase != "reference":
        assert_project_rest_document(current, fixture["expected"])
    owner = sign_in_for_account_token_catalog({"credentials": {
        "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
    }}, phase)
    assert_project_rest_document(owner.document(path), current)
    member_view = project_rest_document(path, state["key_detail_api"]["member_read"])
    assert_project_rest_document(member.document(path), member_view)
    other = f"/api/0/projects/{state['org']}/control/"
    assert owner.document(other)["slug"] == "control"
    member.request(other, 404)
    member.request(other, 404, method="PUT", payload={"name": "Outside"})
    member.request(path, 403, method="PUT", payload={"name": "Denied"})
    anonymous = session_check.Browser(base)
    anonymous.request(path, 401)
    anonymous.request(path, 403, method="PUT", payload={"name": "Anonymous"})
    if phase == "candidate":
        owner.request(path, 403, method="PUT", headers={"Origin": "https://other.invalid"}, payload={"name": "Origin"})
    assert_project_rest_document(owner.document(path), current)
    print("ProjectDetailSession read", phase, fixture["events"][0][1], flush=True)
    if phase == "return":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
        final_keys = json.loads(request(path + "keys/", headers=release_bearer(token)))
        assert [item["dsn"]["public"] for item in final_keys] == [fixture["dsn"]]
        record_project_api_event(scoped, fixture, phase, "project-metadata-returned")
        verify_wire_capture_totals(scoped, fixture, phase)
        assert current["name"] == "From general settings" and current["platform"] == "go"
        print("PortalSettings return", fixture["events"][0][1], flush=True)
        print("GlitchTip reused the original DSN and read all metadata-update captures after switching back.")
        return owner

    client = session_check.Browser(base)
    denied_payload = {"name": "Unexpected fixture name", "slug": "unexpected-metadata-slug"}
    for denied in (token, tokens["member-project:write"], state["key_create_api"]["member_combined"]):
        client.request(path, 403, method="PUT", headers=release_bearer(denied), payload=denied_payload)
    permitted = release_bearer(tokens["project:write" if phase == "reference" else "project:admin"])
    client.request(root + "missing-metadata-project/", 404, method="PUT", headers=permitted, payload=denied_payload)
    client.request(path, 422, method="PUT", headers=permitted, payload={"slug": "missing-name"})
    if phase == "candidate":
        client.request(path, 422, method="PUT", headers=permitted, payload={
            "name": "Still reachable", "slug": "slug with spaces",
        })
    assert_project_rest_document(project_rest_document(path, token), current)
    if phase == "candidate":
        _, status, headers, _ = send_ingest(fixture, "envelope", "project-metadata-still-paused")
        assert status == 429 and headers.get("Retry-After") == "600"
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id

    slug = "rest-metadata-reference" if phase == "reference" else "Rest_Metadata_Candidate"
    name = f"REST project updated by {phase}"
    platform = "python" if phase == "reference" else None
    rate = 100 if phase == "reference" else 0
    rate_field = {"eventThrottleRate": "100"} if phase == "reference" else {"event_throttle_rate": 0}
    result = client.document(path, 200, method="PUT", headers=permitted, payload={
        "name": name, "slug": slug, "platform": platform, **rate_field,
    })
    expected = {**current, "name": name, "slug": slug, "platform": platform, "eventThrottleRate": rate}
    assert_project_rest_document(result, expected)
    request(path, 404, headers=release_bearer(token))
    fixture["slug"] = slug
    path = root + slug + "/"
    assert_project_rest_document(project_rest_document(path, token), expected)
    name = f"REST project name-only update {phase}"
    result = client.document(path, 200, method="PUT", headers=permitted, payload={"name": name})
    expected["name"] = name
    assert_project_rest_document(result, expected)

    reserved = client.document(path, 200, method="PUT", headers=permitted, payload={"name": "New", "slug": None})
    expected.update(name="New", slug="new-1")
    assert_project_rest_document(reserved, expected)
    request(path, 404, headers=release_bearer(token))
    path = root + "new-1/"

    generated_name = f"REST métadata final {phase}"
    generated_slug = f"rest-metadata-final-{phase}"
    result = client.document(path, 200, method="PUT", headers=permitted, payload={
        "name": generated_name, "slug": "" if phase == "reference" else None,
    })
    expected.update(name=generated_name, slug=generated_slug)
    assert_project_rest_document(result, expected)
    request(path, 404, headers=release_bearer(token))
    fixture["slug"] = generated_slug
    final_path = root + generated_slug + "/"
    changes = {"name": "Portal metadata " + phase, "platform": "go" if phase == "reference" else "python"}
    saved = owner.document(final_path, method="PUT", payload=changes)
    expected.update(changes)
    assert_project_rest_document(saved, expected)
    assert_project_rest_document(owner.document(final_path), expected)
    assert_project_rest_document(project_rest_document(final_path, token), expected)
    assert owner.document(final_path + "keys/")[0]["dsn"]["public"] == fixture["dsn"]
    print("ProjectDetailSession saved", phase, expected["platform"], flush=True)
    if phase == "candidate":
        project = f"/projects/{fixture['id']}"
        settings = project + "/settings"
        form = {"name": "From general settings", "platform": "go"}
        _, page = owner.request(project)
        assert f'href="{settings}"' in page and f'href="{project}/teams"' in page
        _, edit = owner.request(settings)
        assert 'value="Portal metadata candidate"' in edit and 'value="python"' in edit
        assert "Review deletion" not in edit
        member.request(settings, 403)
        member.request(settings, 403, method="POST", form=form)
        owner.request(settings, 403, method="POST", form=form, headers={"Origin": "https://other.invalid"})
        owner.request(settings, 422, method="POST", form={**form, "name": " "})
        assert_project_rest_document(owner.document(final_path), expected)
        _, saved_page = owner.request(settings, method="POST", form=form)
        assert fixture["dsn"] in html.unescape(saved_page)
        expected.update(form)
        assert_project_rest_document(owner.document(final_path), expected)
        print("PortalSettings saved", fixture["events"][0][1], flush=True)
    keys = json.loads(request(final_path + "keys/", headers=release_bearer(token)))
    assert [item["dsn"]["public"] for item in keys] == [fixture["dsn"]]
    if phase == "reference":
        _, status, headers, _ = send_ingest(fixture, "envelope", "project-metadata-paused")
        assert status == 429 and headers.get("Retry-After") == "600"
    else:
        record_project_api_event(scoped, fixture, phase, "project-metadata-resumed")
    fixture["expected"] = expected
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"REST project metadata in {phase} preserved the project ID, original DSN and prior capture.")
    return owner


def team_identity(team):
    return {"id": team["id"], "slug": team["slug"]}


def seed_project_team_attach(state):
    org = "tied-catalog"
    main = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "attach-primary"}))
    next_team = json.loads(request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": "attach-candidate"}))
    joined = json.loads(request(f"/api/0/teams/{org}/key-detail/"))
    fixture = ingest_fixture_project(org, main["slug"], "rest-team-attach")
    fixture["events"] = []
    path = f"/api/0/projects/{org}/{fixture['slug']}/"
    fixture.update(path=path, initial=team_identity(main), reference_team=team_identity(joined),
                   candidate_team=team_identity(next_team))
    scoped = {**state, "org": org}
    record_project_api_event(scoped, fixture, "reference", "project-team-attach-first")
    assert project_rest_document(path, state["key_detail_api"]["member_read"])["isMember"] is False

    role_org = "team-link-role"
    role_base = json.loads(request(f"/api/0/organizations/{role_org}/teams/", 201, payload={"slug": "role-base-team"}))
    role_target = json.loads(request(f"/api/0/organizations/{role_org}/teams/", 201, payload={"slug": "outside-target"}))
    role_project = ingest_fixture_project(role_org, role_base["slug"], "team-link-role-project")
    role_root = f"/api/0/projects/{role_org}/{role_project['slug']}/teams/"
    fixture.update(role_root=role_root, role_base=team_identity(role_base), outside_team=role_target["slug"])
    fixture["writer"] = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["org:write"], "label": "project team organization writer",
    }))["token"]
    member = login_comment_author()
    fixture["denied_actor"] = member.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["org:write", "project:admin"], "label": "project team role ceiling",
    })["token"]
    return fixture


def verify_project_team_attach(state, phase):
    if phase == "reference":
        state["project_team_attach_api"] = seed_project_team_attach(state)
    fixture = state["project_team_attach_api"]
    scoped = {**state, "org": fixture["org"]}
    token = state["token"]
    member_token = state["key_detail_api"]["member_read"]
    path = fixture["path"]
    client = session_check.Browser(base)
    if phase == "return":
        rows = json.loads(request(path + "teams/", headers=release_bearer(token)))
        assert_team_identities([team_identity(row) for row in rows],
                               [fixture[field] for field in ("initial", "reference_team", "candidate_team")])
        untouched = json.loads(request(fixture["role_root"], headers=release_bearer(token)))
        assert [team_identity(row) for row in untouched] == [fixture["role_base"]]
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
        assert project_rest_document(path, member_token)["isMember"] is True
        verify_wire_capture_totals(scoped, fixture, phase)
        print("GlitchTip read both REST team links and all captures after the project switch.")
        return
    if phase == "candidate":
        assert project_rest_document(path, member_token)["isMember"] is True
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id

    target = fixture[f"{phase}_team"]
    action = path + "teams/" + target["slug"] + "/"
    writer = release_bearer(fixture["writer"])
    denied = release_bearer(fixture["denied_actor"])
    client.request(action, 403, method="POST", headers=release_bearer(state["deploy_api"]["tokens"]["project:admin"]))
    client.request(action, 403, method="POST", headers=denied)
    client.request(fixture["role_root"] + fixture["outside_team"] + "/", 403, method="POST", headers=denied)
    client.request(path + "teams/" + fixture["outside_team"] + "/", 404, method="POST", headers=writer)

    fields = ("initial", "reference_team") if phase == "reference" else ("initial", "reference_team", "candidate_team")
    expected_teams = [fixture[field] for field in fields]
    for _ in range(2):
        embedded = client.document(action, 201, method="POST", headers=writer)
        assert_team_identities(embedded.pop("teams"), expected_teams)
        expected = project_rest_document(path, token)
        expected.pop("organization")
        assert_project_rest_document(embedded, expected)
    assert project_rest_document(path, member_token)["isMember"] is True
    if phase == "candidate":
        record_project_api_event(scoped, fixture, phase, "project-team-attach-candidate")
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"REST project team attach in {phase} was repeatable, scoped and reflected membership.")


def verify_org_providers(state, phase, owner, member):
    slug = "tied-catalog"
    root = f"/api/0/organizations/{slug}/social-apps/"
    org_id = owner.document(f"/api/0/organizations/{slug}/")["id"]
    numeric = f"/api/0/organizations/{org_id}/social-apps/"
    def check_provider_flows(apps):
        session = session_check.Browser(base).document(session_check.SESSION_API, 401)
        assert session["meta"]["is_authenticated"] is False
        entries = [row for row in session["data"]["flows"] if row["id"].startswith("provider_")]
        if not apps:
            assert entries == []
            return
        ids = sorted(row["providerID"] for row in apps)
        assert [row["id"] for row in entries] == ["provider_redirect", "provider_token"]
        for row in entries:
            assert set(row) == {"id", "providers"}
            assert sorted(row["providers"]) == ids
        assert entries[0]["providers"] == entries[1]["providers"]

    if phase == "reference":
        assert owner.document(root) == []
        check_provider_flows([])
        rows = []
        for name, brand in (("Zephyr", "openid_connect"), ("Acorn", "google")):
            secret = token_urlsafe(32)
            data = {"name": name, "provider": brand, "clientID": "example-client",
                    "clientSecret": secret, "serverUrl": "https://identity.example.org/"}
            _, body = owner.request(root, 201, method="POST", payload=data)
            assert secret not in body
            row = json.loads(body)
            assert set(row) == {"id", "name", "provider", "providerID", "clientID", "brand",
                                "serverUrl", "callbackUrl", "loginUrl"}
            assert row["brand"] == brand and row["name"] == name
            assert row["provider"] == "openid_connect" and row["clientID"] == data["clientID"]
            assert row["loginUrl"] == base + "/login/" + slug
            assert row["providerID"] in row["callbackUrl"]
            rows.append(row)
        state["org_providers"] = rows[::-1]
    expected = state["org_providers"]
    assert owner.document(root) == owner.document(numeric) == expected
    assert owner.document(f"/api/0/organizations/{state['org']}/social-apps/") == []
    member.request(root, 403)
    anonymous = session_check.Browser(base)
    anonymous.request(root, 401)
    anonymous.request(root, 403, headers=release_bearer(state["key_detail_api"]["member_read"]))
    for token in (state["token"], state["project_team_attach_api"]["writer"]):
        assert anonymous.document(root, headers=release_bearer(token)) == expected
    if phase == "candidate":
        _, page = owner.request(f"/{slug}/settings")
        for row in expected:
            for key in ("name", "callbackUrl", "loginUrl", "serverUrl"):
                assert html.escape(row[key]) in page
        _, limited = member.request(f"/{slug}/settings")
        assert "Sign-in providers" not in limited and expected[0]["callbackUrl"] not in limited
    print("OrgProviders", phase, len(expected), "ordered, scoped, no client secret", flush=True)
    secret = token_urlsafe(32)
    data = {"name": "North", "clientID": "sample", "clientSecret": secret,
            "serverUrl": "https://identity.example.org/north/"}
    if phase != "return":
        member.request(root, 403, method="POST", payload=data)
        anonymous.request(root, 403, method="POST", payload=data, headers=release_bearer(state["token"]))
        for change, code in (({"serverUrl": None}, 400), ({"serverUrl": "http://identity.example.org"}, 400),
                             ({"clientSecret": ""}, 422), ({"provider": "unknown"}, 422)):
            _, error = owner.request(root, code, method="POST", payload={**data, **change})
            assert secret not in error
        assert owner.document(root) == expected
    if phase == "candidate":
        other = {"Origin": "https://other.invalid"}
        owner.request(root, 403, method="POST", payload=data, headers=other)
        form_path = f"/{slug}/settings/social-apps"
        member.request(form_path, 403, method="POST", form=data)
        owner.request(form_path, 403, method="POST", form=data, headers=other)
        _, page = owner.request(form_path, method="POST", form=data)
        assert secret not in page and "North" in page
        saved = owner.document(root)
        north, = [app for app in saved if app["name"] == "North"]
        assert north["serverUrl"] == data["serverUrl"].rstrip("/") and north["brand"] == "openid_connect"
        expected.append(north)
        writer = release_bearer(state["project_team_attach_api"]["writer"])
        for index in range(7):
            google = index == 0
            payload = {**data, "name": f"Provider {index}", "provider": "google" if google else "openid_connect"}
            client, auth = (anonymous, writer) if google else (owner, {})
            _, response_body = client.request(numeric, 201, method="POST", payload=payload, headers=auth)
            assert secret not in response_body
            app = json.loads(response_body)
            assert app["brand"] == payload["provider"]
            assert app["serverUrl"] == ("https://accounts.google.com" if google else north["serverUrl"])
            assert app["callbackUrl"] == base + "/accounts/oidc/" + app["providerID"] + "/login/callback/"
            expected.append(app)
        expected.sort(key=lambda row: row["name"])
    if phase != "reference":
        assert len({app["providerID"] for app in expected}) == 10
        owner.request(root, 400, method="POST", payload=data)
        assert owner.document(root) == expected
        print("OrgProviderCreate", phase, len(expected), "stable callbacks and limit", flush=True)
    if phase != "return":
        for row in (expected[0], expected[-1]):
            suffix = str(row["id"]) + "/"
            update = {"name": row["name"] + " II", "clientID": "updated-" + phase,
                      "serverUrl": f"https://identity.example.org/{phase}/"}
            member.request(root + suffix, 403, method="PUT", payload=update)
            anonymous.request(root + suffix, 403, method="PUT", payload=update,
                              headers=release_bearer(state["token"]))
            owner.request(root + suffix, 422, method="PUT", payload={**update, "clientSecret": ""})
            if row["brand"] != "google":
                owner.request(root + suffix, 400, method="PUT", payload={**update, "serverUrl": None})
                if phase == "candidate":
                    owner.request(root + suffix, 400, method="PUT", payload=update)
                update["clientSecret"] = token_urlsafe(32)
            assert owner.document(root) == expected
            _, response = owner.request(numeric + suffix, 200, method="PUT", payload=update)
            row.update(name=update["name"], clientID=update["clientID"])
            if row["brand"] != "google":
                row["serverUrl"] = update["serverUrl"].rstrip("/")
            assert json.loads(response) == row
    assert owner.document(root) == expected
    print("OrgProviderEdit", phase, len(expected), "stable callback and brand", flush=True)
    if phase != "return":
        if phase == "reference":
            _, body = owner.request(root, 201, method="POST", payload=data)
            target = json.loads(body)
        else:
            target = expected.pop(0)
        suffix = str(target["id"]) + "/"
        before = owner.document(root)
        assert target in before
        member.request(root + suffix, 403, method="DELETE")
        anonymous.request(root + suffix, 403, method="DELETE", headers=release_bearer(state["token"]))
        owner.request(f"/api/0/organizations/{state['org']}/social-apps/{suffix}", 404, method="DELETE")
        if phase == "candidate":
            owner.request(root + suffix, 403, method="DELETE", headers=other)
            form = f"/{slug}/settings/social-apps/{target['id']}/remove"
            member.request(form, 403, method="POST", form={"confirm": "remove"})
            owner.request(form, 400, method="POST", form={"confirm": "cancel"})
            owner.request(form, 403, method="POST", form={"confirm": "remove"}, headers=other)
        assert owner.document(root) == before
        client, headers = (anonymous, writer) if phase == "candidate" else (owner, {})
        _, empty = client.request(numeric + suffix, 204, method="DELETE", headers=headers)
        assert not empty
        owner.request(root + suffix, 404, method="DELETE")
        assert owner.document(root) == expected
        if phase == "candidate":
            _, body = owner.request(root, 201, method="POST", payload={**data, "name": "Willow"})
            replacement = json.loads(body)
            assert replacement["callbackUrl"] != target["callbackUrl"]
            expected.append(replacement)
            expected.sort(key=lambda row: row["name"])
    assert owner.document(numeric) == expected
    print("OrgProviderRemove", phase, len(expected), "scoped removal and retained catalog", flush=True)
    public = anonymous.document(f"/api/settings/{slug}/")
    options = [{"name": item["name"], "client_id": item["clientID"], "provider": item["providerID"],
                "brand": item["brand"], "scopes": ["openid", "profile", "email"]} for item in expected]
    assert public == {"socialApps": options}
    assert anonymous.document("/api/settings/no-such-login-org/") == {"socialApps": []}
    assert anonymous.document(f"/api/settings/{state['org']}/") == {"socialApps": []}
    if phase == "candidate":
        _, login = anonymous.request(f"/login/{slug}")
        _, global_login = anonymous.request("/login")
        for item in expected:
            assert html.escape(item["name"]) in login
            assert item["callbackUrl"] not in login and item["serverUrl"] not in login
            assert html.escape(item["name"]) not in global_login
        assert secret not in login
    settings = anonymous.document("/api/settings/")
    assert settings["socialApps"] == []
    assert settings["enableOrganizationCreation"] is True
    print("OrganizationCreationPolicy", phase, "enabled", flush=True)
    check_provider_flows(expected)
    print("ProviderFlows", phase, len(expected), "session provider IDs", flush=True)
    print("OrgLoginSettings", phase, len(options), "scoped public options", flush=True)



def verify_session_project_teams(state, phase, owner, member):
    attach = state["project_team_attach_api"]
    org = attach["org"]
    scoped = {**state, "org": org}
    if phase == "reference":
        item = ingest_fixture_project(org, attach["initial"]["slug"], "session-team-links")
        item.update(events=[], team=attach["initial"])
        state["session_team_links"] = item
    item = state["session_team_links"]
    path = f"/api/0/projects/{org}/{item['slug']}/"
    root = path + "teams/"

    def verify_links(expected):
        rows, _, total = read_catalog_page_with(owner.opener, root, {}, no_store=phase == "candidate")
        assert total == len(expected)
        assert_team_identities([team_identity(row) for row in rows], expected)
        assert rows == read_catalog_page(root, state["token"])[0]
        assert_team_identities([team_identity(row) for row in member.document(root)], expected)
        assert owner.document(path + "keys/")[0]["dsn"]["public"] == item["dsn"]
        assert owner.document(path)["id"] == str(item["id"])

    if phase == "return":
        verify_links([item["team"], attach["initial"]])
        print("PortalTeams return", item["events"][0][1], flush=True)
    else:
        verify_links([item["team"]])
    for transport, event_id, marker in item["events"]:
        if phase == "candidate":
            assert read_wire_capture_candidate(item, transport, event_id, marker) == event_id
        else:
            assert read_wire_capture_reference(scoped, item, transport, event_id, marker) == event_id
    if phase != "return":
        target = attach[phase + "_team"]
        add = root + target["slug"] + "/"
        remove = root + item["team"]["slug"] + "/"
        anonymous = session_check.Browser(base)
        anonymous.request(root, 401)
        for action, method in ((add, "POST"), (remove, "DELETE")):
            member.request(action, 403, method=method)
            anonymous.request(action, 403, method=method)
            if phase == "candidate":
                owner.request(action, 403, method=method, headers={"Origin": "https://other.invalid"})
        owner.request(root + attach["outside_team"] + "/", 404, method="POST")
        verify_links([item["team"]])
        for _ in range(2):
            updated = owner.document(add, 201, method="POST")
            assert_team_identities(updated["teams"], [item["team"], target])
        verify_links([item["team"], target])
        assert owner.document(remove, method="DELETE")["teams"] == [target]
        owner.request(remove, 404, method="DELETE")
        item["team"] = target
        verify_links([target])
        record_project_api_event(scoped, item, phase, "session-team-" + phase)
    if phase == "candidate":
        project = f"/projects/{item['id']}"
        teams = project + "/teams"
        initial = attach["initial"]
        previous = attach["reference_team"]
        unlink = teams + "/" + str(previous["id"]) + "/unlink"
        foreign = {"Origin": "https://other.invalid"}
        form = {"team_id": initial["id"]}
        _, page = owner.request(project)
        assert f'href="{teams}"' in page
        _, limited = member.request(project)
        assert f'href="{teams}"' not in limited
        member.request(teams, 403)
        member.request(teams, 403, method="POST", form=form)
        owner.request(teams, 403, method="POST", form=form, headers=foreign)
        owner.request(teams, 404, method="POST", form={"team_id": attach["role_base"]["id"]})
        owner.request(teams, 400, method="POST", form={"team_id": "0"})
        verify_links([target])
        for team in (initial, initial, previous):
            owner.request(teams, method="POST", form={"team_id": team["id"]})
        verify_links([target, initial, previous])
        _, confirmation = owner.request(unlink)
        assert f'href="{teams}">Cancel</a>' in confirmation
        member.request(unlink, 403, method="POST", form={})
        owner.request(unlink, 403, method="POST", form={}, headers=foreign)
        verify_links([target, initial, previous])
        owner.request(unlink, method="POST", form={})
        owner.request(unlink, 404, method="POST", form={})
        verify_links([target, initial])
        print("PortalTeams saved", item["events"][0][1], flush=True)
    verify_wire_capture_totals(scoped, item, phase)
    print("ProjectTeamsSession", phase, item["team"]["slug"], [e[1] for e in item["events"]], flush=True)


def seed_project_team_detach(state):
    attach = state["project_team_attach_api"]
    fixture = ingest_fixture_project(attach["org"], attach["reference_team"]["slug"], "rest-team-detach")
    path = f"/api/0/projects/{fixture['org']}/{fixture['slug']}/"
    fixture.update(path=path, retained=attach["reference_team"], extra=attach["candidate_team"], events=[])
    client = session_check.Browser(base)
    response = client.document(path + "teams/" + fixture["extra"]["slug"] + "/", 201,
                               method="POST", headers=release_bearer(attach["writer"]))
    assert_team_identities(response["teams"], [fixture["retained"], fixture["extra"]])
    assert project_rest_document(path, state["key_detail_api"]["member_read"])["isMember"] is True
    record_project_api_event({**state, "org": fixture["org"]}, fixture, "reference", "project-team-detach-first")
    return fixture


def verify_project_team_detach(state, phase):
    if phase == "reference":
        state["project_team_detach_api"] = seed_project_team_detach(state)
    fixture = state["project_team_detach_api"]
    attach = state["project_team_attach_api"]
    token = state["token"]
    member_token = state["key_detail_api"]["member_read"]
    scoped = {**state, "org": fixture["org"]}
    path = fixture["path"]
    root = path + "teams/"
    removed = root + fixture["extra"]["slug"] + "/"
    retained = root + fixture["retained"]["slug"] + "/"
    writer = release_bearer(attach["writer"])
    denied = release_bearer(attach["denied_actor"])
    client = session_check.Browser(base)
    if phase == "return":
        client.request(removed, 404, method="DELETE", headers=writer)
        client.request(retained, 404, method="DELETE", headers=writer)
        assert json.loads(request(root, headers=release_bearer(token))) == []
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
    else:
        if phase == "candidate":
            client.request(removed, 404, method="DELETE", headers=writer)
            for transport, event_id, marker in fixture["events"]:
                assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
        assert project_rest_document(path, member_token)["isMember"] is True
        action = removed if phase == "reference" else retained
        client.request(action, 403, method="DELETE",
                       headers=release_bearer(state["deploy_api"]["tokens"]["project:admin"]))
        client.request(action, 403, method="DELETE", headers=denied)
        client.request(attach["role_root"] + attach["outside_team"] + "/", 403, method="DELETE", headers=denied)
        client.request(root + attach["initial"]["slug"] + "/", 404, method="DELETE", headers=writer)
        client.request(root + attach["outside_team"] + "/", 404, method="DELETE", headers=writer)

        updated = client.document(action, 200, method="DELETE", headers=writer)
        assert updated.pop("teams") == ([fixture["retained"]] if phase == "reference" else [])
        expected = project_rest_document(path, token)
        expected.pop("organization")
        assert_project_rest_document(updated, expected)
        client.request(action, 404, method="DELETE", headers=writer)
        if phase == "candidate":
            record_project_api_event(scoped, fixture, phase, "project-team-detach-candidate")

    assert project_rest_document(path, member_token)["isMember"] is (phase == "reference")
    keys = json.loads(request(path + "keys/", headers=release_bearer(token)))
    assert [key["dsn"]["public"] for key in keys] == [fixture["dsn"]]
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"REST project team removal in {phase} preserved the DSN and events with updated membership.")


def seed_project_team_catalog(state):
    attach = state["project_team_attach_api"]
    org = attach["org"]
    teams = [attach[field] for field in ("candidate_team", "initial", "reference_team")]
    fixture = ingest_fixture_project(org, teams[-1]["slug"], "rest-team-catalog")
    path = f"/api/0/projects/{org}/{fixture['slug']}/"
    root = path + "teams/"
    client = session_check.Browser(base)
    for team in teams[:-1]:
        client.request(root + team["slug"] + "/", 201, method="POST", headers=release_bearer(attach["writer"]))

    tokens = {}
    for key, scope in (("team", "team:read"), ("org", "org:read"), ("admin", "org:admin")):
        tokens[key] = json.loads(request("/api/0/api-tokens/", 201, payload={
            "scopes": [scope], "label": f"project team catalog {scope}",
        }))["token"]
    member = login_comment_author()
    tokens["member"] = member.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["team:read", "org:write"], "label": "project team catalog member",
    })["token"]
    numeric_id = project_rest_document(path, state["token"])["organization"]["id"]
    documents, _, count = read_catalog_page(root, tokens["team"])
    assert count == len(documents) == 3
    for document, expected in zip(documents, teams):
        assert team_identity(document) == expected
        assert set(document) == {"id", "slug", "dateCreated", "isMember", "memberCount"}
        assert document["isMember"] is True
        assert document["memberCount"] == (2 if expected == teams[-1] else 1)
    waiting = "/api/0/projects/team-link-role/catalog-awaits-cleanup/"
    request(waiting, 404, headers=release_bearer(state["token"]))
    waiting_docs, _, waiting_hits = read_catalog_page(waiting + "teams/", tokens["team"])
    assert waiting_hits == 1 and len(waiting_docs) == 1
    assert waiting_docs[0]["slug"] == "catalog-awaits-cleanup"
    return {"root": root, "numeric_root": root.replace(f"/{org}/", f"/{numeric_id}/"),
            "documents": documents, "tokens": tokens, "cursors": {}, "waiting": waiting,
            "waiting_documents": waiting_docs}


def expect_project_team_catalog(path, token, documents, count):
    page, links, hits = read_catalog_page(path, token)
    assert hits == count and len(page) == len(documents)
    for observed, expected in zip(page, documents):
        assert set(observed) == set(expected)
        assert datetime.fromisoformat(observed["dateCreated"].replace("Z", "+00:00")) == (
            datetime.fromisoformat(expected["dateCreated"].replace("Z", "+00:00"))
        )
        assert {**observed, "dateCreated": expected["dateCreated"]} == expected
    return links


def verify_project_team_catalog(state, phase):
    if phase == "reference":
        state["project_team_catalog_api"] = seed_project_team_catalog(state)
    fixture = state["project_team_catalog_api"]
    attach = state["project_team_attach_api"]
    detach = state["project_team_detach_api"]
    root, tokens, docs = (fixture[field] for field in ("root", "tokens", "documents"))
    if phase != "reference":
        producer = "reference" if phase == "candidate" else "candidate"
        links = expect_project_team_catalog(fixture["cursors"][producer], tokens["org"], docs[2:], 3)
        expect_project_team_catalog(links["previous"], tokens["team"], docs[:2], 3)
    for scope in ("team", "org", "admin"):
        expect_project_team_catalog(fixture["numeric_root"], tokens[scope], docs, 3)
    request(fixture["waiting"], 404, headers=release_bearer(state["token"]))
    expect_project_team_catalog(fixture["waiting"] + "teams/", tokens["team"], fixture["waiting_documents"], 1)
    expect_project_team_catalog(fixture["waiting"] + "teams/", attach["denied_actor"], [], 0)
    first = expect_project_team_catalog(root + "?limit=2&origin=fixture", tokens["team"], docs[:2], 3)
    assert first["previous"] is None and first["next"]
    assert parse_qs(urlsplit(first["next"]).query)["origin"] == ["fixture"]
    second = expect_project_team_catalog(first["next"], tokens["org"], docs[2:], 3)
    assert second["next"] is None
    expect_project_team_catalog(second["previous"], tokens["team"], docs[:2], 3)
    fixture["cursors"][phase] = first["next"]

    member_view = [{**doc, "isMember": doc["slug"] == attach["reference_team"]["slug"]} for doc in docs]
    expect_project_team_catalog(root, tokens["member"], member_view, 3)
    expect_project_team_catalog(root, attach["denied_actor"], [], 0)
    expect_project_team_catalog(attach["role_root"], attach["denied_actor"], [], 0)
    read_catalog_page(root, state["key_detail_api"]["member_read"], 403)
    expect_project_team_catalog(root.replace("/rest-team-catalog/", "/missing-catalog-project/"), tokens["team"], [], 0)
    foreign = f"/api/0/projects/{state['org']}/control/teams/"
    expect_project_team_catalog(foreign, tokens["member"], [], 0)
    if phase != "reference":
        expect_project_team_catalog(detach["path"] + "teams/", tokens["team"], [], 0)
    print(f"REST project team catalog in {phase} preserved documents, scope, totals and both cursor directions.")


def verify_team_member_catalog(state, phase):
    team = "shared-roster"
    if phase == "reference":
        organization = json.loads(request("/api/0/organizations/", 201, payload={
            "name": "Team Member Catalog CI",
        }))
        org = organization["slug"]
        request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": team})
        pending = json.loads(request(f"/api/0/organizations/{org}/members/", 201, payload={
            "email": "team-member-catalog-pending@example.com", "orgRole": "member",
            "teamRoles": [{"teamSlug": team}],
        }))
        assert pending["pending"]
        token = json.loads(request("/api/0/api-tokens/", 201, payload={
            "scopes": ["member:read"], "label": "Team member catalog",
        }))["token"]
    else:
        org = state["team_member_catalog"]["org"]
        token = state["team_member_catalog"]["token"]
    path = f"/api/0/teams/{org}/{team}/members/"
    rows, _, hits = read_catalog_page(path, token)
    assert hits == len(rows) == 2
    membership = [{key: row[key] for key in ("id", "email", "role", "pending", "isOwner")} for row in rows]
    if phase == "reference":
        assert membership[0]["id"] == pending["id"] and membership[0]["pending"]
        assert membership[1]["role"] == "owner" and membership[1]["isOwner"]
        state["team_member_catalog"] = {"org": org, "token": token, "membership": membership}
    else:
        assert membership == state["team_member_catalog"]["membership"]
    empty, _, empty_hits = read_catalog_page(f"/api/0/teams/{org}/absent-member-team/members/", token)
    assert empty == [] and empty_hits == 0
    print(f"Team member catalog in {phase} read both original memberships and isolated a missing team.")


def seed_team_project_catalog(state):
    attach = state["project_team_attach_api"]
    org = attach["org"]
    team = "reverse-project-catalog"
    request(f"/api/0/organizations/{org}/teams/", 201, payload={"slug": team})
    root = f"/api/0/teams/{org}/{team}/projects/"
    project_root = f"/api/0/projects/{org}/"
    projects = []
    for name, slug in (("Alpha View", "alpha-view"), ("Middle View", "middle-view"), ("Zeta View", "zeta-view")):
        request(root, 201, payload={"name": name, "slug": slug, "platform": "go"})
        projects.append(slug)

    client = session_check.Browser(base)
    member_project = projects[1]
    member_team = attach["reference_team"]["slug"]
    client.request(f"{project_root}{member_project}/teams/{member_team}/", 201, method="POST",
                   headers=release_bearer(attach["writer"]))
    token = state["token"]
    documents = []
    for slug in projects:
        document = project_rest_document(f"{project_root}{slug}/", token)
        numeric_id = document.pop("organization")["id"]
        assert document["isMember"] is True
        documents.append(document)

    control_org = json.loads(request("/api/0/organizations/", 201, payload={
        "name": "Team Project Catalog Control",
    }))["slug"]
    request(f"/api/0/organizations/{control_org}/teams/", 201, payload={"slug": team})
    control = f"/api/0/teams/{control_org}/{team}/projects/"
    request(control, 201, payload={"name": "Foreign Control", "slug": "foreign-control", "platform": "go"})
    control_doc = project_rest_document(f"/api/0/projects/{control_org}/foreign-control/", token)
    control_doc.pop("organization")
    return {"root": root, "numeric": root.replace(f"/{org}/", f"/{numeric_id}/"),
            "projects": documents, "member_project": member_project, "control": control,
            "control_project": control_doc, "cursors": {}, "team": team, "org_id": numeric_id,
            "control_org": control_org}


def expect_team_project_catalog(path, token, documents, count):
    page, links, hits = read_catalog_page(path, token)
    assert hits == count and len(page) == len(documents), (path, hits, count)
    for observed, expected in zip(page, documents):
        assert_project_rest_document(observed, expected)
    return links


def verify_team_project_catalog(state, phase):
    if phase == "reference":
        state["team_project_catalog_api"] = seed_team_project_catalog(state)
    fixture = state["team_project_catalog_api"]
    root, projects = fixture["root"], fixture["projects"]
    token = state["token"]
    member_token = state["key_detail_api"]["member_read"]
    if phase != "reference":
        producer = "reference" if phase == "candidate" else "candidate"
        links = expect_team_project_catalog(fixture["cursors"][producer], token, projects[2:], 3)
        expect_team_project_catalog(links["previous"], token, projects[:2], 3)

    first = expect_team_project_catalog(root + "?limit=2&origin=fixture", token, projects[:2], 3)
    assert first["previous"] is None and first["next"]
    assert parse_qs(urlsplit(first["next"]).query)["origin"] == ["fixture"]
    second = expect_team_project_catalog(first["next"], token, projects[2:], 3)
    assert second["next"] is None
    expect_team_project_catalog(second["previous"], token, projects[:2], 3)
    fixture["cursors"][phase] = first["next"]

    member_docs = [{**doc, "isMember": doc["slug"] == fixture["member_project"]} for doc in projects]
    expect_team_project_catalog(fixture["numeric"], member_token, member_docs, 3)
    expect_team_project_catalog(fixture["control"], token, [fixture["control_project"]], 1)
    expect_team_project_catalog(fixture["control"], member_token, [], 0)
    expect_team_project_catalog(root.replace("/reverse-project-catalog/", "/unknown-team/"), token, [], 0)
    expect_team_project_catalog("/api/0/teams/team-link-role/catalog-awaits-cleanup/projects/", token, [], 0)
    for wrong in (state["project_team_catalog_api"]["tokens"]["team"],
                  state["deploy_api"]["tokens"]["project:write"],
                  state["deploy_api"]["tokens"]["project:admin"]):
        read_catalog_page(root, wrong, 403)
    print(f"REST team project catalog in {phase} preserved name order, exact counts, scope and effective membership.")


def seed_org_project_catalog(state):
    link = state["project_team_attach_api"]
    earlier = state["team_project_catalog_api"]
    org, slug = link["org"], earlier["team"]
    team = team_identity(json.loads(request(f"/api/0/teams/{org}/{slug}/")))
    other = link["reference_team"]
    projects = [
        {**doc, "teams": [team, other] if doc["slug"] == earlier["member_project"] else [team]}
        for doc in earlier["projects"]
    ]
    control_org = earlier["control_org"]
    control_team = team_identity(json.loads(request(f"/api/0/teams/{control_org}/{slug}/")))
    return {
        "root": f"/api/0/organizations/{org}/projects/",
        "numeric": f"/api/0/organizations/{earlier['org_id']}/projects/",
        "control": f"/api/0/organizations/{control_org}/projects/",
        "control_project": {**earlier["control_project"], "teams": [control_team]},
        "projects": projects, "team": slug, "other": other["slug"], "cursors": {},
    }


def expect_org_project_catalog(path, token, documents, count):
    page, links, hits = read_catalog_page(path, token)
    assert hits == count and len(page) == len(documents), (path, hits, count)
    for observed, expected in zip(page, documents):
        assert_team_identities(observed["teams"], expected["teams"])
        assert_project_rest_document({**observed, "teams": expected["teams"]}, expected)
    return links


def verify_org_project_catalog(state, phase):
    if phase == "reference":
        state["org_project_catalog_api"] = seed_org_project_catalog(state)
    fixture = state["org_project_catalog_api"]
    root, projects = fixture["root"], fixture["projects"]
    token = state["token"]
    member_token = state["key_detail_api"]["member_read"]
    team = "team:" + fixture["team"]
    exclude = "!team:" + fixture["other"]

    if phase != "reference":
        producer = "reference" if phase == "candidate" else "candidate"
        links = expect_org_project_catalog(fixture["cursors"][producer], token, projects[2:], 3)
        expect_org_project_catalog(links["previous"], token, projects[:2], 3)
    first = expect_org_project_catalog(root + "?" + urlencode({"limit": 2, "query": team}), token, projects[:2], 3)
    assert first["previous"] is None and first["next"]
    assert parse_qs(urlsplit(first["next"]).query)["query"] == [team]
    second = expect_org_project_catalog(first["next"], token, projects[2:], 3)
    assert second["next"] is None
    expect_org_project_catalog(second["previous"], token, projects[:2], 3)
    fixture["cursors"][phase] = first["next"]

    for query, expected in (
        (f"{team} team:{fixture['other']}", projects[1:2]),
        (f"{team} {exclude}", [projects[0], projects[2]]),
        (f"other:ignored {team} !team:unknown-team", projects),
        (f"{team} {team}", projects),
        (f"{team} !{team}", []),
        ("team:", []),
    ):
        expect_org_project_catalog(root + "?" + urlencode({"query": query}), token, expected, len(expected))
    member_docs = [{**doc, "isMember": index == 1} for index, doc in enumerate(projects)]
    expect_org_project_catalog(fixture["numeric"] + "?" + urlencode({"query": team}), member_token, member_docs, 3)
    expect_org_project_catalog(fixture["control"], token, [fixture["control_project"]], 1)
    expect_org_project_catalog(fixture["control"], member_token, [], 0)
    expect_org_project_catalog("/api/0/organizations/unknown-catalog-org/projects/", token, [], 0)
    waiting = "/api/0/organizations/team-link-role/projects/?query=team%3Acatalog-awaits-cleanup"
    expect_org_project_catalog(waiting, token, [], 0)
    for wrong in (state["project_team_catalog_api"]["tokens"]["team"],
                  state["deploy_api"]["tokens"]["project:write"],
                  state["deploy_api"]["tokens"]["project:admin"]):
        read_catalog_page(root, wrong, 403)
    print(f"REST organization project catalog in {phase} preserved team filters, details, scope and cursors.")


def seed_account_project_catalog():
    actor, credentials = session_check.reference_signup(base, "isolated-project-catalog@example.com")
    outsider, outside = session_check.reference_signup(base, "empty-project-catalog@example.com")

    def issue_token(browser, scope):
        return browser.document("/api/0/api-tokens/", 201, method="POST", payload={
            "scopes": [scope], "label": f"account project catalog {scope}",
        })["token"]

    token = issue_token(actor, "project:read")
    documents = []
    memberships = (
        ("Catalog Actor First", ("Alpha Scope", "Zeta Scope")),
        ("Catalog Actor Second", ("Middle Scope",)),
    )
    for name, names in memberships:
        org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
        slug = org["slug"]
        actor.request(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "catalog-actor"})
        for project_name in names:
            project_slug = project_name.lower().replace(" ", "-")
            actor.request(f"/api/0/teams/{slug}/catalog-actor/projects/", 201, method="POST", payload={
                "name": project_name, "slug": project_slug, "platform": "go",
            })
            doc = project_rest_document(f"/api/0/projects/{slug}/{project_slug}/", token)
            assert doc["organization"]["id"] == org["id"] and doc["isMember"] is True
            documents.append(doc)
    docs = sorted(documents, key=lambda doc: doc["name"])
    assert len({doc["organization"]["id"] for doc in docs}) == 2
    return {"credentials": credentials, "outside": {"credentials": outside}, "session_cursors": {},
            "projects": docs, "token": token, "without_read": issue_token(actor, "project:write"),
            "outsider": issue_token(outsider, "project:read"), "cursors": {}}


def verify_account_project_catalog(state, phase):
    if phase == "reference":
        state["account_project_catalog_api"] = seed_account_project_catalog()
    fixture = state["account_project_catalog_api"]
    root = "/api/0/projects/"
    token, projects = fixture["token"], fixture["projects"]
    actor = sign_in_for_account_token_catalog(fixture, phase)
    outsider = sign_in_for_account_token_catalog(fixture["outside"], phase)
    org = projects[0]["organization"]
    team_root = f"/api/0/teams/{org['slug']}/catalog-actor/projects/"
    org_root = f"/api/0/organizations/{org['id']}/projects/?query=team:catalog-actor"
    for path, count in ((root, 3), (team_root, 2), (org_root, 2)):
        rows, _, total = read_catalog_page_with(actor.opener, path, {}, no_store=phase == "candidate")
        expected = read_catalog_page(path, token)[0]
        assert len(rows) == total == count
        assert rows == expected
        assert read_catalog_page_with(outsider.opener, path, {})[::2] == ([], 0)
        read_catalog_page_with(build_opener(ProxyHandler({})), path, {}, 401)
    assert actor.document(org_root.replace("team:", "!team:")) == []
    if phase != "reference":
        source = "reference" if phase == "candidate" else "candidate"
        last, links, total = read_catalog_page_with(actor.opener, fixture["session_cursors"][source], {})
        assert total == 3 and len(last) == 1
        assert_project_rest_document(last[0], projects[-1])
        before = actor.document(links["previous"])
        assert len(before) == 2
        for row, expected in zip(before, projects[:2]):
            assert_project_rest_document(row, expected)
    first_rows, links, total = read_catalog_page_with(actor.opener, root + "?limit=2", {})
    assert len(first_rows) == 2 and total == 3 and links["next"]
    fixture["session_cursors"][phase] = links["next"]
    print("ProjectListSession", phase, "verified", total, flush=True)
    if phase != "reference":
        producer = "reference" if phase == "candidate" else "candidate"
        links = expect_team_project_catalog(fixture["cursors"][producer], token, projects[2:], 3)
        expect_team_project_catalog(links["previous"], token, projects[:2], 3)
    expect_team_project_catalog(root, token, projects, 3)
    first = expect_team_project_catalog(root + "?limit=2&origin=fixture", token, projects[:2], 3)
    assert first["previous"] is None and first["next"]
    assert parse_qs(urlsplit(first["next"]).query)["origin"] == ["fixture"]
    second = expect_team_project_catalog(first["next"], token, projects[2:], 3)
    assert second["next"] is None
    expect_team_project_catalog(second["previous"], token, projects[:2], 3)
    fixture["cursors"][phase] = first["next"]

    expect_team_project_catalog(root, fixture["outsider"], [], 0)
    public_rows, _, hits = read_catalog_page(root, state["token"])
    assert public_rows and hits >= len(public_rows)
    private_orgs = {doc["organization"]["id"] for doc in projects}
    assert not (private_orgs & {doc["organization"]["id"] for doc in public_rows})
    for wrong in (fixture["without_read"], state["project_team_catalog_api"]["tokens"]["org"],
                  state["deploy_api"]["tokens"]["project:admin"]):
        read_catalog_page(root, wrong, 403)
    print(f"REST account project catalog in {phase} preserved organization documents, isolation and cursors.")


def verify_account_project_alert_preferences(state, phase):
    route = "/api/0/users/me/notifications/alerts/"
    profile = "/api/0/users/me/"
    catalog = state["account_project_catalog_api"]
    client = session_check.Browser(base)
    owner_headers = release_bearer(catalog["token"])
    other_headers = release_bearer(catalog["outsider"])
    owner, other = (client.document(profile, headers=headers) for headers in (owner_headers, other_headers))
    own_route = f"/api/0/users/{owner['id']}/notifications/alerts/"
    outside_route = f"/api/0/users/{other['id']}/notifications/alerts/"
    on, off, inherited = [project["id"] for project in catalog["projects"]]
    assert owner["id"] != other["id"] and len({on, off, inherited}) == 3

    if phase == "reference":
        assert client.document(route, headers=owner_headers) == {}
        for project, value in ((on, 1), (off, 0)):
            assert client.request(route, 204, method="PUT", payload={project: value}, headers=owner_headers)[1] == ""
        state["account_project_alert_preferences"] = {"owner": owner["id"], "other": other["id"]}
    assert state["account_project_alert_preferences"] == {"owner": owner["id"], "other": other["id"]}

    assert client.document(route, headers=owner_headers) == {on: 1, off: 0}
    assert client.document(own_route, headers=owner_headers) == {on: 1, off: 0}
    assert client.document(route, headers=other_headers) == {}
    assert client.document(outside_route, headers=other_headers) == {}
    client.request(own_route, 404, headers=other_headers)
    client.request(outside_route, 404, headers=owner_headers)
    client.request("/api/0/users/unknown/notifications/alerts/", 422, headers=owner_headers)
    client.request(route, 401)
    if phase == "candidate":
        with client.opener.open(Request(base + route, headers=owner_headers), timeout=5) as response:
            assert "no-store" in response.headers.get("Cache-Control", "")
    print(f"Project alert overrides in {phase} preserved explicit On and Off, omitted the inherited default and isolated accounts.")


def verify_account_project_alert_preference_write(state, phase):
    route = "/api/0/users/me/notifications/alerts/"
    profile = "/api/0/users/me/"
    catalog = state["account_project_catalog_api"]
    writer = state["session_fixture"]["account"]
    project = writer["project"]["id"]
    private_project = catalog["projects"][0]["id"]
    assert project != private_project
    client = session_check.Browser(base)
    owner_headers = release_bearer(writer["alert_preference_token"])
    other_headers = release_bearer(catalog["token"])
    own = client.document(profile, headers=owner_headers)["id"]
    outside = client.document(profile, headers=other_headers)["id"]
    own_route = f"/api/0/users/{own}/notifications/alerts/"
    outside_route = f"/api/0/users/{outside}/notifications/alerts/"
    other_settings = client.document(route, headers=other_headers)
    assert own != outside and project not in other_settings

    def read():
        return client.document(route, headers=owner_headers)

    def change(value, path=route):
        status, body = client.request(path, 204, method="PUT", payload={project: value}, headers=owner_headers)
        assert status == 204 and body == ""

    if phase == "reference":
        assert read() == {}
        change(1)
        assert read() == {project: 1}
        change("0", own_route)
        assert read() == {project: 0}

    if phase == "candidate":
        assert read() == {project: 0}
        change(True)
        assert read() == {project: 1}
        client.request(route, 401, method="PUT", payload={project: 1})
        client.request(outside_route, 404, method="PUT", payload={project: 1}, headers=owner_headers)
        client.request("/api/0/users/unknown/notifications/alerts/", 422, method="PUT",
                       payload={project: 1}, headers=owner_headers)
        client.request(route, 403, method="PUT", payload={project: 1}, headers={
            **owner_headers, "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        for malformed in ({}, {"invalid": 1}, {project: 2}, {project: 1, private_project: 0}):
            client.request(route, 422, method="PUT", payload=malformed, headers=owner_headers)
        client.request(route, 404, method="PUT", payload={private_project: 1}, headers=owner_headers)
        assert read() == {project: 1}
        for _ in range(2):
            change(-1, own_route)
            assert read() == {}
        change(1.0)
        assert read() == {project: 1}
        if "return_default" in writer:
            change(-1)
            assert read() == {}

    if phase == "return":
        assert read() == ({} if "return_default" in writer else {project: 1})
    assert client.document(route, headers=other_headers) == other_settings
    print(f"Project alert preference writes in {phase} preserved account boundaries and the project default contract.")


def verify_account_profile_project_alerts(state, phase):
    route = "/api/0/users/me/notifications/alerts/"
    action = "/profile/notifications/projects"
    notifications = "/profile/notifications"
    account = state["session_fixture"]["account"]
    other_project = state["account_project_catalog_api"]["projects"][0]
    project = account["project"]["id"]
    headers = release_bearer(account["alert_preference_token"])
    token_client = session_check.Browser(base)

    def preferences():
        return token_client.document(route, headers=headers)

    if phase == "reference":
        assert preferences() == {project: 0}

    if phase == "candidate":
        assert preferences() == {project: 1}
        browser = sign_in_for_account_token_catalog(account, phase)
        _, page = browser.request(notifications)
        assert account["project"]["name"] in page
        assert f'href="/projects/{project}"' in page
        assert other_project["name"] not in page and f'href="/projects/{other_project["id"]}"' not in page
        assert "Default (On)" in page

        public = session_check.Browser(base)
        fields = {"project_id": project, "preference": "0"}
        public.request(action, 401, method="POST", form=fields, headers=headers)
        public.request(action, 401, method="POST", form=fields, headers=candidate_authorization())
        browser.request(action, 403, method="POST", form=fields, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        browser.request(action, 404, method="POST", form={**fields, "project_id": other_project["id"]})
        _, invalid = browser.request(action, 422, method="POST", form={**fields, "preference": "invalid"})
        assert "Select Default, On or Off." in invalid
        assert preferences() == {project: 1}

        for value in (0, -1, 1):
            _, saved = browser.request(action, method="POST", form={**fields, "preference": value})
            assert "Project alert preference saved." in saved
            assert f'name="preference" value="{value}" aria-pressed="true"' in saved
            assert preferences() == ({} if value == -1 else {project: value})
        assert 'name="preference" value="1" aria-pressed="true"' in browser.request(notifications)[1]

    if phase == "return":
        assert preferences() == {project: 1}
    print(f"Profile project alert choices in {phase} preserved the visible scope and explicit or inherited preference.")


def scoped_created_project(state, root, org, team, payload, write_token, expected_slug, member, rate):
    client = session_check.Browser(base)
    document = client.document(root, 201, method="POST", payload=payload, headers=release_bearer(write_token))
    return check_created_project(state, org, team, payload, document, expected_slug, member, rate)


def check_created_project(state, org, team, payload, document, expected_slug, member, rate):
    assert document["name"] == payload["name"] and document["slug"] == expected_slug
    assert document["platform"] == payload.get("platform") and document["eventThrottleRate"] == rate
    assert document["isMember"] is member and document["firstEvent"] is None and "organization" not in document
    detail = f"/api/0/projects/{org}/{expected_slug}/"
    get_document = project_rest_document(detail, state["token"])
    get_document.pop("organization")
    assert_project_rest_document(document, {**get_document, "isMember": member})
    keys = json.loads(request(detail + "keys/", headers=release_bearer(state["token"])))
    assert len(keys) == 1 and keys[0]["projectID"] == int(document["id"])
    assert urlsplit(keys[0]["dsn"]["public"]).path == "/" + document["id"]
    return {"id": document["id"], "slug": expected_slug, "org": org, "team": team, "detail": detail,
            "dsn": keys[0]["dsn"]["public"], "security_url": keys[0]["dsn"]["security"],
            "document": get_document, "events": []}


def verify_scoped_created_project(state, fixture, phase):
    token = state["token"]
    current = project_rest_document(fixture["detail"], token)
    current.pop("organization")
    assert (current["firstEvent"] is not None) == bool(fixture["events"])
    assert_project_rest_document(current, {**fixture["document"], "firstEvent": current["firstEvent"]})
    keys = json.loads(request(fixture["detail"] + "keys/", headers=release_bearer(token)))
    assert [key["dsn"]["public"] for key in keys] == [fixture["dsn"]]
    teams, _, count = read_catalog_page(fixture["detail"] + "teams/", token)
    assert count == 1 and [team["slug"] for team in teams] == [fixture["team"]]
    for transport, event_id, marker in fixture["events"]:
        if phase == "candidate":
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
        else:
            assert read_wire_capture_reference({**state, "org": fixture["org"]}, fixture, transport, event_id, marker) == event_id


def verify_team_project_create(state, phase, member=None):
    if phase == "reference":
        state["team_project_create_api"] = {"projects": [], "role_projects": [], "name_projects": []}
    fixtures = state["team_project_create_api"]
    for old in fixtures["projects"] + fixtures["role_projects"] + fixtures["name_projects"]:
        verify_scoped_created_project(state, old, phase)
    sessions = fixtures.setdefault("session_projects", [])
    for project in sessions:
        verify_scoped_created_project(state, project, phase)
        print("ProjectSession read", phase, project["slug"], project["events"][0][1], flush=True)
    if phase == "return":
        recent = fixtures["projects"][-1]
        record_project_api_event({**state, "org": recent["org"]}, recent, phase, "rest-project-returned-dsn")
        for item in fixtures["projects"]:
            verify_wire_capture_totals({**state, "org": item["org"]}, item, phase)
        print("GlitchTip read REST-created projects, both sets of occurrences and the original DSNs after switching back.")
        return

    attached = state["project_team_attach_api"]
    org, team = attached["org"], attached["initial"]["slug"]
    root = f"/api/0/teams/{org}/{team}/projects/"
    role_org, role_team = "team-link-role", attached["role_base"]["slug"]
    role_root = f"/api/0/teams/{role_org}/{role_team}/projects/"
    tokens = state["deploy_api"]["tokens"]
    writer = tokens["project:write" if phase == "reference" else "project:admin"]
    member_writer = tokens["member-project:write"]
    client = session_check.Browser(base)
    payload = {"name": "Café REST Create", "slug": "Ignored_Mixed", "platform": "python", "eventThrottleRate": "0"}
    client.request(root, 403, method="POST", headers=release_bearer(state["token"]), payload=payload)
    client.request(root, 403, method="POST", headers=release_bearer(member_writer), payload=payload)
    client.request(f"/api/0/teams/{state['org']}/backend/projects/", 404, method="POST",
                   headers=release_bearer(member_writer), payload=payload)
    missing = root.replace(f"/{team}/", "/missing-project-team/")
    client.request(missing, 404, method="POST", headers=release_bearer(writer), payload=payload)
    client.request(root, 422, method="POST", headers=release_bearer(writer), payload={"slug": "missing-name"})
    expected = "cafe-rest-create" if phase == "reference" else "cafe-rest-create-2"
    item = scoped_created_project(state, root, org, team, payload, writer, expected, True, 0)
    fixtures["projects"].append(item)
    record_project_api_event({**state, "org": org}, item, phase, f"rest-project-{phase}-new-dsn")
    if phase == "candidate":
        prior = fixtures["projects"][0]
        record_project_api_event({**state, "org": org}, prior, phase, "rest-project-candidate-original-dsn")
    for project in fixtures["projects"]:
        verify_wire_capture_totals({**state, "org": org}, project, phase)

    session_payload = {"name": "Session " + phase, "platform": "go"}
    if phase == "reference":
        created = json.loads(request(root, 201, payload=session_payload))
    else:
        owner = sign_in_for_account_token_catalog({"credentials": {
            "email": "reference@example.com", "password": (run / "admin-password").read_text().strip(),
        }}, phase)
        member = sign_in_for_account_token_catalog({"credentials": {
            "email": "deployment-member@example.com", "password": (scratch / "deploy-member-password").read_text().strip(),
        }}, phase)
        owner.request(root, 403, method="POST", payload=session_payload, headers={"Origin": "https://other.invalid"})
        created = owner.document(root, 201, method="POST", payload=session_payload)
    session_project = check_created_project(state, org, team, session_payload, created, "session-" + phase, True, 0)
    record_project_api_event({**state, "org": org}, session_project, phase, "session-created-" + phase)
    sessions.append(session_project)
    member.request(root, 403, method="POST", payload=session_payload)
    member.request(f"/api/0/teams/{state['org']}/backend/projects/", 404, method="POST", payload=session_payload)
    client.request(root, 403, method="POST", payload=session_payload)
    print("ProjectSession created", phase, session_project["slug"], session_project["events"][0][1], flush=True)

    if phase == "candidate":
        action = f"/organizations/{org}/projects/new"
        _, page = owner.request("/?organization=" + org)
        assert f'action="{action}"' in page
        assert f'<option value="{attached["initial"]["id"]}">' in page
        assert "role-base-team" not in page
        assert action not in member.request("/?organization=" + org)[1]
        form = {"team_id": attached["initial"]["id"], "name": "Portal Browser", "platform": "go"}
        member.request(action, 404, method="POST", form=form)
        owner.request(action, 403, method="POST", form=form, headers={"Origin": "https://other.invalid"})
        owner.request(action, 404, method="POST", form={**form, "team_id": attached["role_base"]["id"]})
        owner.request(action, 422, method="POST", form={**form, "name": "x" * 65})
        owner.request(f"/api/0/projects/{org}/portal-browser/", 404)
        _, detail_page = owner.request(action, method="POST", form=form)
        assert "Portal Browser" in detail_page
        detail = owner.document(f"/api/0/projects/{org}/portal-browser/")
        detail.pop("organization")
        portal_project = check_created_project(state, org, team, form, detail, "portal-browser", True, 0)
        record_project_api_event({**state, "org": org}, portal_project, phase, "portal-browser-created")
        sessions.append(portal_project)
        print("PortalProject candidate", portal_project["id"], portal_project["events"][0][1], flush=True)

    role_payload = {"name": "New", "slug": None, "platform": None, "event_throttle_rate": 23}
    role_slug = "new-1" if phase == "reference" else "new-1-2"
    role_fixture = scoped_created_project(state, role_root, role_org, role_team, role_payload,
                                          member_writer, role_slug, False, 23)
    fixtures["role_projects"].append(role_fixture)
    first_phase = phase == "reference"
    for name, slug in (
        ("日本語" if first_phase else "東京", "-2" if first_phase else "-3"),
        ("A" * 64, "a" * 50 if first_phase else "a" * 48 + "-2"),
    ):
        name_fixture = scoped_created_project(state, root, org, team, {"name": name}, writer, slug, True, 0)
        fixtures["name_projects"].append(name_fixture)

    if phase == "candidate":
        for invalid_rate in (None, 101):
            client.request(root, 422, method="POST", headers=release_bearer(writer), payload={
                "name": "Create Scope Rejected", "eventThrottleRate": invalid_rate,
            })
        request(f"/api/0/projects/{org}/create-scope-rejected/", 404, headers=release_bearer(state["token"]))
    print(f"REST project create in {phase} generated slugs, roles, a team link and one working initial DSN.")


def seed_project_delete_targets(state, prefix):
    attached = state["project_team_attach_api"]
    org, team = attached["org"], attached["initial"]["slug"]
    root = f"/api/0/teams/{org}/{team}/projects/"
    writer = state["deploy_api"]["tokens"]["project:write"]
    projects = {}
    for kind in ("reference", "candidate", "control"):
        slug = f"{prefix}-{kind}"
        fixture = scoped_created_project(state, root, org, team, {"name": slug}, writer, slug, True, 0)
        record_project_api_event({**state, "org": org}, fixture, "reference", f"{prefix}-before-{kind}")
        projects[kind] = fixture
    return projects


def seed_project_delete(state):
    projects = seed_project_delete_targets(state, "delete-fixture")
    member = login_comment_author()
    projects["member_admin"] = member.document("/api/0/api-tokens/", 201, method="POST", payload={
        "scopes": ["project:admin"], "label": "project delete role ceiling",
    })["token"]
    return projects


def verify_project_delete_visibility(state, fixture, phase, *, cleaned, pending=False):
    token = state["token"]
    request(fixture["detail"], 404, headers=release_bearer(token))
    keys, _, count = read_catalog_page(fixture["detail"] + "keys/", token)
    assert keys == [] and count == 0
    filter_path = f"/api/0/teams/{fixture['org']}/{fixture['team']}/projects/"
    projects, _, _ = read_catalog_page(filter_path, token)
    assert fixture["id"] not in {project["id"] for project in projects}
    if phase == "candidate":
        request(f"/projects/{fixture['id']}", 404, headers=candidate_authorization())

    if cleaned:
        for _ in range(35):
            teams, _, count = read_catalog_page(fixture["detail"] + "teams/", token)
            if not teams:
                assert count == 0
                break
            time.sleep(1)
        else:
            raise AssertionError("GlitchTip did not complete the requested project cleanup.")
        event_id = fixture["events"][0][1]
        request(fixture["detail"] + f"events/{event_id}/", 404, headers=release_bearer(token))
    else:
        teams, _, count = read_catalog_page(fixture["detail"] + "teams/", token)
        if pending:
            assert count == 1 and [team["slug"] for team in teams] == [fixture["team"]]
        else:
            assert teams == [] and count == 0
    rejected_key(fixture["dsn"])


def verify_session_delete(state, phase, owner, member):
    if phase == "reference":
        state["session_delete"] = seed_project_delete_targets(state, "session-delete")
    fixtures = state["session_delete"]
    control = fixtures["control"]
    scoped = {**state, "org": control["org"]}
    verify_scoped_created_project(state, control, phase)
    if phase != "reference":
        verify_project_delete_visibility(state, fixtures["reference"], phase, cleaned=phase == "return")
        record_project_api_event(scoped, control, phase, "session-delete-control-" + phase)
    if phase == "return":
        verify_project_delete_visibility(state, fixtures["candidate"], phase, cleaned=True)
    else:
        target = fixtures[phase]
        path = target["detail"]
        member.request(path, 403, method="DELETE")
        session_check.Browser(base).request(path, 403, method="DELETE")
        if phase == "candidate":
            owner.request(path, 403, method="DELETE", headers={"Origin": "https://other.invalid"})
        assert str(owner.document(path)["id"]) == str(target["id"])
        owner.request(path, 204, method="DELETE")
        owner.request(path, 404)
        owner.request(path, 404, method="DELETE")
        verify_project_delete_visibility(state, target, phase, cleaned=phase == "reference", pending=phase == "candidate")
    assert str(owner.document(control["detail"])["id"]) == str(control["id"])
    verify_wire_capture_totals(scoped, control, phase)
    print("SessionDelete", phase, "control", [e[1] for e in control["events"]], flush=True)


def verify_project_delete(state, phase):
    if phase == "reference":
        state["project_delete_api"] = seed_project_delete(state)
    fixtures = state["project_delete_api"]
    control = fixtures["control"]
    verify_scoped_created_project(state, control, phase)
    scoped = {**state, "org": control["org"]}
    if phase == "return":
        verify_project_delete_visibility(state, fixtures["reference"], phase, cleaned=True)
        verify_project_delete_visibility(state, fixtures["candidate"], phase, cleaned=True)
        record_project_api_event(scoped, control, phase, "delete-control-return")
        verify_wire_capture_totals(scoped, control, phase)
        print("GlitchTip completed cleanup for the candidate-deleted project and retained the control DSN and its captures.")
        return
    if phase == "candidate":
        verify_project_delete_visibility(state, fixtures["reference"], phase, cleaned=False)
        record_project_api_event(scoped, control, phase, "delete-control-candidate")
    fixture = fixtures[phase]
    verify_scoped_created_project(state, fixture, phase)
    tokens = state["deploy_api"]["tokens"]
    client = session_check.Browser(base)
    path = fixture["detail"]
    for denied in (state["token"], tokens["project:write"], fixtures["member_admin"]):
        client.request(path, 403, method="DELETE", headers=release_bearer(denied))
    verify_scoped_created_project(state, fixture, phase)
    admin = release_bearer(tokens["project:admin"])
    if phase == "candidate":
        def delete_once():
            return session_check.Browser(base).request(path, (204, 404), method="DELETE", headers=admin)[0]

        with ThreadPoolExecutor(max_workers=2) as executor:
            attempts = [executor.submit(delete_once) for _ in range(2)]
            assert sorted(attempt.result() for attempt in attempts) == [204, 404]
    else:
        client.request(path, 204, method="DELETE", headers=admin)
    client.request(path, 404, method="DELETE", headers=admin)
    verify_project_delete_visibility(state, fixture, phase, cleaned=(phase == "reference"), pending=(phase == "candidate"))
    verify_wire_capture_totals(scoped, control, phase)
    print(f"REST project delete in {phase} hid only the target and kept the control DSN and historical capture.")


def apply_reference_portal_settings(state, fixture):
    headers = release_bearer(state["deploy_api"]["tokens"]["project:write"])
    client = session_check.Browser(base)
    name = {"name": "Reference Portal Settings"}
    client.request(fixture["detail"], method="PUT", headers=headers, payload=name)
    client.request(fixture["detail"], method="PUT", headers=headers, payload={**name, "platform": "python"})


def apply_candidate_portal_settings(state, fixture):
    root = f"/projects/{fixture['id']}"
    path = root + "/settings"
    headers = candidate_authorization()
    client = session_check.Browser(base)
    _, project_page = client.request(root, headers=headers)
    assert f'href="{path}"' in project_page
    _, settings = client.request(path, headers=headers)
    assert 'value="Reference Portal Settings"' in settings and 'value="python"' in settings

    viewer = session_check.Browser(base)
    viewer.request("/login", method="POST", form={
        "identity": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    _, page = viewer.request(root)
    assert f'href="{path}"' not in page
    viewer.request(path, 403)
    viewer.request(path, 403, method="POST", form={"name": "Unexpected write", "platform": "go"})

    _, invalid = client.request(path, 422, method="POST", headers=headers, form={"name": " ", "platform": "node"})
    assert "Enter a project name" in invalid and 'aria-invalid="true"' in invalid and 'value="node"' in invalid
    current = project_rest_document(fixture["detail"], state["token"])
    assert current["name"] == "Reference Portal Settings" and current["platform"] == "python"
    _, changed = client.request(path, method="POST", headers=headers, form={
        "name": "Candidate Portal Settings", "platform": "node",
    })
    assert "<h1>Candidate Portal Settings</h1>" in changed and " · node" in changed
    assert fixture["dsn"] in html.unescape(changed)


def verify_project_portal_metadata(state, phase):
    token = state["token"]
    if phase == "reference":
        attached = state["project_team_attach_api"]
        org, team = attached["org"], attached["initial"]["slug"]
        root = f"/api/0/teams/{org}/{team}/projects/"
        fixture = scoped_created_project(
            state, root, org, team, {"name": "Portal Metadata Fixture", "platform": "go"},
            state["deploy_api"]["tokens"]["project:write"], "portal-metadata-fixture", True, 0,
        )
        state["project_portal_metadata"] = fixture
        record_project_api_event({**state, "org": org}, fixture, phase, "portal-metadata-first")
    fixture = state["project_portal_metadata"]
    scoped = {**state, "org": fixture["org"]}
    verify_scoped_created_project(state, fixture, phase)
    if phase == "return":
        verify_wire_capture_totals(scoped, fixture, phase)
        print("GlitchTip read the portal settings and both event IDs after the switch back.")
        return
    before = project_rest_document(fixture["detail"], token)
    if phase == "reference":
        apply_reference_portal_settings(state, fixture)
        name, platform = "Reference Portal Settings", "python"
    else:
        apply_candidate_portal_settings(state, fixture)
        name, platform = "Candidate Portal Settings", "node"
    after = project_rest_document(fixture["detail"], token)
    assert_project_rest_document(after, {**before, "name": name, "platform": platform})
    after.pop("organization")
    fixture["document"] = after
    if phase == "candidate":
        record_project_api_event(scoped, fixture, phase, "portal-metadata-after")
    verify_scoped_created_project(state, fixture, phase)
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"Project settings in {phase} preserved project identity, team, DSN and historical events.")


def apply_reference_portal_team_link(state, fixture):
    target = fixture["reference_team"]["slug"]
    session_check.Browser(base).request(fixture["detail"] + f"teams/{target}/", 201, method="POST",
                                       headers=release_bearer(state["project_team_attach_api"]["writer"]))


def apply_candidate_portal_team_link(state, fixture):
    root = f"/projects/{fixture['id']}"
    path = root + "/teams"
    headers = candidate_authorization()
    client = session_check.Browser(base)
    _, project_page = client.request(root, headers=headers)
    assert f'href="{path}"' in project_page
    _, page = client.request(path, headers=headers)
    assert "<h1>Project teams</h1>" in page
    for expected in (fixture["team"], fixture["reference_team"]["slug"]):
        assert f">{expected}<" in page
    target = fixture["candidate_team"]
    assert f'<option value="{target["id"]}">{target["slug"]}</option>' in page
    assert "portal-role-available" not in page

    role_path = f"/projects/{fixture['role_project']}/teams"
    _, limited = client.request(role_path, headers=headers)
    assert ">portal-role-linked<" in limited and "Managers and owners can link a team." in limited
    assert "Link team" not in limited and "portal-role-available" not in limited
    denied = {"team_id": fixture["foreign_team"]}
    client.request(role_path, 403, method="POST", headers=headers, form=denied)
    client.request(path, 404, method="POST", headers=headers, form=denied)
    viewer = session_check.Browser(base)
    viewer.request("/login", method="POST", form={
        "identity": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    viewer.request(path, 403)
    viewer.request(path, 403, method="POST", form={"team_id": target["id"]})

    for _ in range(2):
        _, changed = client.request(path, method="POST", headers=headers, form={"team_id": target["id"]})
        assert changed.count(f">{target['slug']}<") == 1
        assert f'<option value="{target["id"]}">' not in changed
    _, body = client.request(root, headers=headers)
    assert fixture["dsn"] in html.unescape(body)


def verify_project_portal_team_link(state, phase):
    attached = state["project_team_attach_api"]
    token = state["token"]
    if phase == "reference":
        org, team = attached["org"], attached["initial"]["slug"]
        root = f"/api/0/teams/{org}/{team}/projects/"
        fixture = scoped_created_project(
            state, root, org, team, {"name": "Portal Team Fixture", "platform": "go"},
            state["deploy_api"]["tokens"]["project:write"], "portal-team-fixture", True, 0,
        )
        role_doc = project_rest_document("/api/0/projects/portal-team-role/portal-role-project/", token)
        other = json.loads(request("/api/0/teams/portal-team-role/portal-role-available/"))
        fixture.update(reference_team=attached["reference_team"], candidate_team=attached["candidate_team"],
                       role_project=role_doc["id"], foreign_team=other["id"])
        state["project_portal_team_link"] = fixture
        record_project_api_event({**state, "org": org}, fixture, phase, "portal-team-first")
    fixture = state["project_portal_team_link"]
    scoped = {**state, "org": fixture["org"]}
    expected = [attached["initial"], fixture["reference_team"]]
    if phase != "reference":
        teams, _, hits = read_catalog_page(fixture["detail"] + "teams/", token)
        expected_before = expected + ([fixture["candidate_team"]] if phase == "return" else [])
        assert hits == len(expected_before)
        assert_team_identities([team_identity(team) for team in teams], expected_before)
        for transport, event_id, marker in fixture["events"]:
            if phase == "candidate":
                assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
            else:
                assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
    if phase == "reference":
        apply_reference_portal_team_link(state, fixture)
    elif phase == "candidate":
        apply_candidate_portal_team_link(state, fixture)
        record_project_api_event(scoped, fixture, phase, "portal-team-after")
    if phase != "reference":
        expected.append(fixture["candidate_team"])
    teams, _, hits = read_catalog_page(fixture["detail"] + "teams/", token)
    assert hits == len(expected)
    assert_team_identities([team_identity(team) for team in teams], expected)
    current = project_rest_document(fixture["detail"], token)
    assert current.pop("organization")["slug"] == fixture["org"]
    assert_project_rest_document(current, {**fixture["document"], "firstEvent": current["firstEvent"]})
    keys = json.loads(request(fixture["detail"] + "keys/", headers=release_bearer(token)))
    assert [key["dsn"]["public"] for key in keys] == [fixture["dsn"]]
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"Portal team link in {phase} preserved project identity, linked teams, original DSN and both captures.")


def apply_reference_portal_team_unlink(state, fixture):
    target = fixture["remove_reference"]["slug"]
    session_check.Browser(base).request(fixture["detail"] + f"teams/{target}/", 200, method="DELETE",
                                       headers=release_bearer(state["project_team_attach_api"]["writer"]))


def apply_candidate_portal_team_unlink(state, fixture):
    root = f"/projects/{fixture['id']}"
    path = root + "/teams"
    team = fixture["remove_candidate"]
    action = path + f"/{team['id']}/unlink"
    absent = path + f"/{fixture['remove_reference']['id']}/unlink"
    headers = candidate_authorization()
    client = session_check.Browser(base)
    _, page = client.request(path, headers=headers)
    assert f'href="{action}"' in page and f'href="{absent}"' not in page
    _, confirmation = client.request(action, headers=headers)
    assert re.search(r'<h1(?:\s[^>]*)?>Unlink team</h1>', confirmation) and fixture["document"]["name"] in confirmation
    assert team["slug"] in confirmation and f'href="{path}">Cancel</a>' in confirmation
    _, after_cancel = client.request(path, headers=headers)
    assert f'href="{action}"' in after_cancel
    client.request(absent, 404, headers=headers)

    role_project = state["project_portal_team_link"]["role_project"]
    roles, _, count = read_catalog_page("/api/0/projects/portal-team-role/portal-role-project/teams/", state["token"])
    assert count == 1
    role_action = f"/projects/{role_project}/teams/{roles[0]['id']}/unlink"
    client.request(role_action, 403, headers=headers)
    client.request(role_action, 403, method="POST", headers=headers, form={})
    viewer = session_check.Browser(base)
    viewer.request("/login", method="POST", form={
        "identity": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    viewer.request(action, 403)
    viewer.request(action, 403, method="POST", form={})

    _, changed = client.request(action, method="POST", headers=headers, form={})
    assert "No teams are linked to this project." in changed and f'href="{action}"' not in changed
    client.request(action, 404, method="POST", headers=headers, form={})
    _, project_page = client.request(root, headers=headers)
    assert fixture["dsn"] in html.unescape(project_page)


def verify_project_portal_team_unlink(state, phase):
    attached = state["project_team_attach_api"]
    token = state["token"]
    member_read = state["key_detail_api"]["member_read"]
    if phase == "reference":
        org = attached["org"]
        reference_team = attached["candidate_team"]
        retained_team = attached["reference_team"]
        root = f"/api/0/teams/{org}/{retained_team['slug']}/projects/"
        fixture = scoped_created_project(
            state, root, org, retained_team["slug"], {"name": "Portal Unlink Fixture", "platform": "go"},
            state["deploy_api"]["tokens"]["project:write"], "portal-unlink-fixture", True, 0,
        )
        fixture.update(remove_reference=reference_team, remove_candidate=retained_team)
        session_check.Browser(base).request(fixture["detail"] + "teams/" + reference_team["slug"] + "/", 201,
                                           method="POST", headers=release_bearer(attached["writer"]))
        state["project_portal_team_unlink"] = fixture
        record_project_api_event({**state, "org": org}, fixture, phase, "portal-unlink-first")
    fixture = state["project_portal_team_unlink"]
    scoped = {**state, "org": fixture["org"]}
    if phase == "reference":
        apply_reference_portal_team_unlink(state, fixture)
    elif phase == "candidate":
        teams, _, hits = read_catalog_page(fixture["detail"] + "teams/", token)
        assert hits == 1 and [team_identity(team) for team in teams] == [fixture["remove_candidate"]]
        assert project_rest_document(fixture["detail"], member_read)["isMember"] is True
        apply_candidate_portal_team_unlink(state, fixture)
        record_project_api_event(scoped, fixture, phase, "portal-unlink-after")
    expected = [fixture["remove_candidate"]] if phase == "reference" else []
    teams, _, hits = read_catalog_page(fixture["detail"] + "teams/", token)
    assert hits == len(expected) and [team_identity(team) for team in teams] == expected
    current = project_rest_document(fixture["detail"], token)
    assert current.pop("organization")["slug"] == fixture["org"]
    still_member = phase == "reference"
    assert_project_rest_document(current, {**fixture["document"], "firstEvent": current["firstEvent"],
                                          "isMember": still_member})
    assert project_rest_document(fixture["detail"], member_read)["isMember"] is still_member
    keys = json.loads(request(fixture["detail"] + "keys/", headers=release_bearer(token)))
    assert [key["dsn"]["public"] for key in keys] == [fixture["dsn"]]
    for transport, event_id, marker in fixture["events"]:
        if phase == "candidate":
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
        else:
            assert read_wire_capture_reference(scoped, fixture, transport, event_id, marker) == event_id
    verify_wire_capture_totals(scoped, fixture, phase)
    print(f"Portal team unlink in {phase} preserved the project, original DSN and captures as team membership changed.")


def apply_reference_portal_project_delete(state, fixture):
    admin = release_bearer(state["deploy_api"]["tokens"]["project:admin"])
    session_check.Browser(base).request(fixture["detail"], 204, method="DELETE", headers=admin)


def apply_candidate_portal_project_delete(state, fixture):
    root = f"/projects/{fixture['id']}"
    settings = root + "/settings"
    action = root + "/delete"
    headers = candidate_authorization()
    client = session_check.Browser(base)
    _, page = client.request(settings, headers=headers)
    assert f'href="{action}"' in page
    _, confirmation = client.request(action, headers=headers)
    assert re.search(r'<h1(?:\s[^>]*)?>Delete project</h1>', confirmation)
    assert fixture["document"]["name"] in confirmation and f'href="{settings}">Cancel</a>' in confirmation
    _, after_cancel = client.request(settings, headers=headers)
    assert f'href="{action}"' in after_cancel
    _, project_page = client.request(root, headers=headers)
    assert fixture["dsn"] in html.unescape(project_page)

    role_doc = project_rest_document("/api/0/projects/portal-delete-role/portal-delete-role-project/", state["token"])
    denied = f"/projects/{role_doc['id']}/delete"
    client.request(denied, 403, headers=headers)
    client.request(denied, 403, method="POST", headers=headers, form={})
    viewer = session_check.Browser(base)
    viewer.request("/login", method="POST", form={
        "identity": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    })
    viewer.request(action, 403)
    viewer.request(action, 403, method="POST", form={})

    _, projects = client.request(action, method="POST", headers=headers, form={})
    assert f'href="{root}"' not in projects
    control_id = state["project_portal_delete"]["control"]["id"]
    assert f'href="/projects/{control_id}"' in projects
    client.request(action, 404, method="POST", headers=headers, form={})
    assert project_rest_document("/api/0/projects/portal-delete-role/portal-delete-role-project/", state["token"]) == role_doc


def verify_project_portal_delete(state, phase):
    if phase == "reference":
        state["project_portal_delete"] = seed_project_delete_targets(state, "portal-delete-fixture")
    fixtures = state["project_portal_delete"]
    control = fixtures["control"]
    verify_scoped_created_project(state, control, phase)
    scoped = {**state, "org": control["org"]}
    if phase == "return":
        for target in ("reference", "candidate"):
            verify_project_delete_visibility(state, fixtures[target], phase, cleaned=True)
        record_project_api_event(scoped, control, phase, "portal-delete-control-return")
    else:
        fixture = fixtures[phase]
        verify_scoped_created_project(state, fixture, phase)
        if phase == "reference":
            apply_reference_portal_project_delete(state, fixture)
        else:
            verify_project_delete_visibility(state, fixtures["reference"], phase, cleaned=False)
            apply_candidate_portal_project_delete(state, fixture)
            record_project_api_event(scoped, control, phase, "portal-delete-control-candidate")
        verify_project_delete_visibility(state, fixture, phase, cleaned=(phase == "reference"),
                                         pending=(phase == "candidate"))
    verify_scoped_created_project(state, control, phase)
    verify_wire_capture_totals(scoped, control, phase)
    print(f"Project removal from the portal in {phase} preserved the control DSN, captures and scope.")


def account_token_metadata(entry):
    assert set(entry) == {"id", "label", "created", "scopes", "token"}
    value = entry["token"]
    assert re.fullmatch(r"[0-9a-f]{64}", value) is not None, "Invalid local token shape"
    return {"id": entry["id"], "label": entry["label"], "created": entry["created"],
            "scopes": entry["scopes"], "digest": sha256(value.encode()).hexdigest()}


def seed_account_token_catalog():
    def seed(email, specifications):
        browser, credentials = session_check.reference_signup(base, email)
        tokens = []
        for label, scopes in specifications:
            item = browser.document("/api/0/api-tokens/", 201, method="POST", payload={"label": label, "scopes": scopes})
            tokens.append(account_token_metadata(item))
        return {"credentials": credentials, "tokens": list(reversed(tokens))}

    first = seed("api-token-list-first@example.com", [
        ("First reader", ["event:read"]),
        ("Project release", ["project:releases", "project:admin"]),
        ("Combined read", ["org:read", "team:read", "project:read"]),
    ])
    second = seed("api-token-list-second@example.com", [("Separate account", ["member:write"])])
    empty = seed("api-token-list-empty@example.com", [])
    return {"first": first, "second": second, "empty": empty, "cursors": {}}


def sign_in_for_account_token_catalog(account, phase):
    client = session_check.Browser(base)
    credentials = account["credentials"]
    if phase == "candidate":
        client.request("/login", method="POST", form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        client.request(session_check.SESSION_API, 401)
        client.request("/_allauth/browser/v1/auth/login", method="POST", payload=credentials)
    return client


def expect_account_token_page(client, path, expected, count, phase, headers=None):
    rows, links, hits = read_catalog_page_with(client.opener, path, headers or {}, no_store=(phase == "candidate"))
    assert hits == count and len(rows) == len(expected)
    assert [account_token_metadata(row) for row in rows] == expected, "Token descriptors or digests changed"
    return rows, links


def verify_account_token_catalog(state, phase):
    if phase == "reference":
        state["account_token_catalog"] = seed_account_token_catalog()
    fixture = state["account_token_catalog"]
    root = "/api/0/api-tokens/"
    first = sign_in_for_account_token_catalog(fixture["first"], phase)
    second = sign_in_for_account_token_catalog(fixture["second"], phase)
    empty = sign_in_for_account_token_catalog(fixture["empty"], phase)
    tokens = fixture["first"]["tokens"]
    if phase != "reference":
        producer = "reference" if phase == "candidate" else "candidate"
        _, links = expect_account_token_page(first, fixture["cursors"][producer], tokens[2:], 3, phase)
        expect_account_token_page(first, links["previous"], tokens[:2], 3, phase)

    rows, head = expect_account_token_page(first, root + "?limit=2&origin=fixture", tokens[:2], 3, phase)
    assert head["previous"] is None and head["next"]
    assert parse_qs(urlsplit(head["next"]).query)["origin"] == ["fixture"]
    _, tail = expect_account_token_page(first, head["next"], tokens[2:], 3, phase)
    assert tail["next"] is None
    expect_account_token_page(first, tail["previous"], tokens[:2], 3, phase)
    fixture["cursors"][phase] = head["next"]

    foreign_bearer = release_bearer(rows[0]["token"])
    expect_account_token_page(second, root, fixture["second"]["tokens"], 1, phase, foreign_bearer)
    _, empty_links = expect_account_token_page(empty, root, [], 0, phase)
    assert empty_links["previous"] is None and empty_links["next"] is None
    anonymous = session_check.Browser(base)
    anonymous.request(root, 401)
    anonymous.request(root, 401, headers=foreign_bearer)
    if phase == "candidate":
        anonymous.request(root, 401, headers=candidate_authorization())
        first.request(root + "?cursor=invalid", 422)
        first.request(root + "?limit=invalid", 422)
        first.request("/logout", method="POST", form={})
    else:
        session_check.reference_logout(first)
    first.request(root, 401)
    print(f"API token catalogue in {phase} preserved account isolation, cursor exchange and exact token digests.")
    return empty



def verify_account_token_creation(state, phase, other):
    root = "/api/0/api-tokens/"
    account = state["session_fixture"]["account"]
    owner = sign_in_for_account_token_catalog(account, phase)
    own_project = f"/api/0/projects/{account['org']}/{account['project']['slug']}/"
    foreign_project = state.get("token_create_foreign_project",
                                f"/api/0/projects/{state['org']}/synthetic-backend/")
    rows, _, _ = read_catalog_page_with(owner.opener, root, {}, no_store=(phase == "candidate"))
    if phase == "reference":
        state["account_token_creation"] = {
            "baseline": [account_token_metadata(row) for row in rows], "created": [],
        }
    fixture = state["account_token_creation"]
    public = session_check.Browser(base)
    if phase != "candidate":
        public.request(session_check.SESSION_API, 401)

    def verify_catalog():
        records, _, hits = read_catalog_page_with(owner.opener, root, {}, no_store=(phase == "candidate"))
        expected = fixture["baseline"] + fixture["created"]
        assert hits == len(expected)
        assert {row["id"]: account_token_metadata(row) for row in records} == {
            row["id"]: row for row in expected
        }, "Owner token set or digest changed"
        created = {row["id"] for row in fixture["created"]}
        for record in records:
            if record["id"] not in created:
                continue
            headers = release_bearer(record["token"])
            if "project:read" in record["scopes"]:
                project = public.document(own_project, headers=headers)
                assert str(project["id"]) == str(account["project"]["id"])
                public.request(foreign_project, 404, headers=headers)
            else:
                public.request(own_project, 403, headers=headers)
        expect_account_token_page(other, root, [], 0, phase)

    verify_catalog()
    if phase != "return":
        label = f"Own project reader ({phase})"
        payload = {"label": label, "scopes": ["org:read", "project:read", "project:read"]}
        read = owner.document(root, 201, method="POST", payload=payload)
        assert read["label"] == label and read["scopes"] == ["project:read", "org:read"]
        public.request(root, 401, method="POST", payload=payload)
        public.request(root, 401, method="POST", payload=payload, headers=release_bearer(read["token"]))
        if phase == "candidate":
            public.request(root, 401, method="POST", payload=payload, headers=candidate_authorization())
            owner.request(root, 403, method="POST", payload=payload,
                          headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
            owner.request(root, 415, method="POST", form={"label": label, "scopes": "1"})
        mask = owner.document(root, 201, method="POST", payload={"label": None, "scopes": 1})
        assert mask["label"] == "" and mask["scopes"] == ["project:read"]
        empty = owner.document(root, 201, method="POST", payload={"scopes": []})
        assert empty["label"] == "" and empty["scopes"] == []
        fixture["created"].extend(account_token_metadata(record) for record in (read, mask, empty))
        for invalid in ({"scopes": ["no-such-scope"]}, {"label": "Missing scopes"},
                        {"scopes": None}, {"label": "L" * 256, "scopes": ["project:read"]}):
            owner.request(root, 422, method="POST", payload=invalid)
        verify_catalog()
    print(f"Account token creation in {phase} preserved ownership, exact digests and scoped project use.")



def seed_account_token_revocation(email="token-revoke-owner@example.com", name="Account Token Revocation"):
    owner, credentials = session_check.reference_signup(base, email)
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": name})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST",
                   payload={"slug": "token-revoke-team"})
    project = owner.document(f"/api/0/teams/{org}/token-revoke-team/projects/", 201, method="POST",
                             payload={"name": name, "platform": "go"})
    tokens = {}
    for target in ("reference", "candidate", "control"):
        token = owner.document("/api/0/api-tokens/", 201, method="POST",
                               payload={"label": target + " token", "scopes": ["project:read"]})
        tokens[target] = {"metadata": account_token_metadata(token), "value": token["token"]}
    # The disposable scratch state retains synthetic bearer values for later rejection checks.
    return {"owner": {"credentials": credentials}, "org": org, "project": project, "tokens": tokens}


def verify_account_token_revocation(state, phase, observer):
    root = "/api/0/api-tokens/"
    if phase == "reference":
        state["account_token_revocation"] = seed_account_token_revocation()
    fixture = state["account_token_revocation"]
    owner = sign_in_for_account_token_catalog(fixture["owner"], phase)
    public = session_check.Browser(base)
    if phase != "candidate":
        public.request(session_check.SESSION_API, 401)
    project = fixture["project"]
    project_path = f"/api/0/projects/{fixture['org']}/{project['slug']}/"
    tokens = fixture["tokens"]

    def verify(gone):
        visible, _, hits = read_catalog_page_with(owner.opener, root, {}, no_store=(phase == "candidate"))
        expected = {record["metadata"]["id"]: record["metadata"]
                    for target, record in tokens.items() if target not in gone}
        assert hits == len(expected)
        assert {row["id"]: account_token_metadata(row) for row in visible} == expected
        expect_account_token_page(observer, root, [], 0, phase)
        for target, record in tokens.items():
            headers = release_bearer(record["value"])
            if target in gone:
                public.request(project_path, 401, headers=headers)
            else:
                assert str(public.document(project_path, headers=headers)["id"]) == str(project["id"])

    retired = {"reference", "candidate"} if phase == "return" else {"reference"} if phase == "candidate" else set()
    verify(retired)
    if phase != "return":
        token = tokens[phase]
        path = f"{root}{token['metadata']['id']}/"
        public.request(path, 401, method="DELETE")
        public.request(path, 401, method="DELETE", headers=release_bearer(token["value"]))
        observer.request(path, 404, method="DELETE")
        if phase == "candidate":
            public.request(path, 401, method="DELETE", headers=candidate_authorization())
            owner.request(path, 403, method="DELETE",
                          headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        verify(retired)
        if phase == "candidate":
            with ThreadPoolExecutor(max_workers=2) as tasks:
                replies = list(tasks.map(lambda _: owner.request(path, (204, 404), method="DELETE"), range(2)))
            assert sorted(status for status, _ in replies) == [204, 404]
            assert all(not body for status, body in replies if status == 204)
        else:
            assert owner.request(path, 204, method="DELETE")[1] == ""
        owner.request(path, 404, method="DELETE")
        verify(retired | {phase})
    print(f"Account token revocation in {phase} rejected both retired and unauthorized credentials as applicable.")



def verify_account_token_portal(state):
    fixture = state["account_token_catalog"]
    owner = sign_in_for_account_token_catalog(fixture["first"], "candidate")
    other = sign_in_for_account_token_catalog(fixture["empty"], "candidate")
    root = "/profile/auth-tokens"
    _, projects = owner.request("/")
    assert f'href="{root}"' in projects
    _, listing = owner.request(root)
    assert "API tokens" in listing
    for record in fixture["first"]["tokens"]:
        label = html.escape(record["label"])
        assert label in listing and f'href="{root}/{record["id"]}"' in listing
        assert all(html.escape(scope) in listing for scope in record["scopes"])
    assert "token-value" not in listing

    record = fixture["first"]["tokens"][0]
    path = f'{root}/{record["id"]}'
    with owner.opener.open(base + path, timeout=5) as reply:
        assert reply.status == 200 and "no-store" in reply.headers.get("Cache-Control", "")
        page = reply.read().decode()
    field = re.search(r'<input[^>]+id="token-value"[^>]+value="([0-9a-f]{64})"', page)
    assert field is not None, "The chosen token must have a read-only value control"
    assert sha256(field[1].encode()).hexdigest() == record["digest"], "The chosen token digest changed"
    assert "Copy token" in page

    _, empty = other.request(root)
    assert "No API tokens" in empty and record["label"] not in empty
    other.request(path, 404)
    stranger = session_check.Browser(base)
    stranger.request(root, 401)
    stranger.request(path, 401)
    stranger.request(root, 401, headers=candidate_authorization())
    print("Account token portal rendered only the signed-in account's list and opened the selected token.")



def seed_account_token_portal_creation():
    client, credentials = session_check.reference_signup(base, "token-portal-create-owner@example.com")
    org = client.document("/api/0/organizations/", 201, method="POST",
                          payload={"name": "Account Token Portal Creation"})["slug"]
    client.document(f"/api/0/organizations/{org}/teams/", 201, method="POST",
                    payload={"slug": "portal-create-team"})
    project = client.document(f"/api/0/teams/{org}/portal-create-team/projects/", 201, method="POST",
                              payload={"name": "Account Token Portal Creation", "platform": "go"})
    return {"owner": {"credentials": credentials}, "project": project, "org": org}


def verify_account_token_portal_creation(state, phase, observer):
    tokens = "/api/0/api-tokens/"
    root = "/profile/auth-tokens"
    form = root + "/new"
    if phase == "reference":
        state["account_token_portal_creation"] = seed_account_token_portal_creation()
    fixture = state["account_token_portal_creation"]
    owner = sign_in_for_account_token_catalog(fixture["owner"], phase)
    public = session_check.Browser(base)
    project = fixture["project"]
    project_path = f"/api/0/projects/{fixture['org']}/{project['slug']}/"
    if phase != "return":
        expect_account_token_page(owner, tokens, [], 0, phase)
    expect_account_token_page(observer, tokens, [], 0, phase)
    if phase == "candidate":
        label = "Portal project reader"
        _, markup = owner.request(form)
        assert "Create token" in markup and f'href="{root}"' in markup
        for field in ('name="label"', 'name="scope"', 'value="project:read"'):
            assert field in markup
        _, listing = owner.request(root)
        assert label not in listing and f'href="{form}"' in listing
        public.request(form, 401)
        public.request(form, 401, method="POST", form={"label": label, "scope": "project:read"})
        public.request(form, 401, method="POST", form={"label": label, "scope": "project:read"},
                       headers=candidate_authorization())
        owner.request(form, 403, method="POST", form={"label": label, "scope": "project:read"},
                      headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        for data in ({"label": ""}, {"label": label}, {"label": label, "scope": "no-such-scope"}):
            owner.request(form, 422, method="POST", form=data)
        expect_account_token_page(owner, tokens, [], 0, phase)
        _, listing = owner.request(form, method="POST", form={"label": label, "scope": "project:read"})
        assert label in listing
        result = owner.document(tokens)
        assert len(result) == 1
        assert result[0]["label"] == label and result[0]["scopes"] == ["project:read"]
        fixture["issued"] = account_token_metadata(result[0])
    if phase != "reference":
        rows, _ = expect_account_token_page(owner, tokens, [fixture["issued"]], 1, phase)
        observed = public.document(project_path, headers=release_bearer(rows[0]["token"]))
        assert str(observed["id"]) == str(project["id"])
        expect_account_token_page(observer, tokens, [], 0, phase)
    print(f"Account token portal creation in {phase} preserved session ownership and the scoped project.")



def verify_account_token_portal_revocation(state, phase, observer):
    tokens = "/api/0/api-tokens/"
    root = "/profile/auth-tokens"
    if phase == "reference":
        state["account_token_portal_revocation"] = seed_account_token_revocation(
            "token-portal-revoke-owner@example.com", "Account Token Portal Revocation")
    fixture = state["account_token_portal_revocation"]
    owner = sign_in_for_account_token_catalog(fixture["owner"], phase)
    public = session_check.Browser(base)
    project = fixture["project"]
    project_path = f"/api/0/projects/{fixture['org']}/{project['slug']}/"
    target = fixture["tokens"]["candidate"]["metadata"]
    destination = f'{root}/{target["id"]}/revoke'

    def verify(retired):
        rows, _, hits = read_catalog_page_with(owner.opener, tokens, {}, no_store=(phase == "candidate"))
        expected = {entry["metadata"]["id"]: entry["metadata"]
                    for name, entry in fixture["tokens"].items() if not retired or name != "candidate"}
        assert hits == len(expected) and {row["id"]: account_token_metadata(row) for row in rows} == expected
        for name, entry in fixture["tokens"].items():
            headers = release_bearer(entry["value"])
            if retired and name == "candidate":
                public.request(project_path, 401, headers=headers)
            else:
                assert str(public.document(project_path, headers=headers)["id"]) == str(project["id"])
        expect_account_token_page(observer, tokens, [], 0, phase)

    verify(phase == "return")
    if phase == "candidate":
        _, confirmation = owner.request(destination)
        _, listing = owner.request(root)
        assert f'href="{destination}"' in listing
        assert target["label"] in confirmation and "Revoke token" in confirmation
        assert f'href="{root}"' in confirmation and "token-value" not in confirmation
        foreign_headers = release_bearer(fixture["tokens"]["candidate"]["value"])
        public.request(destination, 401)
        public.request(destination, 401, method="POST", form={})
        public.request(destination, 401, method="POST", form={}, headers=candidate_authorization())
        public.request(destination, 401, method="POST", form={}, headers=foreign_headers)
        observer.request(destination, 404)
        observer.request(destination, 404, method="POST", form={})
        owner.request(destination, 403, method="POST", form={},
                      headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        owner.request(root)
        verify(False)
        _, listing = owner.request(destination, method="POST", form={})
        assert target["label"] not in listing and f'href="{destination}"' not in listing
        owner.request(destination, 404)
        owner.request(destination, 404, method="POST", form={})
        verify(True)
    print(f"Account token portal revocation in {phase} preserved the control token and isolated the owner.")



def seed_account_profile_details(prefix="profile"):
    path = "/api/0/users/me/"
    accounts = {}
    for service in ("first", "second"):
        browser, credentials = session_check.reference_signup(base, f"{prefix}-{service}@example.com")
        browser.document("/api/0/api-tokens/", 201, method="POST", payload={
            "label": f"Profile {service} reader", "scopes": [],
        })
        if service == "first":
            options = {"timezone": "America/Mexico_City", "stacktraceOrder": 1, "language": "es",
                       "clock24Hours": True, "preferredTheme": "dark"}
            changed = browser.document(path, method="PUT", payload={"name": "Shared Profile Owner", "options": options})
            assert changed["options"] == options and changed["name"] == "Shared Profile Owner"
        accounts[service] = {"credentials": credentials}
    return accounts


def account_profile_snapshot(document):
    assert set(document) == {"id", "name", "email", "username", "lastLogin", "dateJoined", "isActive",
                             "isSuperuser", "hasPasswordAuth", "options", "identities", "chatwootIdentifierHash"}
    assert set(document["options"]) == {"timezone", "stacktraceOrder", "language", "clock24Hours", "preferredTheme"}
    assert document["isActive"] is True and document["isSuperuser"] is False
    assert document["username"] == document["email"] and document["hasPasswordAuth"] is True
    assert document["chatwootIdentifierHash"] is None
    assert document["lastLogin"] is not None and document["lastLogin"].endswith("Z")
    for identity in document["identities"]:
        assert set(identity) == {"id", "uid", "provider", "username", "email", "lastLogin", "dateJoined"}
    return {key: value for key, value in document.items() if key != "lastLogin"}


def verify_account_profile_details(state, phase):
    root = "/api/0/users/"
    path = root + "me/"
    if phase == "reference":
        state["account_profile_details"] = seed_account_profile_details()
    accounts = state["account_profile_details"]
    first = sign_in_for_account_token_catalog(accounts["first"], phase)
    second = sign_in_for_account_token_catalog(accounts["second"], phase)
    public = session_check.Browser(base)
    first_doc, second_doc = first.document(path), second.document(path)
    assert first_doc["id"] != second_doc["id"]
    assert first_doc["email"] == accounts["first"]["credentials"]["email"]
    assert second_doc["email"] == accounts["second"]["credentials"]["email"]
    if phase == "reference":
        accounts["expected"] = [account_profile_snapshot(first_doc), account_profile_snapshot(second_doc)]
    else:
        assert [account_profile_snapshot(first_doc), account_profile_snapshot(second_doc)] == accounts["expected"]

    numeric_self = root + first_doc["id"] + "/"
    numeric_other = root + second_doc["id"] + "/"
    assert first.document(numeric_self) == first_doc
    assert first.document(numeric_other) == first_doc
    first.request(root + "not-a-user/", 422)
    public.request(path, 401)
    if phase == "candidate":
        public.request(path, 401, headers=candidate_authorization())
        with first.opener.open(base + path, timeout=5) as reply:
            assert "no-store" in reply.headers.get("Cache-Control", "")
    token = second.document("/api/0/api-tokens/")[0]
    assert token["scopes"] == []
    headers = release_bearer(token["token"])
    assert public.document(path, headers=headers) == second_doc
    assert first.document(path, headers=headers) == second_doc
    invalid = release_bearer("0" * 64)
    public.request(path, 401, headers=invalid)
    assert first.document(path, headers=invalid) == first_doc
    print(f"REST account profile in {phase} preserved profile data and authenticating-account isolation.")
    return first, second



def verify_account_profile_update(state, phase):
    root = "/api/0/users/"
    target = root + "me/"
    if phase == "reference":
        state["account_profile_update"] = seed_account_profile_details("profile-edit")
    fixture = state["account_profile_update"]
    owner = sign_in_for_account_token_catalog(fixture["first"], phase)
    other = sign_in_for_account_token_catalog(fixture["second"], phase)
    public = session_check.Browser(base)
    if phase != "candidate":
        public.request(session_check.SESSION_API, 401)
    if phase == "reference":
        fixture["expected"] = [account_profile_snapshot(browser.document(target)) for browser in (owner, other)]
        fixture["tokens"] = [account_token_metadata(browser.document("/api/0/api-tokens/")[0])
                             for browser in (owner, other)]

    def check_profiles():
        assert [account_profile_snapshot(browser.document(target)) for browser in (owner, other)] == fixture["expected"]
        assert [account_token_metadata(browser.document("/api/0/api-tokens/")[0])
                for browser in (owner, other)] == fixture["tokens"]

    check_profiles()
    if phase == "return":
        print("GlitchTip read both updated profiles with unchanged identities and credential digests after switching back.")
        return owner, other
    previous, independent = fixture["expected"]
    own_id = root + previous["id"] + "/"
    other_id = root + independent["id"] + "/"
    if phase == "reference":
        name = "Reference profile update"
        options = {"timezone": "America/Mexico_City", "stacktraceOrder": 0, "language": "es",
                   "clock24Hours": True, "preferredTheme": "light"}
        written = owner.document(own_id, method="PUT", payload={"name": name, "options": options})
    else:
        name = "Candidate profile update"
        options = {"timezone": None, "stacktraceOrder": 1, "language": "en", "clock24Hours": False,
                   "preferredTheme": None}
        written = owner.document(target, method="PUT", payload={
            "name": name, "options": {"language": "en", "stacktraceOrder": "1", "clock24Hours": "false",
                                     "preferredTheme": None, "unused": "ignored"},
            "email": "unrelated-direct-field@example.com",
        })
    assert "chatwootIdentifierHash" not in written
    fixture["expected"][0] = {**previous, "name": name, "options": options}
    assert account_profile_snapshot({**written, "chatwootIdentifierHash": None}) == fixture["expected"][0]
    check_profiles()

    payload = {"name": "Independent profile update", "options": None}
    owner.request(other_id, 404, method="PUT", payload=payload)
    public.request(target, 401, method="PUT", payload=payload)
    owner.request(target, 422, method="PUT", payload={"name": "Missing options"})
    owner.request(target, 422, method="PUT", payload={"name": "n" * 256, "options": {}})
    if phase == "candidate":
        owner.request(target, 422, method="PUT", payload={"name": None, "options": {}})
        owner.request(target, 422, method="PUT", payload={"options": {}})
        owner.request(target, 403, method="PUT", payload=payload,
                      headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
    check_profiles()

    token = other.document("/api/0/api-tokens/")[0]
    authorization = release_bearer(token["token"])
    changed = owner.document(other_id, method="PUT", payload=payload, headers=authorization)
    assert "chatwootIdentifierHash" not in changed
    assert public.document(target, method="PUT", payload=payload, headers=authorization) == changed
    fixture["expected"][1] = {**independent, "name": payload["name"],
                              "options": dict.fromkeys(independent["options"])}
    assert account_profile_snapshot({**changed, "chatwootIdentifierHash": None}) == fixture["expected"][1]
    check_profiles()
    print(f"REST profile update in {phase} preserved account isolation, identity and current credentials.")
    return owner, other



def verify_account_profile_portal_name(state, phase, login_email=None):
    path = "/profile"
    api = "/api/0/users/me/"
    if phase == "reference":
        state["account_profile_portal_name"] = seed_account_profile_details("profile-name")
    fixture = state["account_profile_portal_name"]
    owner_account = fixture["first"]
    if login_email is not None:
        owner_account = {"credentials": {**owner_account["credentials"], "email": login_email}}
    owner = sign_in_for_account_token_catalog(owner_account, phase)
    other = sign_in_for_account_token_catalog(fixture["second"], phase)
    if phase == "reference":
        fixture["expected"] = [account_profile_snapshot(browser.document(api)) for browser in (owner, other)]
        fixture["tokens"] = [account_token_metadata(browser.document("/api/0/api-tokens/")[0])
                             for browser in (owner, other)]

    def verify():
        assert [account_profile_snapshot(browser.document(api)) for browser in (owner, other)] == fixture["expected"]
        assert [account_token_metadata(browser.document("/api/0/api-tokens/")[0])
                for browser in (owner, other)] == fixture["tokens"]

    verify()
    if phase == "candidate":
        _, page = owner.request(path)
        _, main = owner.request("/")
        assert f'href="{path}"' in main
        assert 'name="name"' in page and "Save name" in page and fixture["expected"][0]["name"] in page
        _, isolated = other.request(path)
        assert fixture["expected"][0]["name"] not in isolated
        public = session_check.Browser(base)
        public.request(path, 401)
        public.request(path, 401, method="POST", form={"name": "Anonymous edit"})
        public.request(path, 401, method="POST", form={"name": "Operator edit"}, headers=candidate_authorization())
        token = owner.document("/api/0/api-tokens/")[0]
        public.request(path, 401, method="POST", form={"name": "Bearer edit"}, headers=release_bearer(token["token"]))
        owner.request(path, 403, method="POST", form={"name": "Cross-origin edit"},
                      headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        owner.request(path, 422, method="POST", form={"name": "x" * 256})
        owner.request(path, 422, method="POST", form={})
        verify()
        for name in ("", "Portal account name"):
            _, result = owner.request(path, method="POST", form={"name": name})
            assert f'value="{name}"' in result and "Name saved." in result
            fixture["expected"][0]["name"] = name
            verify()
    print(f"Profile Name form in {phase} preserved account options, identities and credentials.")
    return owner



def verify_account_profile_portal_time_zone(state, phase):
    profile = "/profile"
    form = profile + "/time-zone"
    api = "/api/0/users/me/"
    if phase == "reference":
        state["account_profile_portal_time_zone"] = seed_account_profile_details("profile-zone")
    fixture = state["account_profile_portal_time_zone"]
    owner = sign_in_for_account_token_catalog(fixture["first"], phase)
    other = sign_in_for_account_token_catalog(fixture["second"], phase)
    if phase == "reference":
        fixture["expected"] = [account_profile_snapshot(account.document(api)) for account in (owner, other)]

    def verify_profiles():
        assert [account_profile_snapshot(account.document(api)) for account in (owner, other)] == fixture["expected"]

    verify_profiles()
    if phase == "candidate":
        _, page = owner.request(profile)
        assert 'name="timezone"' in page and "Save time zone" in page
        assert fixture["expected"][0]["options"]["timezone"] in page
        _, invalid = owner.request(form, 422, method="POST", form={"timezone": "Invalid zone"})
        assert "Select a valid time zone" in invalid
        verify_profiles()
        for label, value in (("Default (UTC)", ""), ("Europe/Paris", "Europe/Paris")):
            _, result = owner.request(form, method="POST", form={"timezone": label})
            assert f'value="{label}"' in result and "Time zone saved." in result
            fixture["expected"][0]["options"]["timezone"] = value
            verify_profiles()
    print(f"Profile time zone in {phase} preserved both account profiles.")
    return owner, other



def verify_account_profile_portal_theme(state, phase):
    profile = "/profile"
    form = profile + "/theme"
    api = "/api/0/users/me/"
    if phase == "reference":
        state["account_profile_portal_theme"] = seed_account_profile_details("profile-theme")
    fixture = state["account_profile_portal_theme"]
    owner = sign_in_for_account_token_catalog(fixture["first"], phase)
    other = sign_in_for_account_token_catalog(fixture["second"], phase)
    if phase == "reference":
        fixture["expected"] = [account_profile_snapshot(account.document(api)) for account in (owner, other)]
        fixture["token_digests"] = [account_token_metadata(account.document("/api/0/api-tokens/")[0])
                                    for account in (owner, other)]

    def verify():
        assert [account_profile_snapshot(account.document(api)) for account in (owner, other)] == fixture["expected"]
        assert [account_token_metadata(account.document("/api/0/api-tokens/")[0])
                for account in (owner, other)] == fixture["token_digests"]

    verify()
    if phase == "candidate":
        _, page = owner.request(profile)
        assert 'name="theme"' in page and all(text in page for text in ("System", "Light", "Dark"))
        assert "Select System, Light or Dark" in owner.request(form, 422, method="POST", form={"theme": "invalid"})[1]
        verify()
        for choice in ("light", "system", "dark"):
            _, current = owner.request(form, method="POST", form={"theme": choice})
            assert re.search(rf'value="{choice}"[^>]+aria-pressed="true"', current)
            fixture["expected"][0]["options"]["preferredTheme"] = choice
            verify()
            _, styles = owner.request("/app.css")
            assert ("@media (prefers-color-scheme: dark)" in styles) == (choice == "system")
            assert ("color-scheme:dark" in styles) == (choice != "light")
        assert "@media (prefers-color-scheme: dark)" in other.request("/app.css")[1]
    print(f"Profile theme in {phase} preserved both accounts and their credentials.")
    return owner, other



def verify_account_email_addresses(state, phase, first, second):
    profile = "/api/0/users/me/"
    root = "/api/0/users/"
    path = profile + "emails/"
    public = session_check.Browser(base)
    first_profile, second_profile = first.document(profile), second.document(profile)
    if phase == "reference":
        alias = first.document(path, 201, method="POST", payload={"email": "profile-email-alias@example.com"})
        assert alias == {"email": "profile-email-alias@example.com", "isPrimary": False, "isVerified": False}
        state["account_email_addresses"] = [first.document(path), second.document(path)]
        assert alias in state["account_email_addresses"][0]
    def ordered(rows):
        return sorted(rows, key=lambda row: row["email"])

    first_expected, second_expected = (ordered(rows) for rows in state["account_email_addresses"])
    for expected, owner in ((first_expected, first_profile), (second_expected, second_profile)):
        assert any(row["email"] == owner["email"] and row["isPrimary"] for row in expected)
        assert all(set(row) == {"email", "isPrimary", "isVerified"} for row in expected)
    assert ordered(first.document(path + "?limit=1")) == first_expected
    assert ordered(second.document(path)) == second_expected

    own = root + first_profile["id"] + "/emails/"
    other = root + second_profile["id"] + "/emails/"
    assert ordered(first.document(own)) == first_expected
    first.request(other, 404)
    first.request(root + "unknown/emails/", 422)
    public.request(path, 401)

    token = second.document("/api/0/api-tokens/")[0]
    assert token["scopes"] == []
    headers = release_bearer(token["token"])
    assert ordered(public.document(path, headers=headers)) == second_expected
    assert ordered(first.document(path, headers=headers)) == second_expected
    first.request(own, 404, headers=headers)
    if phase == "candidate":
        with first.opener.open(base + path, timeout=5) as response:
            assert "no-store" in response.headers.get("Cache-Control", "")
        verify_account_email_portal_list(first, first_expected)
        verify_account_email_portal_list(second, second_expected)
    print(f"REST account email addresses in {phase} preserved address flags and authenticating-account isolation.")



def verify_account_email_removal(state, phase, outsider=None):
    path = "/api/0/users/me/emails/"
    first = "remove-email-first@example.com"
    second = "remove-email-second@bücher.de"
    preserved = "remove-email-preserved@example.com"
    primary = "email-removal-owner@example.com"
    fixture_key = "account_email_removal"
    stack = f"goodsentry-ref-{run.name.rsplit('.', 1)[-1].lower()}"
    if phase == "reference":
        owner, credentials = session_check.reference_signup(base, primary)
        for email in (first, second, preserved):
            assert owner.document(path, 201, method="POST", payload={"email": email}) == {
                "email": email, "isPrimary": False, "isVerified": False,
            }
        token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
            "label": "Email removal proof", "scopes": ["event:read"],
        })
        subprocess.run(
            ["docker", "exec", "-i", stack + "-web-1", "./manage.py", "shell"],
            input=f"""from allauth.account.models import EmailAddress, EmailConfirmation
from secrets import token_hex
addresses = EmailAddress.objects.filter(user__email={primary!r}, primary=False)
assert addresses.count() == 3
addresses.filter(email={second!r}).update(verified=True)
for address in addresses:
    EmailConfirmation.objects.create(email_address=address, key=token_hex(16))
""",
            text=True, check=True, stdout=subprocess.DEVNULL, timeout=20,
        )
        state[fixture_key] = {"credentials": credentials, "rows": owner.document(path), "token": token["token"]}
    else:
        owner = sign_in_for_account_token_catalog(state[fixture_key], phase)

    own_id = owner.document("/api/0/users/me/")["id"]
    own_path = f"/api/0/users/{own_id}/emails/"
    rows = state[fixture_key]["rows"]
    public = session_check.Browser(base)

    def remove(client, email, expected, target=path, headers=None):
        _, response = client.request(target, expected, method="DELETE", payload={"email": email}, headers=headers)
        if expected == 204:
            assert response == ""

    if outsider is not None:
        outsider_rows = outsider.document(path)
        foreign = next(row["email"] for row in outsider_rows if row["isPrimary"])
        outsider_id = outsider.document("/api/0/users/me/")["id"]
        remove(outsider, second, 404, own_path)
        remove(owner, foreign, 404, f"/api/0/users/{outsider_id}/emails/")
        assert outsider.document(path) == outsider_rows
    public.request(path, 401 if phase == "candidate" else 403, method="DELETE", payload={"email": preserved})
    remove(owner, primary, 404)
    remove(owner, "missing-email-address@example.com", 404)
    remove(owner, "not an email", 422)
    owner.request(path, 422, method="DELETE", payload={})
    remove(owner, preserved, 422, "/api/0/users/unknown/emails/")

    if phase == "reference":
        remove(owner, "Removal fixture <remove-email-first@EXAMPLE.COM>", 204)
    elif phase == "candidate":
        remove(owner, first, 404)
        headers = release_bearer(state[fixture_key]["token"])
        def concurrent_remove(_):
            return session_check.Browser(base).request(
                own_path, (204, 404), method="DELETE", payload={"email": "remove-email-second@XN--BCHER-KVA.DE"}, headers=headers,
            )

        with ThreadPoolExecutor(max_workers=2) as workers:
            responses = list(workers.map(concurrent_remove, range(2)))
        assert sorted(status for status, _ in responses) == [204, 404]
        assert all(not body for status, body in responses if status == 204)
    remove(owner, first, 404)
    if phase != "reference":
        remove(owner, second, 404)

    removed = {first} if phase == "reference" else {first, second}
    assert {row["email"]: row for row in owner.document(path)} == {
        row["email"]: row for row in rows if row["email"] not in removed
    }
    confirmations = subprocess.check_output(
        ["docker", "exec", stack + "-postgres-1", "psql", "-U", "postgres", "-d", "postgres",
         "-v", "ON_ERROR_STOP=1", "-Atc", f"""
        SELECT e.email FROM account_emailconfirmation c
        JOIN account_emailaddress e ON e.id = c.email_address_id
        JOIN users_user u ON u.id = e.user_id
        WHERE u.email = '{primary}'
        """],
        text=True, timeout=10,
    ).splitlines()
    assert sorted(confirmations) == sorted({first, second, preserved} - removed)
    print(f"REST email removal in {phase} preserved primary and unrelated addresses, history and account boundaries.")


def verify_account_email_portal_removal(state, phase, observer):
    api_path = "/api/0/users/me/emails/"
    profile = "/profile"
    action = profile + "/emails/remove"
    primary = "portal-email-removal-owner@example.com"
    first = "portal-email-remove-reference@example.com"
    second = "portal-email-remove-candidate@example.com"
    control = "portal-email-remove-control@example.com"
    fixture = "portal_email_removal"

    if phase == "reference":
        owner, credentials = session_check.reference_signup(base, primary)
        for address in (first, second, control):
            owner.document(api_path, 201, method="POST", payload={"email": address})
        token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
            "label": "Read profile removal on return", "scopes": ["event:read"],
        })
        state[fixture] = {"credentials": credentials, "rows": owner.document(api_path), "token": token["token"]}
        assert owner.request(api_path, 204, method="DELETE", payload={"email": first})[1] == ""
    elif phase == "candidate":
        owner = sign_in_for_account_token_catalog(state[fixture], phase)
    else:
        owner = session_check.Browser(base)
    headers = release_bearer(state[fixture]["token"]) if phase == "return" else None

    def expected(*removed):
        return {row["email"]: row for row in state[fixture]["rows"] if row["email"] not in removed}

    def current():
        return {row["email"]: row for row in owner.document(api_path, headers=headers)}

    outsider_rows = observer.document(api_path)
    assert {row["email"] for row in outsider_rows}.isdisjoint((primary, first, second, control))
    if phase == "candidate":
        _, page = owner.request(profile)
        for address in (second, control):
            assert f'aria-label="Actions for {address}"' in page
        assert f'aria-label="Actions for {primary}"' not in page
        assert f'aria-label="Actions for {first}"' not in page
        assert current() == expected(first)
        form = {"email": second}
        confirm = {**form, "confirm": "yes"}
        outsider_primary = next(row["email"] for row in outsider_rows if row["isPrimary"])
        observer.request(action, 404, method="POST", form=form)
        observer.request(action, 404, method="POST", form=confirm)
        owner.request(action, 404, method="POST", form={"email": outsider_primary, "confirm": "yes"})
        owner.request(action, 404, method="POST", form={"email": primary, "confirm": "yes"})
        owner.request(action, 422, method="POST", form={"email": "invalid"})
        anonymous = session_check.Browser(base)
        anonymous.request(action, 401, method="POST", form=confirm)
        anonymous.request(action, 401, method="POST", form=confirm, headers=candidate_authorization())
        owner.request(action, 403, method="POST", form=confirm,
                      headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})

        _, review = owner.request(action, method="POST", form=form)
        assert f"Remove {second}?" in review
        assert 'name="email"' in review and f'value="{second}"' in review
        assert 'name="confirm"' in review and f'href="{profile}#profile-email-heading"' in review
        assert current() == expected(first)
        _, cancelled = owner.request(profile)
        assert f'aria-label="Actions for {second}"' in cancelled
        assert current() == expected(first)

        _, returned = owner.request(action, method="POST", form=confirm)
        assert "Email address removed" in returned
        assert f'aria-label="Actions for {second}"' not in returned
        assert f'aria-label="Actions for {control}"' in returned
        owner.request(action, 404, method="POST", form=confirm)

    assert current() == (expected(first) if phase == "reference" else expected(first, second))
    assert observer.document(api_path) == outsider_rows
    print(f"Profile secondary email removal in {phase} preserved the primary, control address and other account.")


def delivered_account_email_key(owner, address):
    started = datetime.now(timezone.utc).isoformat()
    pending = owner.document("/api/0/users/me/emails/", 201, method="POST", payload={"email": address})
    assert pending == {"email": address, "isPrimary": False, "isVerified": False}
    return reference_email_confirmation_key_since(started)


def reference_email_confirmation_key_since(started):
    return reference_mail_key_since(started, r'/profile/confirm-email/([^/\s"<>]+)/')


def reference_mail_key_since(started, pattern):
    container = "goodsentry-ref-" + run.name.rsplit(".", 1)[-1].lower() + "-web-1"
    for _ in range(30):
        output = subprocess.check_output(["docker", "logs", "--since", started, container],
                                         stderr=subprocess.STDOUT, timeout=10)
        mail = decodestring(output).decode(errors="replace")
        keys = {unquote(key) for key in re.findall(pattern, mail)}
        if len(keys) == 1:
            return keys.pop()
        time.sleep(.2)
    raise AssertionError("The pinned console mail did not deliver one account link")


def seed_verified_recovery_owner(address, *, promoted_address=None):
    path = "/api/0/users/me/emails/"
    verification = session_check.ACCOUNT_API + "/email/verify"
    started = datetime.now(timezone.utc).isoformat()
    owner, credentials = session_check.reference_signup(base, address)
    confirmation = reference_email_confirmation_key_since(started)
    owner.request(verification, 200, method="POST", payload={"key": confirmation})
    assert owner.document(path) == [{"email": address, "isPrimary": True, "isVerified": True}]
    if promoted_address:
        confirmation = delivered_account_email_key(owner, promoted_address)
        owner.request(verification, 200, method="POST", payload={"key": confirmation})
        owner.request(path, 200, method="PUT", payload={"email": promoted_address})
        assert {row["email"]: row["isPrimary"] for row in owner.document(path)} == {
            address: False, promoted_address: True,
        }
    return {"credentials": credentials, "id": owner.document("/api/0/users/me/")["id"],
            "delivery_address": promoted_address or address}


def seed_password_recovery():
    address = "replacement-password-recovery@example.com"
    actor = seed_verified_recovery_owner(address)
    request = session_check.Browser(base)
    request.request(session_check.SESSION_API, 401)
    started = datetime.now(timezone.utc).isoformat()
    request.request(session_check.ACCOUNT_API + "/password/request", 200, method="POST", payload={"email": address})
    key = reference_mail_key_since(started, r'/reset-password/set-new-password/([^/\s"<>?#]+)')
    actor["key"] = key
    actor["delivery"] = seed_verified_recovery_owner("replacement-reset-delivery@example.com")
    actor["browser_delivery"] = seed_verified_recovery_owner("replacement-browser-reset-delivery@example.com")
    actor["promoted_delivery"] = seed_verified_recovery_owner(
        "replacement-promoted-reset-owner@example.com", promoted_address="replacement-promoted-reset-delivery@example.com",
    )
    return actor


def verify_candidate_password_recovery(state):
    fixture = state["password_recovery"]
    credentials = fixture["credentials"]
    owner = session_check.Browser(base)
    owner.request("/login", method="POST", form={"identity": credentials["email"], "password": credentials["password"]})
    recover = session_check.Browser(base)
    route = session_check.ACCOUNT_API + "/password/reset"
    headers = {"X-Password-Reset-Key": fixture["key"]}
    preview = recover.document(route, headers=headers)
    assert str(preview["data"]["user"]["id"]) == fixture["id"]
    password = token_urlsafe(24)
    result = recover.document(route, 401, method="POST", payload={"key": fixture["key"], "password": password})
    assert result["meta"]["is_authenticated"] is False
    owner.request("/api/0/users/me/", 401)
    recover.request(route, 400, headers=headers)
    _, used_form = recover.request("/reset-password/set-new-password", 400, method="POST",
                                   form={"key": fixture["key"], "password": password, "confirm_password": password})
    assert "Invalid or expired password reset key." in used_form
    fixture["replacement"] = dict(credentials, password=password)
    print("GoodSentry consumed a pinned password reset link and required a fresh login.")


def verify_candidate_recovery_delivery(fixture, *, browser_form=False):
    address = fixture["delivery_address"]
    browser = session_check.Browser(base)
    if browser_form:
        path = "/reset-password"
        _, login = browser.request("/login")
        assert f'href="{path}"' in login
        _, form = browser.request(path)
        assert 'name="email"' in form
        _, invalid = browser.request(path, 422, method="POST", form={"email": "invalid-address"})
        assert "Enter a valid email address." in invalid and 'aria-invalid="true"' in invalid
        _, confirmation = browser.request(path, method="POST", form={"email": address.upper()})
        assert "If you have an account, check your email for password recovery instructions." in confirmation
        assert 'name="email"' not in confirmation and address not in confirmation
    else:
        result = browser.document(session_check.ACCOUNT_API + "/password/request", method="POST", payload={"email": address})
        assert result == {"status": 200}
    browser.request("/api/0/users/me/", 401)
    if candidate_relay_configured():
        messages = [record for record in captured_candidate_email() if record["recipient"] == address]
        assert len(messages) == 1, "Expected one recovery message in the local SMTP fixture"
        key, = re.findall(re.escape(base) + r'/reset-password/set-new-password/([^/\s"<>?#]+)', messages[0]["message"])
        fixture["key"] = unquote(key)
        headers = {"X-Password-Reset-Key": fixture["key"]}
        preview = browser.document(session_check.ACCOUNT_API + "/password/reset", headers=headers)["data"]["user"]
        assert str(preview["id"]) == fixture["id"]
        assert preview["email"] == address and preview["display"] == fixture["credentials"]["email"]
        print("GoodSentry sent a reset link to the local verified recovery recipient.")


def verify_reference_password_recovery(state):
    fixture = state["password_recovery"]
    owner = session_check.Browser(base)
    owner.request(session_check.SESSION_API, 401)
    owner.request(session_check.ACCOUNT_API + "/password/reset", 400,
                  headers={"X-Password-Reset-Key": fixture["key"]})
    owner.request(session_check.ACCOUNT_API + "/login", (400, 401), method="POST", payload=fixture["credentials"])
    owner.request(session_check.ACCOUNT_API + "/login", 200, method="POST", payload=fixture["replacement"])
    account = owner.document("/api/0/users/me/")
    assert account["id"] == fixture["id"] and account["email"] == fixture["credentials"]["email"]
    print("GlitchTip accepted the new password and rejected the consumed reset link for the same account.")
    for delivery in (fixture["delivery"], fixture["browser_delivery"], fixture["promoted_delivery"]):
        if "key" not in delivery:
            continue
        recipient = session_check.Browser(base)
        recipient.request(session_check.SESSION_API, 401)
        reset = session_check.ACCOUNT_API + "/password/reset"
        preview = recipient.document(reset, headers={"X-Password-Reset-Key": delivery["key"]})
        user = preview["data"]["user"]
        assert str(user["id"]) == delivery["id"]
        assert user["email"] == delivery["delivery_address"] and user["display"] == delivery["credentials"]["email"]
        password = token_urlsafe(24)
        recipient.request(reset, 401, method="POST", payload={"key": delivery["key"], "password": password})
        login = session_check.ACCOUNT_API + "/login"
        credentials = dict(delivery["credentials"], password=password)
        status, _ = recipient.request(login, (200, 429), method="POST", payload=credentials)
        if status == 429:
            # The shared fixture source can use its pinned 30-per-minute sign-in budget.
            print("Waiting for the pinned sign-in window before the final recovery login.")
            time.sleep(61)
            recipient.request(login, 200, method="POST", payload=credentials)
        assert recipient.document("/api/0/users/me/")["id"] == delivery["id"]
        print("GlitchTip used the reset link mailed by GoodSentry and reopened the verified owner.")


def verify_secondary_email_confirmation(state, phase, owner, observer):
    fixture_name = "secondary_email_confirmation"
    aliases = {
        "reference": "confirm-in-reference@example.com",
        "anonymous": "confirm-in-candidate-anonymous@example.com",
        "session": "confirm-in-candidate-session@example.com",
    }
    path = session_check.ACCOUNT_API + "/email/verify"
    emails = "/api/0/users/me/emails/"
    anonymous = session_check.Browser(base)
    if phase != "candidate":
        anonymous.request(session_check.SESSION_API, 401)

    profile = owner.document("/api/0/users/me/")
    primary = profile["email"]
    if phase == "reference":
        keys = {name: delivered_account_email_key(owner, email) for name, email in aliases.items()}
        expired_email = "confirm-expired-candidate@example.com"
        delivered_account_email_key(owner, expired_email)
        stack = "goodsentry-ref-" + run.name.rsplit(".", 1)[-1].lower()
        expired = subprocess.check_output(["docker", "exec", "-i", stack + "-web-1", "./manage.py", "shell"],
                                          input=f"""
from time import time
from unittest.mock import patch
from allauth.account.models import EmailAddress, EmailConfirmationHMAC
address = EmailAddress.objects.get(user__email={primary!r}, email={expired_email!r})
with patch('django.core.signing.time.time', return_value=time() - 4 * 24 * 60 * 60):
    print('EXPIRED_FIXTURE=' + EmailConfirmationHMAC(address).key)
""", text=True, timeout=15)
        keys["expired"] = next(line.split("=", 1)[1] for line in expired.splitlines() if line.startswith("EXPIRED_FIXTURE="))
        state[fixture_name] = {"keys": keys, "id": profile["id"]}
        inspection = anonymous.document(path, headers={"X-Email-Verification-Key": keys["reference"]})
        assert inspection["data"]["email"] == aliases["reference"]
        assert str(inspection["data"]["user"]["id"]) == profile["id"]
        confirmed = owner.document(path, method="POST", payload={"key": keys["reference"]})
        assert confirmed["meta"]["is_authenticated"] is True
        assert str(confirmed["data"]["user"]["id"]) == profile["id"]

    fixture = state[fixture_name]
    keys = fixture["keys"]

    def read_addresses():
        return {row["email"]: row for row in owner.document(emails)}

    def error_code(client, key, code):
        data = client.document(path, 400, method="POST", payload=key)
        assert data["status"] == 400
        assert any(item["code"] == code for item in data["errors"])

    initial = read_addresses()
    assert initial[primary]["isPrimary"]
    assert all(not initial[email]["isPrimary"] for email in aliases.values())
    assert initial[aliases["reference"]]["isVerified"]
    if phase == "candidate":
        for name in ("anonymous", "session"):
            inspected = anonymous.document(path, headers={"X-Email-Verification-Key": keys[name]})
            assert inspected["status"] == 200
            assert inspected["data"]["email"] == aliases[name]
            assert str(inspected["data"]["user"]["id"]) == fixture["id"]
            assert inspected["meta"]["is_authenticating"] is False
        assert read_addresses() == initial
        assert all(not initial[aliases[name]]["isVerified"] for name in ("anonymous", "session"))
        error_code(anonymous, {}, "required")
        error_code(anonymous, {"key": "invalid-confirmation"}, "invalid_or_expired_key")
        error_code(anonymous, {"key": keys["expired"]}, "invalid_or_expired_key")
        error_code(anonymous, {"key": keys["reference"]}, "invalid_or_expired_key")
        anonymous.request(path, 403, method="POST", payload={"key": keys["anonymous"]},
                          headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        assert read_addresses() == initial

        confirmed = anonymous.document(path, 401, method="POST", payload={"key": keys["anonymous"]})
        assert confirmed["meta"]["is_authenticated"] is False
        assert "login" in {flow["id"] for flow in confirmed["data"]["flows"]}
        assert not list(anonymous.cookies), "Confirmation must not start a browser session"
        anonymous.request(emails, 401)

        other_profile = observer.document("/api/0/users/me/")
        other_addresses = observer.document(emails)
        confirmed = observer.document(path, method="POST", payload={"key": keys["session"]})
        assert confirmed["meta"]["is_authenticated"] is True
        assert str(confirmed["data"]["user"]["id"]) == other_profile["id"] != fixture["id"]
        assert observer.document(emails) == other_addresses
        for name in ("anonymous", "session"):
            error_code(anonymous, {"key": keys[name]}, "invalid_or_expired_key")

    final = read_addresses()
    expected = {aliases["reference"]} if phase == "reference" else set(aliases.values())
    assert {email for email in aliases.values() if final[email]["isVerified"]} == expected
    assert final[primary] == initial[primary]
    assert final["confirm-expired-candidate@example.com"]["isVerified"] is False
    if phase == "return":
        for key in keys.values():
            error_code(anonymous, {"key": key}, "invalid_or_expired_key")
    print(f"Delivered secondary email verification in {phase} preserved the primary and the signed-in identity.")


def verify_primary_email_confirmation(state, phase, reference_owner, rest_owner, browser_owner, browser_credentials):
    accounts = (reference_owner, rest_owner, browser_owner)
    fixture_name = "primary_email_confirmation"
    emails = "/api/0/users/me/emails/"
    profile = "/api/0/users/me/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    action = "/profile/confirm-email"
    anonymous = session_check.Browser(base)
    if phase != "candidate":
        anonymous.request(session_check.SESSION_API, 401)
    identities = [account.document(profile) for account in accounts]
    account_ids = [identity["id"] for identity in identities]
    addresses = [identity["email"] for identity in identities]
    assert len(set(addresses)) == len(accounts)

    def rows():
        return [sorted(account.document(emails), key=lambda row: row["email"]) for account in accounts]

    before = rows()

    def with_verified(snapshot, index):
        return [[{**row, "isVerified": True} if i == index and row["isPrimary"] else row
                 for row in entries] for i, entries in enumerate(snapshot)]

    for address, entries in zip(addresses, before):
        primary, = (row for row in entries if row["isPrimary"])
        assert primary["email"] == address

    if phase == "reference":
        keys = []
        for account, address in zip(accounts, addresses):
            started = datetime.now(timezone.utc).isoformat()
            account.request(emails + "confirm/", 204, method="POST", payload={"email": address})
            keys.append(reference_email_confirmation_key_since(started))
        state[fixture_name] = {"keys": keys, "initial": before, "account_ids": account_ids}
    fixture = state[fixture_name]
    reference_key, rest_key, browser_key = fixture["keys"]
    assert account_ids == fixture["account_ids"]
    initial = fixture["initial"]
    assert all(not next(row["isVerified"] for row in entries if row["isPrimary"]) for entries in initial)
    reference_only = with_verified(initial, 0)
    all_verified = with_verified(with_verified(reference_only, 1), 2)

    def inspect(key, index):
        response = anonymous.document(verify, headers={"X-Email-Verification-Key": key})
        assert response["data"]["email"] == addresses[index]
        assert str(response["data"]["user"]["id"]) == account_ids[index]
        assert response["meta"]["is_authenticating"] is False

    if phase == "reference":
        inspect(reference_key, 0)
        assert rows() == initial
        confirmed = reference_owner.document(verify, method="POST", payload={"key": reference_key})
        assert confirmed["meta"]["is_authenticated"] is True
        assert str(confirmed["data"]["user"]["id"]) == account_ids[0]
        assert rows() == reference_only

    if phase == "candidate":
        assert before == reference_only
        inspect(rest_key, 1)
        inspect(browser_key, 2)
        assert rows() == before
        anonymous.request(verify, 403, method="POST", payload={"key": rest_key},
                          headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        assert rows() == before
        confirmed = anonymous.document(verify, 401, method="POST", payload={"key": rest_key})
        assert confirmed["meta"]["is_authenticated"] is False
        assert not list(anonymous.cookies)
        anonymous.request(emails, 401)
        assert rows() == with_verified(before, 1)

        encoded = quote(browser_key, safe="")
        try:
            _, signin = anonymous.request(f"{action}/{encoded}/")
        except AssertionError as error:
            raise AssertionError(str(error).replace(encoded, "[redacted]").replace(browser_key, "[redacted]")) from None
        assert 'name="resume_email_confirmation"' in signin
        assert browser_key not in signin and encoded not in signin
        form = {"identity": browser_credentials["email"], "password": browser_credentials["password"],
                "resume_email_confirmation": "yes"}
        _, resumed = anonymous.request("/login", method="POST", form=form)
        assert "Confirm email address" in resumed
        assert rows() == with_verified(before, 1)
        _, confirmation = anonymous.request(action, method="POST", form={"key": browser_key})
        assert "Email address verified." in confirmation
        assert anonymous.document(profile)["id"] == account_ids[2]
        assert rows() == all_verified

    if phase == "return":
        assert before == all_verified
        for key in fixture["keys"]:
            result = anonymous.document(verify, 400, method="POST", payload={"key": key})
            assert result["errors"][0]["code"] == "invalid_or_expired_key"

    assert [(account.document(profile)["id"], account.document(profile)["email"]) for account in accounts] == list(zip(account_ids, addresses))
    print(f"Delivered primary email confirmation in {phase} preserved canonical identities and other address rows.")


def verify_secondary_email_confirmation_portal(state, phase, owner, credentials):
    emails = "/api/0/users/me/emails/"
    action = "/profile/confirm-email"
    reference_email = "browser-confirmed-in-reference@example.com"
    candidate_email = "browser-confirmed-in-candidate@example.com"
    primary = credentials["email"]
    fixture_name = "secondary_email_confirmation_portal"
    if phase == "reference":
        reference_key = delivered_account_email_key(owner, reference_email)
        candidate_key = delivered_account_email_key(owner, candidate_email)
        assert owner.document(session_check.ACCOUNT_API + "/email/verify", method="POST",
                              payload={"key": reference_key})["meta"]["is_authenticated"] is True
        state[fixture_name] = {"key": candidate_key}

    def addresses():
        return {row["email"]: row for row in owner.document(emails)}

    candidate_key = state[fixture_name]["key"]
    encoded = quote(candidate_key, safe="")
    if phase == "candidate":
        public = session_check.Browser(base)
        try:
            _, signin = public.request(f"{action}/{encoded}/")
        except AssertionError as error:
            raise AssertionError(str(error).replace(encoded, "[redacted]").replace(candidate_key, "[redacted]")) from None
        assert 'name="identity"' in signin and 'name="resume_email_confirmation"' in signin
        assert candidate_key not in signin and encoded not in signin
        assert not addresses()[candidate_email]["isVerified"]
        login_form = {"identity": primary, "password": credentials["password"], "resume_email_confirmation": "yes"}
        public.request("/login", 401, method="POST", form={**login_form, "password": "invalid-password"})
        assert not addresses()[candidate_email]["isVerified"]
        _, resumed = public.request("/login", method="POST", form=login_form)
        assert "Confirm email address" in resumed and f'action="{action}"' in resumed
        assert not addresses()[candidate_email]["isVerified"], "The link GET must not confirm"
        public.request("/logout", method="POST", form={})
        _, relogin = public.request(action, method="POST", form={"key": candidate_key})
        assert 'name="resume_email_confirmation"' in relogin
        assert not addresses()[candidate_email]["isVerified"], "A stale form must wait for sign-in"
        _, resumed = public.request("/login", method="POST", form=login_form)
        assert "Confirm email address" in resumed, "Sign-in should resume a link after the session ends"
        public.request(action, 403, method="POST", form={"key": candidate_key},
                       headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        assert not addresses()[candidate_email]["isVerified"]
        _, confirmed = public.request(action, method="POST", form={"key": candidate_key})
        assert "Email address verified." in confirmed
        assert public.document("/api/0/users/me/")["email"] == primary
        _, repeated = public.request(action, method="POST", form={"key": candidate_key})
        assert "This email confirmation link is invalid or expired." in repeated
        stranger = session_check.Browser(base)
        stranger.request(action, method="POST", form={"key": "ordinary-invalid-confirmation"})
        stranger.request(emails, 401)

    final = addresses()
    assert final[primary]["isPrimary"]
    assert final[reference_email]["isVerified"]
    assert final[candidate_email]["isVerified"] == (phase != "reference")
    print(f"Browser confirmation link in {phase} preserved the primary address and account identity.")


def verify_secondary_email_addition(state, phase, owner, observer):
    emails = "/api/0/users/me/emails/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    reference_email = "added-in-reference@example.com"
    candidate_email = "Added-in-candidate@example.com"
    rejected = "candidate-rejected-mail@example.com"
    fixture_name = "secondary_email_addition"
    observer_id = observer.document("/api/0/users/me/")["id"]

    if phase == "reference":
        key = delivered_account_email_key(owner, reference_email)
        owner.request(emails, 400, method="POST", payload={"email": reference_email})
        state[fixture_name] = {"reference_key": key}
    fixture = state[fixture_name]

    def addresses(client):
        return {row["email"]: row for row in client.document(emails)}

    first = addresses(owner)
    other = addresses(observer)
    if phase == "candidate":
        assert first[reference_email]["isVerified"] is False
        owner.document(verify, method="POST", payload={"key": fixture["reference_key"]})
        assert addresses(owner)[reference_email]["isVerified"] is True
        owner.request(f"/api/0/users/{observer_id}/emails/", 404, method="POST", payload={"email": candidate_email})
        owner.request(emails, 422, method="POST", payload={"email": "not-an-address"})
        owner.request(emails, 422, method="POST", payload={})
        public = session_check.Browser(base)
        public.request(emails, 401, method="POST", payload={"email": candidate_email})
        public.request(emails, 403, method="POST", payload={"email": candidate_email}, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        observer.request(emails, 400, method="POST", payload={"email": reference_email})
        own = owner.document("/api/0/users/me/")["id"]
        result = owner.document(f"/api/0/users/{own}/emails/", 201, method="POST", payload={
            "email": "Replacement fixture <Added-in-candidate@EXAMPLE.COM>",
        })
        assert result == {"email": candidate_email, "isPrimary": False, "isVerified": False}
        owner.request(emails, 400, method="POST", payload={"email": candidate_email})
        assert addresses(owner)[candidate_email] == result

        if candidate_relay_configured():
            owner.request(emails, 500, method="POST", payload={"email": rejected})
            assert addresses(owner)[rejected] == {"email": rejected, "isPrimary": False, "isVerified": False}
            records = captured_candidate_email()
            assert len(records) == 1, "Expected exactly one accepted confirmation message"
            message, = records
            assert message["from"] == "sender@example.com" and message["recipient"] == candidate_email
            link, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', message["message"])
            fixture["candidate_key"] = unquote(link)
        else:
            assert rejected not in addresses(owner)
    if phase == "return":
        assert first[reference_email]["isVerified"] is True
        assert first[candidate_email]["isVerified"] is False
        if "candidate_key" in fixture:
            owner.document(verify, method="POST", payload={"key": fixture["candidate_key"]})
            assert addresses(owner)[candidate_email]["isVerified"] is True
            assert addresses(owner)[rejected]["isVerified"] is False
        observer.request(emails, 400, method="POST", payload={"email": reference_email})
    final = addresses(owner)
    primary = owner.document("/api/0/users/me/")["email"]
    assert final[primary] == first[primary] and final[primary]["isPrimary"]
    assert addresses(observer) == other
    print(f"Secondary email addition in {phase} preserved the primary and second account.")


def invitation_api_document(browser, path, *, choice=None):
    method = "GET" if choice is None else "POST"
    payload = None if choice is None else {"acceptInvite": choice}
    try:
        return browser.document(path, method=method, payload=payload)
    except AssertionError as error:
        status = re.search(r"returned (\d+), expected", str(error))
        raise AssertionError(f"Invitation {method} returned {status[1] if status else 'unexpected response'}") from None


def seed_existing_organization_invite():
    browser, credentials = session_check.reference_signup(base, "existing-organization-invite@example.com")
    assert browser.document(session_check.ORGANIZATIONS) == []
    _, copy_recipient = session_check.reference_signup(base, "existing-copy-invite@example.com")
    _, mail_recipient = session_check.reference_signup(base, "existing-mail-invite@example.com")
    writer = json.loads(request("/api/0/api-tokens/", 201, payload={
        "label": "Issue a copy invitation", "scopes": ["member:write"],
    }))["token"]
    organization = json.loads(request(session_check.ORGANIZATIONS, 201, payload={"name": "Existing Invitation CI"}))
    slug = organization["slug"]
    root = f"{session_check.ORGANIZATIONS}{slug}/"
    team = "shared-invite"
    request(root + "teams/", 201, payload={"slug": team})
    open_team = "shared-joinable"
    request(root + "teams/", 201, payload={"slug": open_team})
    leave_team = "shared-leavable"
    request(root + "teams/", 201, payload={"slug": leave_team})
    member_path = root + "members/"
    pending = json.loads(request(member_path, 201, payload={
        "email": credentials["email"], "orgRole": "manager",
        "teamRoles": [{"teamSlug": team}],
    }))
    parsed = urlsplit(pending["inviteLink"])
    assert parsed.scheme + "://" + parsed.netloc == base
    assert pending["pending"] and pending["user"] is None
    path = "/api/0" + parsed.path
    preview = invitation_api_document(session_check.Browser(base), path)
    assert preview["orgUser"]["id"] == pending["id"]
    assert not preview["acceptInvite"] and preview["orgUser"]["pending"]
    return {"credentials": credentials, "path": path, "preview": preview,
            "detail_path": f"{member_path}{pending['id']}/", "organization": slug, "team": team,
            "copy_recipient": copy_recipient, "mail_recipient": mail_recipient,
            "copy_writer": writer, "member_path": member_path, "open_team": open_team, "leave_team": leave_team}


def verify_candidate_existing_organization_invite(state):
    fixture = state["existing_organization_invite"]
    credentials = fixture["credentials"]
    actor = session_check.Browser(base)
    invitation_page = fixture["path"].removeprefix("/api/0")
    try:
        _, preview = actor.request(invitation_page)
    except AssertionError:
        raise AssertionError("Browser invitation preview failed") from None
    raw_proof = invitation_page.rstrip("/").rsplit("/", 1)[1]
    assert "Organization invitation" in preview and raw_proof not in preview
    member_id = fixture["preview"]["orgUser"]["id"]
    _, restored = actor.request("/login", method="POST", form={
        "identity": credentials["email"], "password": credentials["password"],
        "continue": "organization-invitation", "invitation": member_id,
    })
    assert "Accept invitation" in restored and raw_proof not in restored
    assert actor.document(session_check.ORGANIZATIONS) == []
    assert invitation_api_document(session_check.Browser(base), fixture["path"]) == fixture["preview"]
    response = invitation_api_document(actor, fixture["path"], choice=True)
    member = response["orgUser"]
    assert response["acceptInvite"] and not member["pending"]
    assert member["id"] == fixture["preview"]["orgUser"]["id"] and member["role"] == "manager"
    profile = actor.document("/api/0/users/me/")
    assert member["user"]["id"] == profile["id"]
    headers = release_bearer(state["team_member_catalog"]["token"])
    detail = session_check.Browser(base).document(fixture["detail_path"], headers=headers)
    assert detail["teams"] == [fixture["team"]]
    assert any(org["slug"] == fixture["organization"] for org in actor.document(session_check.ORGANIZATIONS))
    teams = actor.document(f"{session_check.ORGANIZATIONS}{fixture['organization']}/teams/")
    own_team, = [team for team in teams if team["slug"] == fixture["team"]]
    assert own_team["isMember"] and own_team["memberCount"] >= 1
    updated = session_check.Browser(base).document(fixture["detail_path"], method="PUT",
        headers=release_bearer(fixture["copy_writer"]), payload={"orgRole": "admin"})
    assert updated == detail | {"role": "admin", "roleName": "Admin"}
    open_team = fixture["open_team"]
    team_path = f"/api/0/teams/{fixture['organization']}/{open_team}/"
    open_before = actor.document(team_path)
    assert not open_before["isMember"] and open_before["memberCount"] == 1
    join_path = fixture["member_path"] + f"me/teams/{open_team}/"
    joined = actor.document(join_path, 201, method="POST")
    assert joined == open_before | {"isMember": True, "memberCount": 2}
    assert actor.document(join_path, 201, method="POST") == joined
    assert actor.document(team_path) == joined
    fixture["joined_team"] = joined
    leave_path = fixture["member_path"] + f"me/teams/{fixture['leave_team']}/"
    team_directory = f"/{fixture['organization']}/settings/teams"
    browser_join_path = f"{team_directory}/{fixture['leave_team']}/join"
    _, before_join = actor.request(team_directory)
    assert f'action="{browser_join_path}"' in before_join
    _, after_join = actor.request(browser_join_path, method="POST")
    assert f'action="{browser_join_path}"' not in after_join
    leavable_path = f"/api/0/teams/{fixture['organization']}/{fixture['leave_team']}/"
    leavable = actor.document(leavable_path)
    assert leavable["isMember"] and leavable["memberCount"] == 2
    browser_leave_path = f"{team_directory}/{fixture['leave_team']}/leave"
    assert f'href="{browser_leave_path}"' in after_join
    _, leave_confirmation = actor.request(browser_leave_path)
    assert f"Leave #{fixture['leave_team']}?" in leave_confirmation
    assert f'href="{team_directory}">Cancel</a>' in leave_confirmation
    assert actor.document(leavable_path) == leavable
    _, after_leave = actor.request(browser_leave_path, method="POST")
    assert f'action="{browser_join_path}"' in after_leave and f'href="{browser_leave_path}"' not in after_leave
    left = actor.document(leavable_path)
    assert left == leavable | {"isMember": False, "memberCount": 1}
    assert actor.document(leave_path, method="DELETE") == left
    actor.request(browser_join_path, method="POST")
    leavable_roster = f"{team_directory}/{fixture['leave_team']}/members"
    roster_leave_path = leavable_roster + "/leave"
    _, joined_roster = actor.request(leavable_roster)
    assert f'href="{roster_leave_path}">Leave</a>' in joined_roster
    _, roster_confirmation = actor.request(roster_leave_path)
    assert f'href="{leavable_roster}">Cancel</a>' in roster_confirmation
    _, left_roster = actor.request(roster_leave_path, method="POST")
    assert f'href="{roster_leave_path}">Leave</a>' not in left_roster
    assert actor.document(leavable_path) == left
    fixture["left_team"] = left
    detail_after_join = session_check.Browser(base).document(fixture["detail_path"], headers=headers)
    assert detail_after_join == updated | {"teams": [fixture["team"], open_team]}
    fixture["detail"] = detail_after_join
    print("GoodSentry accepted the pinned invitation and changed the role without changing the member or team.")

    public = session_check.Browser(base)
    writer = release_bearer(fixture["copy_writer"])
    public.request(fixture["member_path"], 409, method="POST", headers=writer, payload={
        "email": credentials["email"], "orgRole": "member", "sendInvite": False,
    })
    mail_before = captured_candidate_email() if candidate_relay_configured() else None
    issued = public.document(fixture["member_path"], 201, method="POST", headers=writer, payload={
        "email": fixture["copy_recipient"]["email"], "orgRole": "member", "sendInvite": False,
        "teamRoles": [{"teamSlug": fixture["team"]}],
    })
    if mail_before is not None:
        assert captured_candidate_email() == mail_before
    link = urlsplit(issued["inviteLink"])
    assert link.scheme + "://" + link.netloc == base
    assert issued["pending"] and issued["user"] is None
    copy_path = "/api/0" + link.path
    pending = invitation_api_document(public, copy_path)["orgUser"]
    assert pending["id"] == issued["id"] and pending["pending"]
    fixture["copy_path"] = copy_path
    fixture["copy_id"] = issued["id"]
    roster_path = f"/{fixture['organization']}/settings/teams/{fixture['open_team']}/members"
    _, before_assignment = actor.request(roster_path)
    assert 'name="member"' in before_assignment and f'value="{issued["id"]}"' in before_assignment
    _, after_assignment = actor.request(roster_path, method="POST", form={"member": issued["id"]})
    assert fixture["copy_recipient"]["email"] in after_assignment and f'value="{issued["id"]}"' not in after_assignment
    fixture["joined_team"] = actor.document(team_path)
    assert fixture["joined_team"]["memberCount"] == joined["memberCount"] + 1
    print("GoodSentry issued a copy-only invitation and assigned its pending member from the team roster.")
    original_roster = f"/{fixture['organization']}/settings/teams/{fixture['team']}/members"
    remove_path = f"{original_roster}/{issued['id']}/remove"
    _, original_assignment = actor.request(original_roster)
    assert f'href="{remove_path}"' in original_assignment
    _, remove_confirmation = actor.request(remove_path)
    assert f'href="{original_roster}">Cancel</a>' in remove_confirmation
    assert f'action="{remove_path}"' in remove_confirmation
    _, after_removal = actor.request(remove_path, method="POST")
    assert f'href="{remove_path}"' not in after_removal and f'value="{issued["id"]}"' in after_removal
    pending_detail = public.document(fixture["member_path"] + issued["id"] + "/", headers=headers)
    assert pending_detail["pending"] and pending_detail["teams"] == [fixture["open_team"]]

    if candidate_relay_configured():
        target = fixture["mail_recipient"]["email"]
        mailed = public.document(fixture["member_path"], 201, method="POST", headers=writer, payload={
            "email": target, "orgRole": "member", "sendInvite": True,
            "teamRoles": [{"teamSlug": fixture["team"]}],
        })
        link = urlsplit(mailed["inviteLink"])
        assert link.scheme + "://" + link.netloc == base
        messages = [message for message in captured_candidate_email() if message["recipient"] == target]
        assert len(messages) == 1
        assert mailed["pending"] and base + link.path in messages[0]["message"]
        fixture["mail_path"] = "/api/0" + link.path
        fixture["mail_id"] = mailed["id"]
        print("GoodSentry delivered one local organization invitation email.")


def verify_reference_existing_organization_invite(state):
    fixture = state["existing_organization_invite"]
    headers = release_bearer(state["team_member_catalog"]["token"])
    actor = session_check.Browser(base)
    assert actor.document(fixture["detail_path"], headers=headers) == fixture["detail"]
    actor.request(session_check.SESSION_API, 401)
    actor.request(session_check.ACCOUNT_API + "/login", method="POST", payload=fixture["credentials"])
    assert actor.document("/api/0/users/me/")["id"] == fixture["detail"]["user"]["id"]
    assert any(org["slug"] == fixture["organization"] for org in actor.document(session_check.ORGANIZATIONS))
    team_path = f"/api/0/teams/{fixture['organization']}/{fixture['open_team']}/"
    assert actor.document(team_path) == fixture["joined_team"]
    leave_team_path = f"/api/0/teams/{fixture['organization']}/{fixture['leave_team']}/"
    assert actor.document(leave_team_path) == fixture["left_team"]
    print("GlitchTip read the same accepted membership and team and opened the organization for its intended account.")

    for mode in ("copy", "mail"):
        path = fixture.get(f"{mode}_path")
        if not path:
            continue
        recipient = session_check.Browser(base)
        pending = invitation_api_document(recipient, path)["orgUser"]
        assert pending["id"] == fixture[f"{mode}_id"] and pending["pending"]
        recipient.request(session_check.SESSION_API, 401)
        recipient.request(session_check.ACCOUNT_API + "/login", method="POST", payload=fixture[f"{mode}_recipient"])
        joined = invitation_api_document(recipient, path, choice=True)["orgUser"]
        assert joined["id"] == pending["id"] and not joined["pending"] and joined["role"] == "member"
        detail_path = fixture["member_path"] + pending["id"] + "/"
        detail = session_check.Browser(base).document(detail_path, headers=headers)
        expected_teams = [fixture["open_team"]] if mode == "copy" else [fixture["team"]]
        assert detail["teams"] == expected_teams
        assert detail["user"]["id"] == recipient.document("/api/0/users/me/")["id"]
        print(f"GlitchTip accepted the GoodSentry-issued {mode} link and preserved the same membership and team.")


def verify_candidate_organization_creation(state):
    owner = session_check.Browser(base)
    credentials = {"email": "candidate-new-organization-owner@example.com", "password": token_urlsafe(24)}
    _, registration_form = owner.request("/register")
    assert 'id="signup-email"' in registration_form and 'name="confirm_password"' in registration_form
    _, mismatch = owner.request("/register", 422, method="POST",
                                form=credentials | {"confirm_password": credentials["password"] + "x"})
    assert "Passwords must match." in mismatch
    owner.request("/api/0/users/me/", 401)
    _, organization_form = owner.request("/register", method="POST",
                                         form=credentials | {"confirm_password": credentials["password"]})
    assert 'id="organization-name"' in organization_form
    assert owner.document(session_check.ORGANIZATIONS) == []
    owner.request(session_check.ORGANIZATIONS, 422, method="POST", payload={"name": 1})
    organization = owner.document(session_check.ORGANIZATIONS, 201, method="POST",
                                  payload={"name": "Replacement Owner Organization"})
    assert organization["slug"] == "replacement-owner-organization"
    assert organization["openMembership"] is True
    assert organization["teams"] == organization["projects"] == []
    brief = {field: value for field, value in organization.items()
             if field not in {"access", "openMembership", "projects", "teams"}}
    assert owner.document(session_check.ORGANIZATIONS) == [brief]
    organization_detail_path = f"{session_check.ORGANIZATIONS}{organization['slug']}/"
    assert owner.document(organization_detail_path) == organization
    assert owner.document(f"{session_check.ORGANIZATIONS}{organization['id']}/") == organization
    session_check.Browser(base).request(organization_detail_path, 401)
    assert owner.document(organization_detail_path + "teams/") == []
    session_check.Browser(base).request(organization_detail_path + "teams/", 401)
    _, form = owner.request("/organizations/new")
    assert 'id="organization-name"' in form and "Create organization" in form
    _, selected = owner.request("/?organization=" + organization["slug"])
    assert "<h1>Replacement Owner Organization</h1>" in selected and "No projects yet" in selected
    assert 'id="current-organization" data-scoped' in selected
    _, dashboard = owner.request("/")
    assert 'id="current-organization"' in dashboard
    assert f'href="/{organization["slug"]}/logs"' in dashboard
    for section in ("projects", "settings/projects"):
        path = f'/{organization["slug"]}/{section}'
        assert f'href="{path}"' in dashboard
        _, empty_catalog = owner.request(path)
        assert "No projects yet" in empty_catalog and "0 projects" in empty_catalog
        owner.request(path + "/", 200)
    owner.request(f'/{organization["slug"]}/settings/projects/nonexistent', 404)
    _, navigation = owner.request("/organization-navigation.js")
    digest = "sha256-" + base64.b64encode(sha256(navigation.encode()).digest()).decode()
    assert f'integrity="{digest}"' in html.unescape(dashboard)
    browser_roster = f"/{organization['slug']}/settings/members"
    assert f'href="{browser_roster}"' in selected
    _, member_page = owner.request(browser_roster)
    assert "<h1>Members</h1>" in member_page and "Account owner" in member_page
    assert credentials["email"] in member_page and "/accept/" not in member_page
    invite_form_path = browser_roster + "/new"
    assert f'href="{invite_form_path}">Invite Member</a>' in member_page
    _, invite_form = owner.request(invite_form_path)
    assert 'name="email"' in invite_form and 'value="member" checked' in invite_form
    assert "Send invitation" in invite_form and "/accept/" not in invite_form
    _, invite_error = owner.request(invite_form_path, 422, method="POST", form={
        "email": "invalid-email", "role": "member",
    })
    assert 'role="alert"' in invite_error and "/accept/" not in invite_error
    member_path = f"{session_check.ORGANIZATIONS}{organization['slug']}/members/"
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Organization creation member catalog", "scopes": ["member:read"],
    })
    member_auth = {"Authorization": "Bearer " + token["token"]}
    members = owner.document(member_path, headers=member_auth)
    member, = members
    assert member["email"] == credentials["email"]
    assert member["role"] == "owner" and member["isOwner"] is True and member["pending"] is False
    assert member["user"]["email"] == credentials["email"]
    assert owner.document(member_path) == members
    session_check.Browser(base).request(member_path, 401)
    browser_detail = f"{browser_roster}/{member['id']}"
    assert f'href="{browser_detail}"' in member_page
    _, person = owner.request(browser_detail)
    assert credentials["email"] in person and "Account owner" in person and "No teams" in person
    assert f'href="{browser_roster}"' in person and "<time datetime=" in person
    assert 'value="owner" checked' in person and "Save role" in person
    _, denied_browser_role = owner.request(browser_detail, 422, method="POST", form={"role": "member"})
    assert "at least one owner" in denied_browser_role and 'value="owner" checked' in denied_browser_role

    detail_path = f"{member_path}{member['id']}/"
    detail = owner.document(detail_path)
    assert detail == member | {"teams": []}
    _, denied = owner.request(detail_path, 422, method="PUT", payload={"orgRole": "member"})
    assert "at least one owner" in denied
    assert owner.document(detail_path, headers=member_auth) == detail
    renamed = owner.document(organization_detail_path, method="PUT", payload={"name": "Replacement Renamed Owner Organization"})
    assert renamed == organization | {"name": "Replacement Renamed Owner Organization"}
    assert owner.document(organization_detail_path) == renamed
    browser_org_settings = f"/{organization['slug']}/settings"
    _, settings = owner.request(browser_org_settings)
    assert "General settings" in settings and 'value="Replacement Renamed Owner Organization"' in settings
    _, saved_settings = owner.request(browser_org_settings, method="POST", form={"name": "Replacement Browser Named Organization"})
    assert 'value="Replacement Browser Named Organization"' in saved_settings
    renamed = owner.document(organization_detail_path)
    assert renamed == organization | {"name": "Replacement Browser Named Organization"}
    team_catalog_path = organization_detail_path + "teams/"
    team = owner.document(team_catalog_path, 201, method="POST", payload={"slug": "Replacement-Owner_Team"})
    assert team["slug"] == "Replacement-Owner_Team" and team["isMember"] and team["memberCount"] == 1
    assert team["projects"] == [] and owner.document(team_catalog_path) == [team]
    browser_team_catalog = f"/{organization['slug']}/settings/teams"
    _, teams_page = owner.request(browser_team_catalog)
    assert "Your teams" in teams_page and "#Replacement-Owner_Team" in teams_page and "1 member" in teams_page
    team_members_page = browser_team_catalog + "/" + team["slug"] + "/members"
    assert f'href="{team_members_page}"' in teams_page
    _, roster = owner.request(team_members_page)
    assert "Team members" in roster and credentials["email"] in roster
    assert f'href="{browser_detail}"' in roster and f'href="{browser_team_catalog}"' in roster
    team_projects_page = browser_team_catalog + "/" + team["slug"] + "/projects"
    assert f'href="{team_projects_page}"' in roster
    _, projects = owner.request(team_projects_page)
    assert "No team projects" in projects and f'href="{team_members_page}"' in projects
    owner.request(browser_team_catalog + "/missing/members", 404)
    owner.request(team_catalog_path, 409, method="POST", payload={"slug": team["slug"]})
    assert owner.document(team_catalog_path) == [team]
    team_detail_root = f"/api/0/teams/{organization['slug']}/"
    assert owner.document(team_detail_root + team["slug"] + "/") == team
    owner.request(team_detail_root + team["slug"] + "/", 403, headers=member_auth)
    owner.request(team_detail_root + "missing/", 404)
    browser_create_team = browser_team_catalog + "/new"
    assert f'href="{browser_create_team}">New team</a>' in teams_page
    _, new_team_form = owner.request(browser_create_team)
    assert "Create Team" in new_team_form and 'name="slug"' in new_team_form
    _, created_team_page = owner.request(browser_create_team, method="POST", form={"slug": "Replacement-Browser_Team"})
    assert "#Replacement-Browser_Team" in created_team_page
    browser_team, original_team = owner.document(team_catalog_path)
    assert original_team == team and browser_team["slug"] == "Replacement-Browser_Team"
    assert browser_team["isMember"] and browser_team["memberCount"] == 1 and browser_team["projects"] == []
    old_browser_team = team_detail_root + browser_team["slug"] + "/"
    owner.request(old_browser_team, 409, method="PUT", payload={"slug": team["slug"]})
    team_payload = {"slug": "Replacement-Renamed_Browser_Team"}
    saved_browser_team = owner.document(old_browser_team, method="PUT", payload=team_payload)
    assert saved_browser_team == browser_team | team_payload
    owner.request(old_browser_team, 404)
    browser_team = saved_browser_team
    assert owner.document(team_detail_root + browser_team["slug"] + "/") == browser_team
    browser_settings_path = browser_team_catalog + "/" + browser_team["slug"] + "/settings"
    _, browser_team_settings = owner.request(browser_settings_path)
    assert "Save slug" in browser_team_settings and 'value="Replacement-Renamed_Browser_Team"' in browser_team_settings
    browser_slug = "Replacement-Settings_Renamed"
    _, browser_saved = owner.request(browser_settings_path, method="POST", form={"slug": browser_slug})
    assert f'value="{browser_slug}"' in browser_saved
    owner.request(browser_settings_path, 404)
    browser_team = browser_team | {"slug": browser_slug}
    assert owner.document(team_detail_root + browser_slug + "/") == browser_team
    assert owner.document(team_catalog_path) == [browser_team, team]
    renamed = owner.document(organization_detail_path)
    assert renamed["teams"] == [{field: value for field, value in row.items() if field != "projects"}
                                for row in (team, browser_team)]
    owner_with_team = owner.document(detail_path, headers=member_auth)
    assert owner_with_team == detail | {"teams": [team["slug"], browser_team["slug"]]}
    state["organization_creation"] = {"credentials": credentials, "organization": renamed, "team": team, "browser_team": browser_team,
                                      "member_catalog": {"path": member_path, "headers": member_auth, "rows": members,
                                                         "detail_path": detail_path, "detail": owner_with_team}}
    print("GoodSentry created an isolated organization and team for a newly registered owner.")


def verify_reference_organization_creation(state):
    fixture = state["organization_creation"]
    owner = session_check.Browser(base)
    catalog = fixture["member_catalog"]
    assert owner.document(catalog["path"], headers=catalog["headers"]) == catalog["rows"]
    assert owner.document(catalog["detail_path"], headers=catalog["headers"]) == catalog["detail"]
    owner.request(session_check.SESSION_API, 401)
    owner.request(session_check.ACCOUNT_API + "/login", method="POST", payload=fixture["credentials"])
    created = fixture["organization"]
    endpoint = session_check.ORGANIZATIONS + created["slug"] + "/"
    current = owner.document(endpoint)
    assert set(current["access"]) == set(created["access"])
    assert {k: v for k, v in current.items() if k != "access"} == {k: v for k, v in created.items() if k != "access"}
    assert owner.document(endpoint + "teams/") == [fixture["browser_team"], fixture["team"]]
    team_detail_root = f"/api/0/teams/{created['slug']}/"
    for team in (fixture["browser_team"], fixture["team"]):
        assert owner.document(team_detail_root + team["slug"] + "/") == team
    owner.request(team_detail_root + "Replacement-Browser_Team/", 404)
    owner.request(team_detail_root + "Replacement-Renamed_Browser_Team/", 404)
    member, = owner.document(endpoint + "members/")
    assert member["email"] == fixture["credentials"]["email"]
    assert member["role"] == "owner" and member["isOwner"] is True
    print("GlitchTip read the organization created by GoodSentry with its original owner record.")


def candidate_relay_configured():
    return any((os.environ.get("REPLACEMENT_ACCOUNT_EMAIL_URL", "smtp://smtp:1025"),
                os.environ.get("REPLACEMENT_ACCOUNT_EMAIL_HOST"),
                os.environ.get("REPLACEMENT_ACCOUNT_EMAIL_PORT")))


def captured_candidate_email():
    stack = "goodsentry-ref-" + run.name.rsplit(".", 1)[-1].lower()
    captured = subprocess.check_output(
        ["docker", "exec", stack + "-smtp-1", "python3", "-c",
         'import pathlib; print(*(p.read_text() for p in pathlib.Path("/tmp/goodsentry-fixture-mail").glob("*.json")), sep=chr(10))'],
        text=True, timeout=10,
    )
    return [json.loads(line) for line in captured.splitlines() if line]


def verify_secondary_email_resend(state, phase, owner, observer):
    emails = "/api/0/users/me/emails/"
    confirm = emails + "confirm/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    reference_email = "resend-in-reference@example.com"
    candidate_email = "resend-in-candidate@example.com"
    rejected = "candidate-resend-rejected@example.com"
    fixture_name = "secondary_email_resend"

    def addresses(client):
        return {row["email"]: row for row in client.document(emails)}

    observer_id = observer.document("/api/0/users/me/")["id"]
    observer_address = observer.document("/api/0/users/me/")["email"]
    foreign_selector = f"/api/0/users/{observer_id}/emails/confirm/"
    if phase == "reference":
        original = delivered_account_email_key(owner, reference_email)
        delivered_account_email_key(owner, candidate_email)
        delivered_account_email_key(owner, rejected)
        before = addresses(owner)
        time.sleep(1.1)
        started = datetime.now(timezone.utc).isoformat()
        assert owner.request(foreign_selector, 204, method="POST", payload={"email": reference_email})[1] == ""
        key = reference_email_confirmation_key_since(started)
        assert key != original
        assert addresses(owner) == before
        state[fixture_name] = {"reference_key": key}
    fixture = state[fixture_name]

    other_before = addresses(observer)
    if phase == "candidate":
        owner.document(verify, method="POST", payload={"key": fixture["reference_key"]})
        assert addresses(owner)[reference_email]["isVerified"]
        before = addresses(owner)
        mail_count = len(captured_candidate_email())
        owner.request(confirm, 404, method="POST", payload={"email": observer_address})
        owner.request(foreign_selector, 404, method="POST", payload={"email": observer_address})
        owner.request(confirm, 404, method="POST", payload={"email": "missing-resend@example.com"})
        owner.request(confirm, 422, method="POST", payload={"email": "invalid"})
        owner.request(confirm, 422, method="POST", payload={})
        owner.request("/api/0/users/unknown/emails/confirm/", 422, method="POST", payload={"email": candidate_email})
        public = session_check.Browser(base)
        public.request(confirm, 401, method="POST", payload={"email": candidate_email})
        public.request(confirm, 403, method="POST", payload={"email": candidate_email}, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        assert len(captured_candidate_email()) == mail_count
        assert owner.request(foreign_selector, 204, method="POST",
                             payload={"email": "resend-in-candidate@EXAMPLE.COM"})[1] == ""
        assert owner.request(confirm, 204, method="POST", payload={"email": reference_email})[1] == ""
        if candidate_relay_configured():
            owner.request(confirm, 500, method="POST", payload={"email": rejected})
            records = captured_candidate_email()
            assert len(records) == mail_count + 2
            for address in (reference_email, candidate_email):
                message, = [item for item in records if item["recipient"] == address]
                link, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', message["message"])
                if address == candidate_email:
                    fixture["candidate_key"] = unquote(link)
                else:
                    used = owner.document(verify, 400, method="POST", payload={"key": unquote(link)})
                    assert used["errors"][0]["code"] == "invalid_or_expired_key"
        else:
            assert owner.request(confirm, 204, method="POST", payload={"email": rejected})[1] == ""
            assert len(captured_candidate_email()) == mail_count
        assert addresses(owner) == before

    if phase == "return":
        assert addresses(owner)[reference_email]["isVerified"]
        assert not addresses(owner)[candidate_email]["isVerified"]
        if "candidate_key" in fixture:
            owner.document(verify, method="POST", payload={"key": fixture["candidate_key"]})
            assert addresses(owner)[candidate_email]["isVerified"]
        assert not addresses(owner)[rejected]["isVerified"]
    assert addresses(observer) == other_before
    print(f"Secondary email resend in {phase} preserved owned rows and account separation.")


def verify_secondary_email_addition_portal(state, phase, owner, observer):
    emails = "/api/0/users/me/emails/"
    profile = "/profile"
    form = profile + "/emails/add"
    verify = session_check.ACCOUNT_API + "/email/verify"
    reference_email = "profile-add-in-reference@example.com"
    candidate_email = "profile-add-in-candidate@example.com"
    rejected = "candidate-profile-add-rejected@example.com"
    fixture_name = "secondary_email_addition_portal"

    def addresses(client):
        return {row["email"]: row for row in client.document(emails)}

    if phase == "reference":
        state[fixture_name] = {"reference_key": delivered_account_email_key(owner, reference_email)}
    fixture = state[fixture_name]
    other_before = addresses(observer)
    before = addresses(owner)
    if phase == "candidate":
        owner.document(verify, method="POST", payload={"key": fixture["reference_key"]})
        _, page = owner.request(profile)
        assert f'action="{form}"' in page and '<label for="profile-new-email">Email address</label>' in page
        assert 'type="email" name="email"' in page and "Add email" in page
        public = session_check.Browser(base)
        public.request(form, 401, method="POST", form={"email": candidate_email})
        public.request(form, 401, method="POST", form={"email": candidate_email}, headers=candidate_authorization())
        owner.request(form, 403, method="POST", form={"email": candidate_email}, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        _, invalid = owner.request(form, 422, method="POST", form={"email": "malformed"})
        assert "Enter a valid email address." in invalid and 'aria-invalid="true"' in invalid
        owner.request(form, 422, method="POST", form={})
        assert candidate_email not in addresses(owner)
        count = len(captured_candidate_email())

        _, accepted = owner.request(form, method="POST", form={"email": "profile-add-in-candidate@EXAMPLE.COM"})
        assert "Email address added." in accepted and candidate_email in accepted
        assert addresses(owner)[candidate_email] == {"email": candidate_email, "isPrimary": False, "isVerified": False}
        _, reloaded = owner.request(profile)
        assert candidate_email in reloaded
        _, duplicate = owner.request(form, 400, method="POST", form={"email": candidate_email})
        assert "This email address is already registered." in duplicate
        assert candidate_email not in observer.request(profile)[1]
        if candidate_relay_configured():
            _, failed = owner.request(form, 500, method="POST", form={"email": rejected})
            assert "Email address added. Confirmation delivery failed." in failed
            assert addresses(owner)[rejected]["isVerified"] is False
            records = captured_candidate_email()
            assert len(records) == count + 1
            message, = [item for item in records if item["recipient"] == candidate_email]
            key, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', message["message"])
            fixture["candidate_key"] = unquote(key)
        else:
            assert len(captured_candidate_email()) == count

    if phase == "return":
        assert before[reference_email]["isVerified"]
        assert not before[candidate_email]["isVerified"]
        if "candidate_key" in fixture:
            owner.document(verify, method="POST", payload={"key": fixture["candidate_key"]})
            assert addresses(owner)[candidate_email]["isVerified"]
            assert not addresses(owner)[rejected]["isVerified"]

    current = addresses(owner)
    primary = owner.document("/api/0/users/me/")["email"]
    assert current[primary] == before[primary] and current[primary]["isPrimary"]
    assert addresses(observer) == other_before
    print(f"Profile secondary email addition in {phase} preserved the primary and other account.")


def verify_secondary_email_resend_portal(state, phase, owner, observer):
    emails = "/api/0/users/me/emails/"
    profile = "/profile"
    browser_action = profile + "/emails/resend"
    verify = session_check.ACCOUNT_API + "/email/verify"
    reference_email = "profile-resend-in-reference@example.com"
    candidate_email = "profile-resend-in-candidate@example.com"
    rejected = "candidate-profile-resend-rejected@example.com"
    fixture_name = "secondary_email_resend_portal"

    def addresses(client):
        return {row["email"]: row for row in client.document(emails)}

    if phase == "reference":
        delivered_account_email_key(owner, reference_email)
        delivered_account_email_key(owner, candidate_email)
        delivered_account_email_key(owner, rejected)
        before = addresses(owner)
        started = datetime.now(timezone.utc).isoformat()
        owner.request(emails + "confirm/", 204, method="POST", payload={"email": reference_email})
        state[fixture_name] = {"reference_key": reference_email_confirmation_key_since(started)}
        assert addresses(owner) == before
    fixture = state[fixture_name]
    other_before = addresses(observer)
    if phase == "candidate":
        owner.document(verify, method="POST", payload={"key": fixture["reference_key"]})
        before = addresses(owner)
        _, page = owner.request(profile)
        rows = re.findall(r'<li class="profile-email-row">(.*?)</li>', page, re.S)
        pending_row = next(row for row in rows if candidate_email in row)
        verified_row = next(row for row in rows if reference_email in row)
        assert f'action="{browser_action}"' in pending_row and "Resend confirmation" in pending_row
        assert "Resend confirmation" not in verified_row
        primary = next(row for row in before.values() if row["isPrimary"])
        primary_row = next(row for row in rows if primary["email"] in row)
        assert ("Resend confirmation" in primary_row) == (not primary["isVerified"])
        outsider_email = observer.document("/api/0/users/me/")["email"]
        accepted = {"email": candidate_email}
        public = session_check.Browser(base)
        count = len(captured_candidate_email())
        public.request(browser_action, 401, method="POST", form=accepted)
        public.request(browser_action, 401, method="POST", form=accepted, headers=candidate_authorization())
        observer.request(browser_action, 404, method="POST", form=accepted)
        owner.request(browser_action, 404, method="POST", form={"email": outsider_email})
        owner.request(browser_action, 404, method="POST", form={"email": reference_email})
        owner.request(browser_action, 422, method="POST", form={"email": "invalid"})
        owner.request(browser_action, 403, method="POST", form=accepted, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        assert len(captured_candidate_email()) == count
        _, result = owner.request(browser_action, method="POST", form={"email": "profile-resend-in-candidate@EXAMPLE.COM"})
        assert candidate_email in result and addresses(owner) == before
        if candidate_relay_configured():
            assert "Confirmation email sent." in result
            _, failed = owner.request(browser_action, 500, method="POST", form={"email": rejected})
            assert "Confirmation email could not be sent." in failed
            messages = captured_candidate_email()
            assert len(messages) == count + 1
            message, = [item for item in messages if item["recipient"] == candidate_email]
            key, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', message["message"])
            fixture["candidate_key"] = unquote(key)
        else:
            assert "Email delivery is disabled." in result
            assert len(captured_candidate_email()) == count
        assert addresses(owner) == before
        assert candidate_email not in observer.request(profile)[1]
    if phase == "return":
        current = addresses(owner)
        assert current[reference_email]["isVerified"]
        assert not current[candidate_email]["isVerified"]
        if "candidate_key" in fixture:
            owner.document(verify, method="POST", payload={"key": fixture["candidate_key"]})
            assert addresses(owner)[candidate_email]["isVerified"]
        assert not addresses(owner)[rejected]["isVerified"]
    assert addresses(observer) == other_before
    print(f"Profile confirmation resend in {phase} preserved the pending states and account isolation.")


def verify_primary_email_resend(state, phase, reference_owner, api_owner, profile_owner, verified_owner):
    emails = "/api/0/users/me/emails/"
    profile_api = "/api/0/users/me/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    resend = emails + "confirm/"
    action = "/profile/emails/resend"
    accounts = (reference_owner, api_owner, profile_owner, verified_owner)
    original = [account.document(profile_api) for account in accounts]
    recipient = [profile["email"] for profile in original]
    assert len(set(recipient)) == len(accounts)

    def rows():
        return [{row["email"]: row for row in account.document(emails)} for account in accounts]

    def confirmed(snapshot, *indices):
        return [{**addresses, recipient[i]: {**addresses[recipient[i]], "isVerified": True}}
                if i in indices else addresses for i, addresses in enumerate(snapshot)]

    before = rows()
    for i, addresses in enumerate(before):
        assert addresses[recipient[i]]["isPrimary"]
    state_key = "primary_email_resend"
    if phase == "reference":
        assert [addresses[recipient[i]]["isVerified"] for i, addresses in enumerate(before)] == [False, False, False, True]
        started = datetime.now(timezone.utc).isoformat()
        assert reference_owner.request(resend, 204, method="POST", payload={"email": recipient[0]})[1] == ""
        state[state_key] = {"before": before, "reference_key": reference_email_confirmation_key_since(started)}
        assert rows() == before

    fixture = state[state_key]
    initial = fixture["before"]
    if phase == "candidate":
        assert before == initial
        reference_owner.document(verify, method="POST", payload={"key": fixture["reference_key"]})
        after_reference = confirmed(initial, 0)
        assert rows() == after_reference

        def primary_row(account, address):
            _, page = account.request("/profile")
            blocks = re.findall(r'<li class="profile-email-row">(.*?)</li>', page, re.S)
            return next(block for block in blocks if address in block)

        pending_row = primary_row(profile_owner, recipient[2])
        assert "Primary" in pending_row and "Unverified" in pending_row
        assert f'action="{action}"' in pending_row and "Resend confirmation" in pending_row
        verified_row = primary_row(verified_owner, recipient[3])
        assert "Verified" in verified_row and "Resend confirmation" not in verified_row
        previous_mail = captured_candidate_email()
        assert all(message["recipient"] not in recipient[1:] for message in previous_mail)
        count = len(previous_mail)
        public = session_check.Browser(base)
        public.request(resend, 401, method="POST", payload={"email": recipient[1]})
        public.request(action, 401, method="POST", form={"email": recipient[2]})
        api_owner.request(resend, 404, method="POST", payload={"email": recipient[2]})
        profile_owner.request(action, 404, method="POST", form={"email": recipient[1]})
        verified_owner.request(action, 404, method="POST", form={"email": recipient[3]})
        profile_owner.request(action, 403, method="POST", form={"email": recipient[2]},
                              headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        assert len(captured_candidate_email()) == count
        assert api_owner.request(resend, 204, method="POST", payload={"email": recipient[1]})[1] == ""
        assert verified_owner.request(resend, 204, method="POST", payload={"email": recipient[3]})[1] == ""
        _, sent = profile_owner.request(action, method="POST", form={"email": recipient[2]})
        records = captured_candidate_email()
        if candidate_relay_configured():
            assert "Confirmation email sent." in sent
            assert len(records) == count + 3
            keys = []
            for address in recipient[1:]:
                message, = [item for item in records if item["recipient"] == address]
                key, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', message["message"])
                keys.append(unquote(key))
            fixture["candidate_keys"] = keys[:2]
            used = verified_owner.document(verify, 400, method="POST", payload={"key": keys[2]})
            assert used["errors"][0]["code"] == "invalid_or_expired_key"
        else:
            assert "Email delivery is disabled." in sent
            assert len(records) == count
        assert rows() == after_reference

    if phase == "return":
        assert before == confirmed(initial, 0)
        keys = fixture.get("candidate_keys")
        if keys:
            for account, key in zip((api_owner, profile_owner), keys):
                response = account.document(verify, method="POST", payload={"key": key})
                assert response["meta"]["is_authenticated"] is True
            assert rows() == confirmed(initial, 0, 1, 2)
    assert [account_profile_snapshot(account.document(profile_api)) for account in accounts] == [
        account_profile_snapshot(profile) for profile in original
    ]
    print(f"Primary confirmation resend in {phase} preserved address rows until redemption and kept account identity.")


def verify_account_password_change(state, phase, owner, credentials, other):
    profile = "/api/0/users/me/"
    tokens = "/api/0/api-tokens/"
    action = "/_allauth/browser/v1/account/password/change"
    state_key = "existing_account_password_change"
    observed = account_profile_snapshot(owner.document(profile))
    outside = account_profile_snapshot(other.document(profile))
    token = owner.document(tokens)[0]
    assert observed["id"] != outside["id"]
    if phase == "reference":
        state[state_key] = {"profile": observed, "other": outside, "token": token}
    fixture = state[state_key]
    assert observed == fixture["profile"] and outside == fixture["other"]
    assert token == fixture["token"]

    public = session_check.Browser(base)
    if phase != "candidate":
        public.request(session_check.SESSION_API, 401)
    bearer = release_bearer(token["token"])

    if phase != "return":
        previous = credentials["password"]
        replacement = token_urlsafe(32)
        fields = {"current_password": " " + previous + " ", "new_password": " " + replacement + " "}
        for headers in ({}, bearer):
            signed_out = public.document(action, 401, method="POST", payload=fields, headers=headers)
            assert not signed_out["meta"]["is_authenticated"]
            assert "login" in {flow["id"] for flow in signed_out["data"]["flows"]}
        if phase == "candidate":
            owner.request(action, 403, method="POST", payload=fields,
                          headers={"Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site"})
        wrong = owner.document(action, 400, method="POST",
                               payload={**fields, "current_password": "ordinary-incorrect-password"})
        assert [(issue["param"], issue["code"]) for issue in wrong["errors"]] == [
            ("current_password", "enter_current_password"),
        ]
        missing = owner.document(action, 400, method="POST", payload={})
        assert [(issue["param"], issue["code"]) for issue in missing["errors"]] == [
            ("current_password", "required"), ("new_password", "required"),
        ]

        cookie_name = "goodsentry_session" if phase == "candidate" else "sessionid"
        prior = next(cookie.value for cookie in owner.cookies if cookie.name == cookie_name)
        done = owner.document(action, method="POST", payload=fields)
        new_cookie = next(cookie.value for cookie in owner.cookies if cookie.name == cookie_name)
        assert prior != new_cookie
        assert done["status"] == 200 and done["meta"]["is_authenticated"]
        user = done["data"]["user"]
        assert str(user["id"]) == observed["id"] and user["email"] == observed["email"]
        assert user["has_usable_password"] is True
        assert any(method["method"] == "password" and isinstance(method["at"], (float, int))
                   for method in done["data"]["methods"])

        credentials["password"] = replacement
        if phase == "candidate":
            public.request("/login", 401, method="POST", form={"identity": credentials["email"], "password": previous})

    assert account_profile_snapshot(owner.document(profile)) == observed
    assert account_profile_snapshot(other.document(profile)) == outside
    assert owner.document(tokens) == [token]
    assert account_profile_snapshot(public.document(profile, headers=bearer)) == observed
    print(f"Password change in {phase} preserved account identity, profile, API token and the other account.")


def verify_account_profile_password(state, phase, owner, credentials, other):
    portal = "/profile"
    action = portal + "/password"
    profile = "/api/0/users/me/"
    tokens = "/api/0/api-tokens/"
    observation = [account_profile_snapshot(account.document(profile)) for account in (owner, other)]
    assert observation[0]["id"] != observation[1]["id"]
    token = account_token_metadata(owner.document(tokens)[0])
    state_key = "existing_profile_password"
    if phase == "reference":
        state[state_key] = {"profiles": observation, "token": token}
    fixture = state[state_key]
    assert observation == fixture["profiles"] and token == fixture["token"]

    if phase == "reference":
        replacement = token_urlsafe(32)
        checked = owner.document("/_allauth/browser/v1/account/password/change", method="POST",
                                 payload={"current_password": credentials["password"], "new_password": replacement})
        assert str(checked["data"]["user"]["id"]) == observation[0]["id"]
        credentials["password"] = replacement

    if phase == "candidate":
        previous = credentials["password"]
        replacement = token_urlsafe(32)
        mismatch = token_urlsafe(32)
        public = session_check.Browser(base)
        fields = {"current_password": previous, "new_password": replacement, "new_password2": replacement}
        public.request(action, 401, method="POST", form=fields)
        public.request(action, 401, method="POST", form=fields, headers=candidate_authorization())
        owner.request(action, 403, method="POST", form=fields, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        _, page = owner.request(portal)
        assert f'action="{action}"' in page
        assert 'autocomplete="current-password"' in page and page.count('autocomplete="new-password"') == 2

        _, rejected = owner.request(action, 400, method="POST", form={**fields, "new_password2": mismatch})
        assert "Your passwords don't match." in html.unescape(rejected)
        assert 'aria-invalid="true"' in rejected
        _, wrong = owner.request(action, 400, method="POST",
                                 form={**fields, "current_password": "ordinary-incorrect-password"})
        assert "Please type your current password." in wrong
        assert 'aria-invalid="true"' in wrong
        for document in (rejected, wrong):
            assert all(secret not in document for secret in (previous, replacement, mismatch))
        _, saved = owner.request(action, method="POST", form=fields)
        assert "Your new password has been saved." in saved
        assert all(secret not in saved for secret in (previous, replacement, mismatch))
        credentials["password"] = replacement
        public.request("/login", 401, method="POST", form={"identity": credentials["email"], "password": previous})

    assert [account_profile_snapshot(account.document(profile)) for account in (owner, other)] == observation
    assert account_token_metadata(owner.document(tokens)[0]) == token
    print(f"Profile password change in {phase} preserved identity and the account API token.")


def verify_account_notification_default(state, phase, owner, other):
    profile = "/api/0/users/me/"
    route = profile + "notifications/"
    snapshots = [account_profile_snapshot(account.document(profile)) for account in (owner, other)]
    assert snapshots[0]["id"] != snapshots[1]["id"]
    other_path = f"/api/0/users/{snapshots[1]['id']}/notifications/"
    public = session_check.Browser(base)
    if phase != "candidate":
        public.request(session_check.SESSION_API, 401)

    def observed():
        return [account.document(route) for account in (owner, other)]

    def preference(value):
        return {"subscribeByDefault": value}

    true, false = preference(True), preference(False)
    if phase == "reference":
        assert observed() == [true, true]
        assert owner.document(other_path, method="PUT", payload=false) == false
        assert observed() == [false, true]
        state["account_notification_default"] = {"profiles": snapshots}
    assert snapshots == state["account_notification_default"]["profiles"]
    public.request(route, 401)
    public.request(route, 401, method="PUT", payload=false)
    assert owner.document(other_path) == owner.document(route)
    owner.request("/api/0/users/unknown/notifications/", 422)
    owner.request("/api/0/users/unknown/notifications/", 422, method="PUT", payload=true)

    if phase == "candidate":
        assert observed() == [false, true]
        public.request(route, 401, method="PUT", payload=true, headers=candidate_authorization())
        owner.request(route, 403, method="PUT", payload=true, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        for malformed, expected in ((None, "bool_type"), ("bad", "bool_parsing"), (3, "bool_parsing"), ([], "bool_type")):
            error = owner.document(route, 422, method="PUT", payload=preference(malformed))["detail"][0]
            assert error["type"] == expected and error["loc"] == ["body", "payload", "subscribeByDefault"]
        missing = owner.document(route, 422, method="PUT")["detail"][0]
        assert missing["type"] == "missing" and missing["loc"] == ["body", "payload"]
        assert observed() == [false, true]
        assert owner.document(route, method="PUT", payload={}) == true
        assert owner.document(route, method="PUT", payload={"subscribe_by_default": False}) == false
        assert owner.document(route, method="PUT", payload=[]) == true
        assert owner.document(route, method="PUT", payload=preference(0.0)) == false
        assert owner.document(other_path, method="PUT", payload={
            "subscribeByDefault": "YES", "subscribe_by_default": False, "name": "ignored",
        }) == true
        assert observed() == [true, true]

        token = other.document("/api/0/api-tokens/")[0]["token"]
        headers = release_bearer(token)
        assert owner.document(route, method="PUT", payload=preference(0), headers=headers) == false
        assert owner.document(route, headers=headers) == false
        assert public.document(route, headers=headers) == false
        assert observed() == [true, false]
        with owner.opener.open(base + route, timeout=5) as response:
            assert "no-store" in response.headers.get("Cache-Control", "")
    if phase == "return":
        assert observed() == [true, false]
    assert [account_profile_snapshot(account.document(profile)) for account in (owner, other)] == snapshots
    print(f"Default account notifications in {phase} preserved the acting account, its other profile fields, and the other account's preference.")


def verify_account_profile_notification_default(state, phase, owner, other):
    api = "/api/0/users/me/notifications/"
    action = "/profile/notifications"
    identity = "/api/0/users/me/"
    ids = [account.document(identity)["id"] for account in (owner, other)]
    assert ids[0] != ids[1]
    state_key = "profile_notification_default"
    on, off = {"subscribeByDefault": True}, {"subscribeByDefault": False}

    def preferences():
        return [owner.document(api), other.document(api)]

    def selected(page, value):
        assert f'name="preference" value="{value}" aria-pressed="true"' in page
        opposite = "off" if value == "on" else "on"
        assert f'name="preference" value="{opposite}" aria-pressed="false"' in page

    if phase == "reference":
        state[state_key] = ids
        assert preferences() == [on, on]
        assert owner.document(api, method="PUT", payload=off) == off
        assert preferences() == [off, on]
    assert ids == state[state_key]

    if phase == "candidate":
        assert preferences() == [off, on]
        _, profile = owner.request("/profile")
        assert f'href="{action}"' in profile
        _, page = owner.request(action)
        assert "Project alerts" in page
        selected(page, "off")
        selected(other.request(action)[1], "on")

        public = session_check.Browser(base)
        public.request(action, 401)
        public.request(action, 401, headers=candidate_authorization())
        public.request(action, 401, method="POST", form={"preference": "on"})
        public.request(action, 401, method="POST", form={"preference": "on"}, headers=candidate_authorization())
        owner.request(action, 403, method="POST", form={"preference": "on"}, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        _, invalid = owner.request(action, 422, method="POST", form={"preference": "unknown"})
        assert "Select On or Off." in invalid
        selected(invalid, "off")
        assert preferences() == [off, on]

        for choice, value in (("on", on), ("off", off), ("on", on), ("on", on)):
            _, saved = owner.request(action, method="POST", form={"preference": choice})
            assert "Notification preference saved." in saved
            selected(saved, choice)
            assert preferences() == [value, on]
        selected(owner.request(action)[1], "on")

    if phase == "return":
        assert preferences() == [on, on]
    print(f"Profile default project alerts in {phase} preserved the independent account and acting identity.")


def verify_registered_email_signin(state, phase, owner, observer, credentials):
    profile = "/api/0/users/me/"
    emails = profile + "emails/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    fixture_name = "registered_email_signin"
    pending = "registered-pending-alias@example.com"
    shared = "registered-shared-alias@example.com"
    mixed = "RegisteredMixed-alias@example.com"
    verified = "registered-verified-alias@example.com"
    owner_id, observer_id = (client.document(profile)["id"] for client in (owner, observer))

    if phase == "reference":
        delivered_account_email_key(owner, pending)
        shared_key = delivered_account_email_key(owner, shared)
        delivered_account_email_key(observer, shared)
        for address in (mixed, verified):
            key = delivered_account_email_key(owner, address)
            owner.document(verify, method="POST", payload={"key": key})
        state[fixture_name] = {"shared_key": shared_key, "owner": owner_id, "other": observer_id, "return_alias": verified}
    fixture = state[fixture_name]
    assert owner_id == fixture["owner"] and observer_id == fixture["other"]

    def rows(client):
        return {row["email"]: row for row in client.document(emails)}

    first, second = (rows(client) for client in (owner, observer))
    assert not first[pending]["isVerified"] and first[verified]["isVerified"] and first[mixed]["isVerified"]
    assert not second[shared]["isVerified"]
    assert first[shared]["isVerified"] == (phase == "return")
    if phase == "candidate":
        def login(email, password, user_id=None, *, second_factor=False):
            browser = session_check.Browser(base)
            _, page = browser.request("/login", 200 if user_id or second_factor else 401,
                                      method="POST", form={"identity": email, "password": password})
            if user_id:
                assert browser.document(profile)["id"] == user_id
            else:
                browser.request(profile, 401)
                assert not any(cookie.name == "goodsentry_session" for cookie in browser.cookies)
                if second_factor:
                    assert "Verification code" in page and [cookie.name for cookie in browser.cookies] == ["goodsentry_totp"]
                else:
                    assert not list(browser.cookies)

        login(pending, credentials[0]["password"], owner_id)
        login(verified.upper(), credentials[0]["password"], owner_id)
        login(mixed, credentials[0]["password"])
        login(shared, credentials[0]["password"], owner_id)
        login(shared, credentials[1]["password"], observer_id)
        login(shared, "wrong-password-for-fixture")
        assert rows(owner) == first and rows(observer) == second
        owner.document(verify, method="POST", payload={"key": fixture["shared_key"]})
        login(shared, credentials[0]["password"], owner_id)
        login(shared, credentials[1]["password"])
        login(credentials[1]["email"], credentials[1]["password"], observer_id)
        if "session_fixture" in state:
            login("scoped-mfa-alias@example.com", state["session_fixture"]["mfa"]["credentials"]["password"], second_factor=True)
        assert rows(owner) == {**first, shared: {**first[shared], "isVerified": True}}
        assert rows(observer) == second

    print(f"Registered email sign-in in {phase} preserved account identities, verification state and MFA scope.")


def verify_primary_email_promotion(state, phase, owner, observer, credentials):
    profile = "/api/0/users/me/"
    path = profile + "emails/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    first = "primary-promoted-in-reference@example.com"
    second = "primary-promoted-in-candidate@example.com"
    concurrent = "primary-concurrent-control@example.com"
    pending = "primary-pending-control@example.com"
    fixture_name = "primary_email_promotion"
    original = owner.document(profile)
    other = observer.document(profile)
    own_path = f"/api/0/users/{original['id']}/emails/"
    foreign_path = f"/api/0/users/{other['id']}/emails/"

    def rows(client):
        return {row["email"]: row for row in client.document(path)}

    def promote(client, address, expected=200, target=path):
        params = {"method": "PUT", "payload": {"email": address}}
        if expected == 200:
            return client.document(target, **params)
        return client.request(target, expected, **params)

    if phase == "reference":
        for address in (first, second, concurrent):
            key = delivered_account_email_key(owner, address)
            owner.document(verify, method="POST", payload={"key": key})
        delivered_account_email_key(owner, pending)
        state[fixture_name] = {"account": original["id"], "canonical_email": original["email"], "rows": rows(owner)}
    fixture = state[fixture_name]
    assert original["id"] == fixture["account"] and original["email"] == fixture["canonical_email"]

    def expected_addresses(primary):
        return {email: {**row, "isPrimary": email == primary} for email, row in fixture["rows"].items()}

    other_before = rows(observer)
    if phase in ("reference", "candidate"):
        before = rows(owner)
        promote(owner, pending, 404)
        promote(owner, first, 404, foreign_path)
        promote(observer, first, 404)
        promote(owner, "unknown-verified@example.com", 404)
        promote(owner, "malformed", 422)
        owner.request(path, 422, method="PUT", payload={})
        promote(owner, first, 422, "/api/0/users/unknown/emails/")
        assert rows(owner) == before
        if phase == "candidate":
            assert before == expected_addresses(first)
            public = session_check.Browser(base)
            public.request(path, 401, method="PUT", payload={"email": second})
            owner.request(path, 403, method="PUT", payload={"email": second}, headers={
                "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
            })
            assert rows(owner) == before
            with ThreadPoolExecutor(max_workers=2) as tasks:
                results = list(tasks.map(lambda email: promote(owner, email), (second, concurrent)))
            assert results == [{"email": email, "isPrimary": True, "isVerified": True} for email in (second, concurrent)]
            after_concurrent = rows(owner)
            primary, = [row["email"] for row in after_concurrent.values() if row["isPrimary"]]
            assert primary in (second, concurrent)
            assert after_concurrent == expected_addresses(primary)

        selected = first if phase == "reference" else second
        result = promote(owner, f'Primary fixture <{selected.replace("example.com", "EXAMPLE.COM")}>', target=own_path)
        assert result == {"email": selected, "isPrimary": True, "isVerified": True}
        assert promote(owner, selected) == result
        if phase == "candidate":
            for email in (credentials["email"], second):
                client = session_check.Browser(base)
                client.request("/login", method="POST", form={"identity": email, "password": credentials["password"]})
                assert client.document(profile)["id"] == original["id"]
    assert rows(owner) == expected_addresses(first if phase == "reference" else second)
    assert rows(observer) == other_before
    latest = owner.document(profile)
    assert latest["id"] == original["id"] and latest["email"] == original["email"]
    print(f"Primary email promotion in {phase} preserved exactly one primary and the canonical account.")


def verify_primary_email_promotion_portal(state, phase, owner, observer):
    profile = "/profile"
    action = profile + "/emails/primary"
    api_profile = "/api/0/users/me/"
    emails = api_profile + "emails/"
    verify = session_check.ACCOUNT_API + "/email/verify"
    first = "portal-primary-in-reference@example.com"
    second = "portal-primary-in-candidate@example.com"
    pending = "portal-primary-pending-control@example.com"
    fixture_name = "primary_email_promotion_portal"
    original = owner.document(api_profile)

    def rows(client):
        return {row["email"]: row for row in client.document(emails)}

    if phase == "reference":
        for address in (first, second):
            key = delivered_account_email_key(owner, address)
            owner.document(verify, method="POST", payload={"key": key})
        delivered_account_email_key(owner, pending)
        state[fixture_name] = {"rows": rows(owner), "id": original["id"], "email": original["email"]}
        result = owner.document(emails, method="PUT", payload={"email": first})
        assert result == {"email": first, "isVerified": True, "isPrimary": True}
    fixture = state[fixture_name]
    assert original["id"] == fixture["id"] and original["email"] == fixture["email"]

    def expected_addresses(primary):
        return {email: {**row, "isPrimary": email == primary} for email, row in fixture["rows"].items()}

    def listed_addresses(page):
        return re.findall(r'<li class="profile-email-row">(.*?)</li>', page, re.S)

    other_before = rows(observer)
    if phase == "candidate":
        assert rows(owner) == expected_addresses(first)
        _, page = owner.request(profile)
        listed = listed_addresses(page)
        assert first in listed[0] and "Primary" in listed[0]
        assert "Make primary" not in listed[0]
        eligible = next(row for row in listed if second in row)
        assert f'action="{action}"' in eligible and "Make primary" in eligible
        assert "Make primary" not in next(row for row in listed if pending in row)

        public = session_check.Browser(base)
        selection = {"email": second}
        public.request(action, 401, method="POST", form=selection)
        public.request(action, 401, method="POST", form=selection, headers=candidate_authorization())
        observer.request(action, 404, method="POST", form=selection)
        owner.request(action, 404, method="POST", form={"email": pending})
        owner.request(action, 404, method="POST", form={"email": observer.document(api_profile)["email"]})
        owner.request(action, 422, method="POST", form={"email": "not-an-email"})
        owner.request(action, 403, method="POST", form=selection, headers={
            "Origin": "https://unrelated.example", "Sec-Fetch-Site": "cross-site",
        })
        assert rows(owner) == expected_addresses(first)

        _, updated = owner.request(action, method="POST", form={"email": "portal-primary-in-candidate@EXAMPLE.COM"})
        assert f"{second} is now your primary email address." in updated
        assert second in listed_addresses(updated)[0]
        assert rows(owner) == expected_addresses(second)
        owner.request(action, method="POST", form=selection)
        _, reload = owner.request(profile)
        assert second in listed_addresses(reload)[0]
        assert second not in observer.request(profile)[1]

    assert rows(owner) == expected_addresses(first if phase == "reference" else second)
    assert rows(observer) == other_before
    latest = owner.document(api_profile)
    assert latest["id"] == original["id"] and latest["email"] == original["email"]
    print(f"Profile primary email promotion in {phase} preserved all address records and the canonical account.")


def verify_account_email_portal_list(client, expected):
    _, page = client.request("/profile")
    region = re.search(r'<section[^>]+aria-labelledby="profile-email-heading">(.*?)</section>', page, re.S)
    assert region is not None, "Profile email address section is missing"
    assert "Email addresses" in region[1]
    rows = re.findall(r'<li class="profile-email-row">(.*?)</li>', region[1], re.S)
    assert len(rows) == len(expected)
    ordered = sorted(expected, key=lambda address: (not address["isPrimary"], address["email"]))
    for row, address in zip(rows, ordered):
        assert html.escape(address["email"]) in row
        assert ("Primary" in row) == address["isPrimary"]
        status = "Verified" if address["isVerified"] else "Unverified"
        assert f">{status}<" in row


def assert_team_identities(observed, expected):
    assert sorted(observed, key=lambda row: row["id"]) == sorted(expected, key=lambda row: row["id"])


def verify_compressed_roundtrip(state, phase):
    for codec, formats in COMPRESSION_FORMATS.items():
        verify_compressed_codec(state, phase, codec, formats)


def verify_compressed_codec(state, phase, codec, formats):
    if phase == "reference":
        state[codec] = ingest_fixture_project(state["org"], "backend", codec + "-wire")
        state[codec]["statuses"] = {}
        state[codec]["events"] = []
    fixture = state[codec]

    if phase == "return":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_reference(state, fixture, transport, event_id, marker) == event_id
        verify_wire_capture_totals(state, fixture, phase)
        print(f"GlitchTip read both generations of {codec} captures after switching back.")
        return

    if phase == "candidate":
        for transport, event_id, marker in fixture["events"]:
            assert read_wire_capture_candidate(fixture, transport, event_id, marker) == event_id
    statuses = {}
    for transport in ("envelope", "store", "security"):
        for encoding in (*formats, "invalid-" + codec):
            marker = "wire" + phase + transport + encoding
            event_id, status, _, _ = send_ingest(fixture, transport, marker, encoding)
            statuses[f"{transport}/{encoding}"] = status
            if phase == "reference":
                print(f"Pinned {codec} {transport}/{encoding}: HTTP {status}")
            if phase == "candidate":
                assert status == fixture["statuses"][f"{transport}/{encoding}"], (transport, encoding, status)
            if encoding in formats:
                assert status == (201 if transport == "security" else 200), (transport, encoding, status)
                if phase == "reference":
                    observed = read_wire_capture_reference(state, fixture, transport, event_id, marker)
                else:
                    observed = read_wire_capture_candidate(fixture, transport, event_id, marker)
                fixture["events"].append([transport, observed, marker])
            else:
                assert status == 400, (transport, encoding, status)
    if phase == "reference":
        fixture["statuses"] = statuses
    verify_wire_capture_totals(state, fixture, phase)
    print(f"{codec} wire outcomes in {phase}: {statuses}")


def verify_browser_logs_shell(state):
    owner = sign_in_for_account_token_catalog({"credentials": {
        "email": "deployment-member@example.com",
        "password": (scratch / "deploy-member-password").read_text().strip(),
    }}, "candidate")
    slug = "comment-manager"
    request_path = f"/{slug}/logs"
    with owner.opener.open(Request(base + request_path), timeout=5) as response:
        assert response.status == 200
        csp = response.headers["Content-Security-Policy"]
        page = response.read().decode()
    assert "<h1>Logs</h1>" in page
    assert 'name="query"' in page and 'id="logs-more"' in page
    assert f'data-endpoint="/api/0/organizations/{slug}/logs/"' in page
    _, script = owner.request("/organization-logs.js")
    integrity = "sha256-" + base64.b64encode(sha256(script.encode()).digest()).decode()
    assert f'integrity="{integrity}"' in html.unescape(page)
    assert f"script-src '{integrity}'" in csp and "connect-src 'self'" in csp
    _, selected = owner.request(request_path + "?level=warning&level=info")
    assert 'name="level" value="warn" checked' in selected
    assert 'name="level" value="info" checked' in selected
    assert 'name="level" value="error" checked' not in selected
    print("GoodSentry rendered the selected browser log severity controls.")
    _, selected_service = owner.request(request_path + "?service=warehouse-west")
    assert 'name="service"' in selected_service
    assert 'value="warehouse-west" selected' in selected_service
    print("GoodSentry rendered the browser service selector and preserved its selected value.")
    project_id = next(fixture["group"]["id"] for fixture in state["comment_moderation"] if fixture["org"] == slug)
    foreign_id = state["mixed_sdk_envelope"]["project"]["id"]
    params = urlencode({"project": [project_id, foreign_id]}, doseq=True)
    _, selected_projects = owner.request(request_path + "?" + params)
    assert f'name="project" value="{project_id}" checked' in selected_projects
    assert f'Unavailable project ({foreign_id})' in selected_projects
    assert state["mixed_sdk_envelope"]["project"]["name"] not in selected_projects
    print("GoodSentry rendered scoped browser project controls and concealed foreign project metadata.")
    _, time_range = owner.request(request_path + "?start=now-1h")
    assert 'id="logs-time-range" name="start"' in time_range
    assert 'value="now-1h" selected' in time_range
    print("GoodSentry rendered browser log time-range presets and preserved the requested selection.")
    params = urlencode({"start": "2026-04-03T14:00:00Z", "end": "2026-04-03T14:30:00Z"})
    _, custom_range = owner.request(request_path + "?" + params)
    assert 'value="custom" selected' in custom_range
    assert 'id="logs-custom-start" type="datetime-local"' in custom_range
    assert 'id="logs-custom-end" type="datetime-local"' in custom_range
    print("GoodSentry rendered explicit browser log time bounds and the custom range dialog.")
    for days in (7, 14, 30):
        _, long_range = owner.request(request_path + f"?start=now-{days}d")
        assert f'value="now-{days}d" selected>Last {days} days' in long_range
    print("GoodSentry rendered the 7-, 14- and 30-day browser log range presets.")
    assert 'id="logs-project-search" type="search"' in selected_projects
    print("GoodSentry rendered project name search in the log browser.")
    assert 'id="logs-project-select-all" type="button"' in selected_projects
    assert 'id="logs-project-clear" type="button"' in selected_projects
    assert f'value="{project_id}" checked data-log-project-available' in selected_projects
    assert f'value="{foreign_id}" checked data-log-project-available' not in selected_projects
    print("GoodSentry rendered scoped bulk project selection controls in the log browser.")
    restricted = state["mixed_sdk_envelope"]["organization"]["slug"]
    owner.request(f"/{restricted}/logs", 404)
    print("GoodSentry served the scoped organization logs page and its integrity-checked script.")


state_path = scratch / "state.json"
def project_volume(state, category="error"):
    end = datetime.now(timezone.utc)
    start = end.replace(minute=0, second=0, microsecond=0) - timedelta(hours=3)
    params = urlencode({"project": state["projects"][project_slug], "category": category, "interval": "1h",
                        "field": "sum(quantity)", "start": start.isoformat(), "end": end.isoformat()})
    route = f"/api/0/organizations/{state['org']}/stats_v2/?{params}"
    data = json.loads(request(route, headers={"Authorization": "Bearer " + state["token"]}))
    series = data["groups"][0]["series"]["sum(quantity)"]
    assert len(series) == len(data["intervals"]) and series
    total = sum(value or 0 for value in series)
    if phase == "candidate":
        boundary = end - timedelta(days=42)
        for offset, status in ((1, 200), (0, 422)):
            window = urlencode({"project": state["projects"][project_slug], "category": "transaction",
                                "field": "sum(quantity)", "interval": "1h", "end": end.isoformat(),
                                "start": (boundary + timedelta(seconds=offset)).isoformat()})
            request(f"/api/0/organizations/{state['org']}/stats_v2/?{window}", status,
                    headers={"Authorization": "Bearer " + state["token"]})
        print("TransactionVolume hourly range verified", flush=True)
    print("ProjectHourly", phase, total, flush=True)
    return total


def verify_maintenance_activity(state):
    event_id = state["maintenance_event"]
    root = f"/api/0/projects/{state['org']}/{project_slug}/"
    event = read_project_event_by_path(root, event_id, release_bearer(state["token"]))
    entries = json.dumps(event["entries"])
    assert expected_message in entries and expected_frame in entries
    assert project_volume(state) == 1
    assert project_volume(state, "transaction") == 3
    print("ProjectPartitions", phase, project_slug, event_id, "message and frame, one error and three transactions")


if phase == "maintenance-seed":
    state = seed_state()
    state["written_logs"] = []
    state_path.write_text(json.dumps(state))
elif phase == "maintenance-ready":
    wait_for("/healthz", 204)
elif phase == "maintenance-write":
    state = json.loads(state_path.read_text())
    verify_candidate_window_log(state, previous_day=True)
    state["maintenance_event"] = send_exception(state, verify_receipt=True)
    subprocess.run([scratch / "transaction"], check=True, timeout=30, stdout=subprocess.DEVNULL,
                   env={**os.environ, "SENTRY_DSN": state["dsn"], "GOODSENTRY_TRANSACTION_VARIANT": "initial"})
    verify_maintenance_activity(state)
    state_path.write_text(json.dumps(state))
    print("The hourly worker made the preceding UTC day writable.")
elif phase == "maintenance-return":
    wait_for("/_health/", 200)
    state = json.loads(state_path.read_text())
    verify_window_log_on_return(state)
    verify_maintenance_activity(state)
    keys = json.loads(request(f"/api/0/projects/{state['org']}/{project_slug}/keys/", headers=release_bearer(state["token"])))
    assert keys[0]["dsn"]["public"] == state["dsn"]
    print("Returning reference read the prior-day log on the original database, URL and DSN.")
elif phase == "reference":
    state = seed_state()
    state["password_recovery"] = seed_password_recovery()
    state["existing_organization_invite"] = seed_existing_organization_invite()
    state["key_token"] = json.loads(request("/api/0/api-tokens/", 201, payload={
        "scopes": ["event:read", "project:admin"],
        "label": "replacement key verifier",
    }))["token"]
    seed_rotation(state)
    seed_environment(state)
    seed_grouping(state)
    seed_legacy_grouping(state)
    seed_legacy_custom_grouping(state)
    seed_legacy_request_grouping(state)
    seed_short_id(state)
    seed_environment_filter(state)
    seed_issue_status_filter(state)
    verify_issue_order(state)
    verify_reference_issue_search(state)
    verify_reference_tag_filters(state)
    seed_issue_status(state)
    seed_sdk_release(state)
    seed_manual_release(state)
    seed_release_deployment(state)
    seed_release_commits(state)
    seed_release_repository(state)
    seed_release_metadata(state)
    state["session_fixture"] = session_check.seed_reference(base, state, scratch / "fixture",
                                                         (scratch / "mfa-password").read_text().strip(),
                                                         (scratch / "mfa-seed").read_text(),
                                                         json.loads((scratch / "recovery-fixture").read_text()))
    seed_release_api(state)
    register_api_repositories(state, "reference")
    verify_repository_catalog(state, "reference")
    seed_issue_tag_api(state)
    seed_sdk_tag_roundtrip(state)
    verify_event_data_policy(state, "reference")
    verify_network_ip(state, "reference")
    seed_sdk_text_scrub(state)
    verify_csp_policy_roundtrip(state, "reference")
    verify_frame_policy_roundtrip(state, "reference")
    verify_frame_search(state, "reference")
    verify_hard_pause(state, "reference")
    verify_compressed_roundtrip(state, "reference")
    verify_partial_throttle(state, "reference")
    verify_body_sizes(state, "reference")
    latest = state["release_metadata"]["reference"]
    exercise_release_metadata_api(state, latest, latest, reference=True)
    print("GlitchTip release PUT updated explicit, null and omitted metadata through both scopes.")
    state["registered_api"] = {
        "reference": register_release_through_api(state, "api-created-in-reference@1", reference=True),
        "reference_parallel": register_release_concurrently(state, "api-created-concurrently-in-reference@1"),
    }
    print("GlitchTip registered a release and preserved its metadata through project and organization retries.")
    seed_release_catalog(state)
    seed_deploy_api(state)
    verify_project_key_detail(state, "reference")
    key_member = verify_project_key_create(state, "reference")
    key_member = verify_project_key_catalog(state, "reference", key_member)
    verify_project_key_revoke(state, "reference")
    verify_project_detail_read(state, "reference")
    project_owner = verify_project_metadata_update(state, "reference", key_member)
    verify_session_keys(state, "reference", project_owner, key_member)
    verify_project_team_attach(state, "reference")
    verify_session_project_teams(state, "reference", project_owner, key_member)
    verify_org_providers(state, "reference", project_owner, key_member)
    verify_project_team_detach(state, "reference")
    verify_project_team_catalog(state, "reference")
    verify_team_member_catalog(state, "reference")
    verify_team_project_catalog(state, "reference")
    verify_org_project_catalog(state, "reference")
    verify_account_project_catalog(state, "reference")
    verify_account_project_alert_preferences(state, "reference")
    verify_account_project_alert_preference_write(state, "reference")
    verify_account_profile_project_alerts(state, "reference")
    verify_team_project_create(state, "reference", key_member)
    verify_project_delete(state, "reference")
    verify_session_delete(state, "reference", project_owner, key_member)
    verify_project_portal_metadata(state, "reference")
    verify_project_portal_team_link(state, "reference")
    verify_project_portal_team_unlink(state, "reference")
    verify_project_portal_delete(state, "reference")
    token_observer = verify_account_token_catalog(state, "reference")
    verify_account_token_creation(state, "reference", token_observer)
    verify_account_token_revocation(state, "reference", token_observer)
    verify_account_token_portal_creation(state, "reference", token_observer)
    verify_account_token_portal_revocation(state, "reference", token_observer)
    profile_details = verify_account_profile_details(state, "reference")
    profile_edit_owner, profile_edit_other = verify_account_profile_update(state, "reference")
    profile_name_owner = verify_account_profile_portal_name(state, "reference")
    profile_zone_owner, profile_zone_other = verify_account_profile_portal_time_zone(state, "reference")
    profile_browsers = verify_account_profile_portal_theme(state, "reference")
    verify_account_email_addresses(state, "reference", *profile_browsers)
    verify_account_email_removal(state, "reference", profile_browsers[1])
    verify_account_email_portal_removal(state, "reference", profile_browsers[1])
    verify_secondary_email_confirmation(state, "reference", profile_name_owner, profile_browsers[1])
    verify_secondary_email_confirmation_portal(state, "reference", profile_name_owner,
                                            state["account_profile_portal_name"]["first"]["credentials"])
    verify_secondary_email_addition(state, "reference", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend(state, "reference", profile_name_owner, profile_browsers[1])
    verify_secondary_email_addition_portal(state, "reference", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend_portal(state, "reference", profile_name_owner, profile_browsers[1])
    verify_registered_email_signin(state, "reference", profile_name_owner, profile_zone_other, (
        state["account_profile_portal_name"]["first"]["credentials"],
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    ))
    verify_primary_email_promotion(state, "reference", profile_zone_owner, profile_zone_other,
                                   state["account_profile_portal_time_zone"]["first"]["credentials"])
    verify_primary_email_promotion_portal(state, "reference", profile_edit_owner, profile_zone_other)
    verify_primary_email_confirmation(
        state, "reference", *profile_details, profile_zone_other,
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    )
    verify_primary_email_resend(state, "reference", profile_edit_other, *profile_browsers, profile_details[0])
    verify_account_password_change(
        state, "reference", profile_details[0],
        state["account_profile_details"]["first"]["credentials"], profile_details[1],
    )
    verify_account_profile_password(
        state, "reference", profile_edit_other,
        state["account_profile_update"]["second"]["credentials"], profile_details[1],
    )
    verify_account_notification_default(state, "reference", *profile_details)
    verify_account_profile_notification_default(state, "reference", profile_edit_other, profile_browsers[0])
    seed_commit_api(state)
    seed_release_delete_api(state)
    seed_team_assignment(state)
    seed_team_delete_api(state)
    seed_organization_member_removal(state)
    seed_team_projects_browser_add(state)
    seed_team_projects_browser_remove(state)
    seed_named_release_resolution(state)
    seed_issue_commit_routes(state)
    seed_issue_comments(state)
    seed_issue_record_detail(state)
    seed_comment_moderation(state)
    seed_next_release_resolution(state)
    seed_person_assignment(state)
    state["before"] = send_exception(state)
    read_glitchtip(state, state["before"])
    assert project_volume(state) >= 1
    state["sdk_origin"] = sdk_provenance(state, "before")
    state["legacy_before"] = send_legacy_exception(state)
    read_glitchtip(state, state["legacy_before"])
    send_csp_report(state, "reference")
    state["csp_before"] = read_glitchtip_csp(state, "reference")
    state["browser_before"] = send_browser_events(state, "reference")
    read_browser_reference(state, state["browser_before"], "reference")
    verify_sdk_panel(state, "reference")
    verify_extra_panel(state, "reference")
    verify_user_summary(state, "reference")
    opt_out = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-opt-out")
    opt_out["browser_before"] = send_browser_events(opt_out, "policyoff")
    read_browser_reference(state, opt_out["browser_before"], "policyoff", opt_out["slug"], scrubbed=False)
    state["reports_before"] = send_reports(state, "reference")
    read_reference_reports(state, state["reports_before"], "reference")
    state["before_event_document"] = project_event_detail_document(state, state["legacy_before"])
    state["latest_issue_before"] = issue_latest_event_document(state, state["before_event_document"]["groupID"])
    state["issue_event_before"] = issue_event_detail_document(state, state["before_event_document"])
    state["issue_event_list_before"] = issue_event_list_row(state, state["issue_event_before"])
    state["issue_event_json_before"] = issue_event_export(state, state["issue_event_before"])
    state["issue_hash_before"] = issue_grouping_hashes(
        state, state["issue_event_before"], state["issue_event_json_before"])
    seed_hash_removal(state)
    seed_project_bulk_status(state)
    seed_project_issue_summaries(state)
    seed_project_issue_level_query(state)
    seed_project_issue_count_order(state)
    seed_project_issue_priority_order(state)
    seed_organization_issue_list(state)
    seed_hot_log_detail(state)
    configure_reference_log_policy(state)
    check_otlp_sdk_logs(state, "reference")
    capture_otlp_json_logs(state, "reference")
    seed_organization_log_resource_rows(state)
    seed_project_status_selection(state)
    seed_single_issue_status(state)
    seed_issue_named_release_status(state)
    verify_next_issue_resolution_api(state, candidate=False)
    verify_mixed_sdk_envelopes(base, "reference", state)
    verify_organization_environments(state, "reference")
    verify_project_environments(state, "reference")
    state_path.write_text(json.dumps(state))
elif phase == "candidate":
    state = json.loads(state_path.read_text())
    wait_for("/healthz", 204)
    before = project_event_detail_document(state, state["legacy_before"])
    assert before == state["before_event_document"]
    print("GoodSentry matched the pinned project event detail by SDK ID and server UUID.")
    project_event_list_matches_detail(state, before)
    print("GoodSentry listed the pinned error in the same scoped project.")
    assert issue_latest_event_document(state, before["groupID"]) == state["latest_issue_before"]
    print("GoodSentry matched the pinned latest issue event through both route forms.")
    assert issue_event_detail_document(state, before) == state["issue_event_before"]
    print("GoodSentry matched the pinned issue occurrence by both identifiers and route forms.")
    assert issue_event_list_row(state, before) == state["issue_event_list_before"]
    print("GoodSentry matched the pinned occurrence in both issue event lists.")
    assert issue_event_export(state, before) == state["issue_event_json_before"]
    print("GoodSentry matched the pinned raw issue event JSON by both identifiers.")
    assert issue_grouping_hashes(state, before, state["issue_event_json_before"]) == state["issue_hash_before"]
    print("GoodSentry matched the pinned issue grouping hashes and their latest events.")
    verify_hash_removal_in_candidate(state)
    verify_original_project_issue_summaries_in_candidate(state)
    verify_project_bulk_status_in_candidate(state)
    verify_updated_project_issue_summaries_in_candidate(state)
    verify_project_issue_id_filter(state, candidate=True)
    verify_project_issue_time_orders(state, candidate=True)
    verify_project_issue_status_queries(state, candidate=True)
    verify_project_status_selection_in_candidate(state)
    verify_single_issue_status_in_candidate(state)
    verify_issue_named_release_status_in_candidate(state)
    verify_candidate_environments(state)
    verify_candidate_grouping(state)
    verify_candidate_legacy_grouping(state)
    verify_candidate_legacy_custom_grouping(state)
    verify_candidate_legacy_request_grouping(state)
    verify_candidate_short_id(state)
    verify_candidate_status_filters_before_event(state)
    verify_issue_order(state, candidate=True)
    verify_candidate_issue_search(state)
    verify_project_issue_text_queries(state, candidate=True)
    verify_project_issue_event_queries(state, candidate=True)
    verify_project_issue_short_queries(state, candidate=True)
    verify_organization_issue_short_api(state, candidate=True)
    verify_project_issue_level_query(state, candidate=True)
    verify_project_issue_tag_presence(state, candidate=True)
    verify_project_issue_tag_values(state, candidate=True)
    verify_project_issue_first_seen_window(state, candidate=True)
    verify_project_issue_relative_window(state, candidate=True)
    verify_project_issue_count_order(state, candidate=True)
    verify_project_issue_priority_order(state, candidate=True)
    verify_organization_issue_list(state, candidate=True)
    verify_organization_issue_project_selection(state, candidate=True)
    verify_organization_issue_environment(state, candidate=True)
    verify_organization_issue_search(state, candidate=True)
    verify_organization_issue_event_query(state, candidate=True)
    verify_organization_issue_short_query(state, candidate=True)
    verify_organization_issue_date_window(state, candidate=True)
    verify_organization_issue_sort(state, candidate=True)
    verify_organization_issue_ids(state, candidate=True)
    verify_hot_log_detail(state, candidate=True)
    verify_hot_log_list(state, candidate=True)
    verify_candidate_log_envelope(state)
    verify_candidate_window_log(state)
    check_log_policy(state, "candidate")
    check_otlp_sdk_logs(state, "candidate")
    capture_otlp_json_logs(state, "candidate")
    verify_organization_log_stats(state, candidate=True)
    verify_organization_log_resources(state, candidate=True)
    verify_issue_tag_api(state, candidate=True)
    verify_portal_issue_tags(state)
    verify_candidate_tag_filters(state)
    verify_candidate_environment_filter(state)
    verify_issue_tag_api(state, candidate=True, recurred=True)
    verify_portal_issue_tags(state, recurred=True)
    verify_candidate_tag_filters(state, recurred=True)
    verify_candidate_sdk_tag_roundtrip(state)
    verify_event_data_policy(state, "candidate")
    verify_network_ip(state, "candidate")
    verify_candidate_sdk_text_scrub(state)
    verify_csp_policy_roundtrip(state, "candidate")
    verify_frame_policy_roundtrip(state, "candidate")
    verify_frame_search(state, "candidate")
    verify_hard_pause(state, "candidate")
    verify_compressed_roundtrip(state, "candidate")
    verify_partial_throttle(state, "candidate")
    verify_body_sizes(state, "candidate")
    opt_out = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-opt-out")
    opt_out["browser_after"] = send_browser_events(opt_out, "policyafter")
    by_event = {event_id: issue for issue, values in grouping_candidate_issues(opt_out).items() for event_id in values}
    for batch, marker in (("browser_before", "policyoff"), ("browser_after", "policyafter")):
        for kind, event_id in opt_out[batch].items():
            path = f"/projects/{opt_out['id']}/issues/{by_event[event_id]}/events/{event_id}"
            page = html.unescape(request(path, headers=candidate_authorization()))
            assert f"goodsentry browser {kind} {marker} é@exemple.test" in page
            read_browser_context_html(page, scrubbed=False)
    verify_candidate_status_filters_after_event(state)
    verify_project_issue_environment_rest(state, candidate=True)
    verify_issue_order(state, candidate=True, recurred=True)
    verify_candidate_issue_status(state)
    verify_candidate_sdk_release(state)
    verify_candidate_manual_release(state)
    verify_candidate_release_deployment(state)
    verify_candidate_release_commits(state)
    verify_repository_catalog(state, "candidate")
    register_api_repositories(state, "candidate")
    verify_candidate_release_repository(state)
    verify_candidate_release_metadata(state)
    metadata = state["release_metadata"]
    verify_release_api_document(state, metadata["candidate"])
    final = {"ref": "refs/tags/candidate-rest-update", "dateReleased": "2026-11-30T07:58:21.321Z"}
    exercise_release_metadata_api(state, metadata["candidate"], final)
    metadata["candidate"] = final
    print(f"GoodSentry updated {metadata['version']} using the existing release token.")
    exercise_candidate_registered_release(state)
    verify_switched_catalog(state, "reference")
    state["release_catalog"]["candidate"] = catalog_slice(state)
    verify_catalog_tied_timestamps(state)
    verify_candidate_deploy_api(state)
    verify_project_key_detail(state, "candidate")
    verify_project_key_catalog(state, "candidate-swap")
    verify_project_key_create(state, "candidate")
    key_member = verify_project_key_catalog(state, "candidate")
    verify_project_key_revoke(state, "candidate")
    verify_project_detail_read(state, "candidate")
    project_owner = verify_project_metadata_update(state, "candidate", key_member)
    verify_session_keys(state, "candidate", project_owner, key_member)
    verify_project_team_attach(state, "candidate")
    verify_session_project_teams(state, "candidate", project_owner, key_member)
    verify_org_providers(state, "candidate", project_owner, key_member)
    verify_project_team_detach(state, "candidate")
    verify_project_team_catalog(state, "candidate")
    verify_team_member_catalog(state, "candidate")
    verify_team_project_catalog(state, "candidate")
    verify_org_project_catalog(state, "candidate")
    verify_account_project_catalog(state, "candidate")
    verify_account_project_alert_preferences(state, "candidate")
    verify_account_project_alert_preference_write(state, "candidate")
    verify_account_profile_project_alerts(state, "candidate")
    verify_team_project_create(state, "candidate")
    verify_project_delete(state, "candidate")
    verify_session_delete(state, "candidate", project_owner, key_member)
    verify_project_portal_metadata(state, "candidate")
    verify_project_portal_team_link(state, "candidate")
    verify_project_portal_team_unlink(state, "candidate")
    verify_project_portal_delete(state, "candidate")
    token_observer = verify_account_token_catalog(state, "candidate")
    verify_account_token_creation(state, "candidate", token_observer)
    verify_account_token_revocation(state, "candidate", token_observer)
    verify_account_token_portal(state)
    verify_account_token_portal_creation(state, "candidate", token_observer)
    verify_account_token_portal_revocation(state, "candidate", token_observer)
    profile_details = verify_account_profile_details(state, "candidate")
    profile_edit_owner, profile_edit_other = verify_account_profile_update(state, "candidate")
    profile_name_owner = verify_account_profile_portal_name(state, "candidate")
    profile_zone_owner, profile_zone_other = verify_account_profile_portal_time_zone(state, "candidate")
    profile_browsers = verify_account_profile_portal_theme(state, "candidate")
    verify_account_email_addresses(state, "candidate", *profile_browsers)
    verify_account_email_removal(state, "candidate", profile_browsers[1])
    verify_account_email_portal_removal(state, "candidate", profile_browsers[1])
    verify_secondary_email_confirmation(state, "candidate", profile_name_owner, profile_browsers[1])
    verify_secondary_email_confirmation_portal(state, "candidate", profile_name_owner,
                                            state["account_profile_portal_name"]["first"]["credentials"])
    verify_secondary_email_addition(state, "candidate", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend(state, "candidate", profile_name_owner, profile_browsers[1])
    verify_secondary_email_addition_portal(state, "candidate", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend_portal(state, "candidate", profile_name_owner, profile_browsers[1])
    verify_registered_email_signin(state, "candidate", profile_name_owner, profile_zone_other, (
        state["account_profile_portal_name"]["first"]["credentials"],
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    ))
    verify_primary_email_promotion(state, "candidate", profile_zone_owner, profile_zone_other,
                                   state["account_profile_portal_time_zone"]["first"]["credentials"])
    verify_primary_email_promotion_portal(state, "candidate", profile_edit_owner, profile_zone_other)
    verify_primary_email_confirmation(
        state, "candidate", *profile_details, profile_zone_other,
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    )
    verify_primary_email_resend(state, "candidate", profile_edit_other, *profile_browsers, profile_details[0])
    verify_account_password_change(
        state, "candidate", profile_details[0],
        state["account_profile_details"]["first"]["credentials"], profile_details[1],
    )
    verify_account_profile_password(
        state, "candidate", profile_edit_other,
        state["account_profile_update"]["second"]["credentials"], profile_details[1],
    )
    verify_account_notification_default(state, "candidate", *profile_details)
    verify_account_profile_notification_default(state, "candidate", profile_edit_other, profile_browsers[0])
    verify_candidate_commit_api(state)
    verify_candidate_release_deletion(state)
    verify_original_issue_records_in_candidate(state)
    verify_candidate_team_assignment(state)
    verify_issue_team_api_in_candidate(state)
    verify_candidate_team_delete_api(state)
    verify_candidate_organization_member_removal(state)
    verify_candidate_team_projects_browser_add(state)
    verify_candidate_team_projects_browser_remove(state)
    verify_candidate_named_resolution(state)
    verify_issue_commit_routes_in_candidate(state)
    verify_candidate_issue_comments(state)
    verify_changed_issue_records_in_candidate(state)
    verify_candidate_comment_moderation(state)
    verify_candidate_next_resolution(state)
    verify_next_issue_resolution_api(state, candidate=True)
    verify_candidate_person_assignment(state)
    verify_issue_person_api_in_candidate(state)
    session_check.Browser(base).request("/", 401, headers=release_bearer(state["token"]))
    session_check.verify_candidate(base, state)
    if candidate_relay_configured():
        signup = state["session_fixture"]["candidate_signup"]
        address = signup["credentials"]["email"]
        messages = [record for record in captured_candidate_email() if record["recipient"] == address]
        assert len(messages) == 1, "Expected one signup confirmation in the SMTP fixture"
        key, = re.findall(re.escape(base) + r'/profile/confirm-email/([^/\s"<>]+)/', messages[0]["message"])
        verification = session_check.Browser(base).document(
            session_check.ACCOUNT_API + "/email/verify", headers={"X-Email-Verification-Key": key},
        )
        assert verification["data"]["email"] == address
        assert str(verification["data"]["user"]["id"]) == str(signup["id"])
        print("GoodSentry delivered a usable signup confirmation to the fixture recipient.")
    verify_candidate_organization_creation(state)
    verify_candidate_existing_organization_invite(state)
    verify_candidate_password_recovery(state)
    verify_candidate_recovery_delivery(state["password_recovery"]["delivery"])
    verify_candidate_recovery_delivery(state["password_recovery"]["browser_delivery"], browser_form=True)
    verify_candidate_recovery_delivery(state["password_recovery"]["promoted_delivery"])
    read_candidate(state, state["before"])
    assert sdk_provenance(state, "before") == state["sdk_origin"]
    read_candidate(state, state["legacy_before"])
    linked_issue = state["before_event_document"]["groupID"]
    issue_link = f"/{state['org']}/issues/{linked_issue}"
    body = request(issue_link, headers=candidate_authorization())
    assert expected_message in html.unescape(body)
    request(f"/unrelated-organization/issues/{linked_issue}", 404, headers=candidate_authorization())
    print("GoodSentry opened the original authenticated organization issue link and rejected a different organization.")
    prior_volume = project_volume(state)
    state["after"] = send_exception(state)
    read_candidate(state, state["after"])
    state["hourly_volume"] = project_volume(state)
    assert state["hourly_volume"] == prior_volume + 1
    assert sdk_provenance(state, "after") == state["sdk_origin"]
    state["legacy_after"] = send_legacy_exception(state)
    read_candidate(state, state["legacy_after"])
    send_csp_report(state, "candidate")
    assert read_candidate(state, csp_marker="reference") == state["csp_before"]
    project = f"/projects/{state['projects'][project_slug]}"
    assert state["security_url"] in html.unescape(request(project, headers=candidate_authorization()))
    state["csp_after"] = read_candidate(state, csp_marker="candidate")
    state["browser_after"] = send_browser_events(state, "candidate")
    for label, events in (("reference", state["browser_before"]), ("candidate", state["browser_after"])):
        for kind, event_id in events.items():
            read_candidate(state, event_id, browser_kind=kind, browser_marker=label)
            resource = f"/api/0/projects/{state['org']}/{project_slug}/events/{event_id}/"
            detail = json.loads(request(resource, headers=release_bearer(state["token"])))
            check_web_contexts(state, detail, issue_event_detail_document(state, detail), issue_event_export(state, detail), kind)
    state["reports_after"] = send_reports(state, "candidate")
    verify_sdk_panel(state, "candidate")
    verify_extra_panel(state, "candidate")
    verify_user_summary(state, "candidate")
    for label, events in (("reference", state["reports_before"]), ("candidate", state["reports_after"])):
        for mode, event_id in events.items():
            expected = f"goodsentry feedback {label} {mode}"
            read_candidate(state, event_id, report=expected)
    state["onboarded"] = onboard_project(state)
    rotate_in_candidate(state)
    state["after_event_document"] = project_event_detail_document(state, state["legacy_after"])
    state["latest_issue_after"] = issue_latest_event_document(state, state["after_event_document"]["groupID"])
    state["issue_event_after"] = issue_event_detail_document(state, state["after_event_document"])
    state["issue_event_list_after"] = issue_event_list_row(state, state["issue_event_after"])
    state["issue_event_json_after"] = issue_event_export(state, state["issue_event_after"])
    state["issue_hash_after"] = issue_grouping_hashes(
        state, state["issue_event_after"], state["issue_event_json_after"])
    verify_mixed_sdk_envelopes(base, "candidate", state)
    verify_organization_environments(state, "candidate")
    verify_project_environments(state, "candidate")
    verify_browser_logs_shell(state)
    state_path.write_text(json.dumps(state))
elif phase == "return":
    state = json.loads(state_path.read_text())
    wait_for("/_health/", 200)
    read_glitchtip(state, state["before"])
    read_glitchtip(state, state["after"])
    assert project_volume(state) >= state["hourly_volume"]
    for key in ("before", "after"):
        assert sdk_provenance(state, key) == state["sdk_origin"]
    read_glitchtip(state, state["legacy_before"])
    read_glitchtip(state, state["legacy_after"])
    assert project_event_detail_document(state, state["legacy_after"]) == state["after_event_document"]
    print("Returning GlitchTip matched GoodSentry's new project event detail by both identifiers.")
    project_event_list_matches_detail(state, state["after_event_document"])
    print("Returning GlitchTip listed the new GoodSentry error in the same scoped project.")
    latest = state["latest_issue_after"]
    assert issue_latest_event_document(state, latest["groupID"]) == latest
    print("Returning GlitchTip matched the latest issue event document through both route forms.")
    assert issue_event_detail_document(state, state["after_event_document"]) == state["issue_event_after"]
    print("Returning GlitchTip matched the new GoodSentry occurrence by both issue route forms.")
    assert issue_event_list_row(state, state["issue_event_after"]) == state["issue_event_list_after"]
    print("Returning GlitchTip listed the new GoodSentry occurrence in both issue lists.")
    assert issue_event_export(state, state["issue_event_after"]) == state["issue_event_json_after"]
    print("Returning GlitchTip matched the new raw issue event JSON by both identifiers.")
    assert issue_grouping_hashes(
        state, state["issue_event_after"], state["issue_event_json_after"]) == state["issue_hash_after"]
    print("Returning GlitchTip matched the GoodSentry issue hashes and their latest events.")
    verify_hash_removal_on_return(state)
    verify_project_bulk_status_on_return(state)
    verify_project_issue_summaries_on_return(state)
    verify_project_issue_id_filter(state, candidate=False)
    verify_project_issue_time_orders(state, candidate=False)
    verify_project_issue_status_queries(state, candidate=False)
    verify_project_status_selection_on_return(state)
    verify_single_issue_status_on_return(state)
    verify_issue_named_release_status_on_return(state)
    assert read_glitchtip_csp(state, "reference") == state["csp_before"]
    assert read_glitchtip_csp(state, "candidate") == state["csp_after"]
    read_browser_reference(state, state["browser_before"], "reference")
    read_browser_reference(state, state["browser_after"], "candidate")
    opt_out = next(item for item in state["sdk_tag_roundtrip"] if item["slug"] == "tag-opt-out")
    read_browser_reference(state, opt_out["browser_before"], "policyoff", opt_out["slug"], scrubbed=False)
    read_browser_reference(state, opt_out["browser_after"], "policyafter", opt_out["slug"], scrubbed=False)
    read_reference_reports(state, state["reports_before"], "reference")
    read_reference_reports(state, state["reports_after"], "candidate")
    read_onboarded_reference(state)
    verify_rotation_on_return(state)
    verify_environments_on_return(state)
    verify_grouping_on_return(state)
    verify_legacy_grouping_on_return(state)
    verify_legacy_custom_grouping_on_return(state)
    verify_legacy_request_grouping_on_return(state)
    verify_short_ids_on_return(state)
    verify_environment_filter_on_return(state)
    verify_issue_tag_api(state, recurred=True)
    verify_status_filters_on_return(state)
    verify_project_issue_environment_rest(state, candidate=False)
    verify_issue_order(state, recurred=True)
    verify_issue_search_on_return(state)
    verify_project_issue_text_queries(state, candidate=False)
    verify_project_issue_event_queries(state, candidate=False)
    verify_project_issue_short_queries(state, candidate=False)
    verify_organization_issue_short_api(state, candidate=False)
    verify_project_issue_level_query(state, candidate=False)
    verify_project_issue_tag_presence(state, candidate=False)
    verify_project_issue_tag_values(state, candidate=False)
    verify_project_issue_first_seen_window(state, candidate=False)
    verify_project_issue_relative_window(state, candidate=False)
    verify_project_issue_count_order(state, candidate=False)
    verify_project_issue_priority_order(state, candidate=False)
    verify_organization_issue_list(state, candidate=False)
    verify_organization_issue_project_selection(state, candidate=False)
    verify_organization_issue_environment(state, candidate=False)
    verify_organization_issue_search(state, candidate=False)
    verify_organization_issue_event_query(state, candidate=False)
    verify_organization_issue_short_query(state, candidate=False)
    verify_organization_issue_date_window(state, candidate=False)
    verify_organization_issue_sort(state, candidate=False)
    verify_organization_issue_ids(state, candidate=False)
    verify_hot_log_detail(state, candidate=False)
    verify_hot_log_list(state, candidate=False)
    verify_log_envelope_on_return(state)
    verify_window_log_on_return(state)
    verify_log_policy_on_return(state)
    verify_otlp_sdk_logs_on_return(state)
    verify_organization_log_stats(state, candidate=False)
    verify_organization_log_resources(state, candidate=False)
    verify_reference_tag_filters(state, recurred=True)
    verify_sdk_tag_roundtrip_on_return(state)
    verify_event_data_policy(state, "return")
    verify_network_ip(state, "return")
    verify_sdk_text_scrub_on_return(state)
    verify_csp_policy_roundtrip(state, "return")
    verify_frame_search(state, "return")
    verify_hard_pause(state, "return")
    verify_compressed_roundtrip(state, "return")
    verify_partial_throttle(state, "return")
    verify_project_key_detail(state, "return")
    verify_project_key_create(state, "return")
    key_member = verify_project_key_catalog(state, "return")
    verify_project_key_revoke(state, "return")
    verify_project_detail_read(state, "return")
    project_owner = verify_project_metadata_update(state, "return", key_member)
    verify_session_keys(state, "return", project_owner, key_member)
    verify_project_team_attach(state, "return")
    verify_session_project_teams(state, "return", project_owner, key_member)
    verify_org_providers(state, "return", project_owner, key_member)
    verify_project_team_detach(state, "return")
    verify_project_team_catalog(state, "return")
    verify_team_member_catalog(state, "return")
    verify_team_project_catalog(state, "return")
    verify_org_project_catalog(state, "return")
    verify_account_project_catalog(state, "return")
    verify_account_project_alert_preferences(state, "return")
    verify_account_project_alert_preference_write(state, "return")
    verify_account_profile_project_alerts(state, "return")
    verify_team_project_create(state, "return")
    verify_project_delete(state, "return")
    verify_session_delete(state, "return", project_owner, key_member)
    verify_project_portal_metadata(state, "return")
    verify_project_portal_team_link(state, "return")
    verify_project_portal_team_unlink(state, "return")
    verify_project_portal_delete(state, "return")
    token_observer = verify_account_token_catalog(state, "return")
    verify_account_token_creation(state, "return", token_observer)
    verify_account_token_revocation(state, "return", token_observer)
    verify_account_token_portal_creation(state, "return", token_observer)
    verify_account_token_portal_revocation(state, "return", token_observer)
    profile_details = verify_account_profile_details(state, "return")
    profile_edit_owner, profile_edit_other = verify_account_profile_update(state, "return")
    profile_name_owner = verify_account_profile_portal_name(
        state, "return", login_email=state["registered_email_signin"]["return_alias"],
    )
    profile_zone_owner, profile_zone_other = verify_account_profile_portal_time_zone(state, "return")
    profile_browsers = verify_account_profile_portal_theme(state, "return")
    verify_account_email_addresses(state, "return", *profile_browsers)
    verify_account_email_removal(state, "return", profile_browsers[1])
    verify_account_email_portal_removal(state, "return", profile_browsers[1])
    verify_secondary_email_confirmation(state, "return", profile_name_owner, profile_browsers[1])
    verify_secondary_email_confirmation_portal(state, "return", profile_name_owner,
                                            state["account_profile_portal_name"]["first"]["credentials"])
    verify_secondary_email_addition(state, "return", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend(state, "return", profile_name_owner, profile_browsers[1])
    verify_secondary_email_addition_portal(state, "return", profile_name_owner, profile_browsers[1])
    verify_secondary_email_resend_portal(state, "return", profile_name_owner, profile_browsers[1])
    verify_registered_email_signin(state, "return", profile_name_owner, profile_zone_other, (
        state["account_profile_portal_name"]["first"]["credentials"],
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    ))
    verify_primary_email_promotion(state, "return", profile_zone_owner, profile_zone_other,
                                   state["account_profile_portal_time_zone"]["first"]["credentials"])
    verify_primary_email_promotion_portal(state, "return", profile_edit_owner, profile_zone_other)
    verify_primary_email_confirmation(
        state, "return", *profile_details, profile_zone_other,
        state["account_profile_portal_time_zone"]["second"]["credentials"],
    )
    verify_primary_email_resend(state, "return", profile_edit_other, *profile_browsers, profile_details[0])
    verify_account_password_change(
        state, "return", profile_details[0],
        state["account_profile_details"]["first"]["credentials"], profile_details[1],
    )
    verify_account_profile_password(
        state, "return", profile_edit_other,
        state["account_profile_update"]["second"]["credentials"], profile_details[1],
    )
    verify_account_notification_default(state, "return", *profile_details)
    verify_account_profile_notification_default(state, "return", profile_edit_other, profile_browsers[0])
    verify_body_sizes(state, "return")
    verify_issue_status_on_return(state)
    verify_team_assignment_on_return(state)
    verify_issue_team_api_on_return(state)
    verify_team_delete_api_on_return(state)
    verify_team_projects_browser_add_on_return(state)
    verify_team_projects_browser_remove_on_return(state)
    verify_issue_records_on_return(state)
    verify_issue_commit_routes_on_return(state)
    verify_named_resolution_on_return(state)
    verify_issue_comments_on_return(state)
    verify_comment_moderation_on_return(state)
    verify_next_issue_resolution_api_on_return(state)
    verify_next_resolution_on_return(state)
    verify_person_assignment_on_return(state)
    verify_issue_person_api_on_return(state)
    verify_sdk_release_on_return(state)
    verify_repository_catalog(state, "return")
    verify_release_repository_on_return(state)
    verify_sdk_panel(state, "return")
    verify_extra_panel(state, "return")
    verify_user_summary(state, "return")
    verify_frame_policy_roundtrip(state, "return")
    verify_release_metadata_on_return(state)
    verify_release_api_document(state, state["release_metadata"]["candidate"])
    verify_registered_release_on_return(state)
    verify_switched_catalog(state, "candidate")
    observe_deploy_api(state)
    print("GlitchTip read four API deployments with the original release and commit.")
    verify_commit_api(state, state["commit_api"]["expected"])
    verify_legacy_commit_api(state)
    print("GlitchTip read the GoodSentry REST commit list and unchanged deployment.")
    for fixture in state["delete_api_candidate"]:
        verify_glitchtip_deleted_release(state, fixture)
    print("GlitchTip observed both GoodSentry deletions and retained their resolved issues and historical events.")
    assert read_protected_release_artifact(state) == state["protected_release_artifact"]
    fixture = state["delete_api_race"]
    for event in (fixture["event"], fixture["new_event"]):
        assert grouping_reference_event(state, fixture, event) == fixture["issue"]
        reference_event_release(state, fixture, event, fixture["version"])
    endpoint = release_delete_paths(state, fixture)[0]
    session_check.Browser(base).request(endpoint, 200 if fixture["release_present"] else 404,
                                        headers=release_bearer(state["token"]))
    print("GlitchTip retained the protected artifact and both events after the delete and ingestion race.")
    verify_manual_release_on_return(state)
    verify_release_deployment_on_return(state)
    verify_release_commits_on_return(state)
    session_check.verify_reference_return(base, state["session_fixture"])
    verify_reference_organization_creation(state)
    verify_reference_password_recovery(state)
    verify_reference_existing_organization_invite(state)
    verify_organization_member_removal_on_return(state)
    verify_mixed_sdk_envelopes(base, "return", state)
    verify_organization_environments(state, "return")
    verify_project_environments(state, "return")
else:
    raise SystemExit("Unknown replacement phase")
