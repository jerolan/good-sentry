"""Exercise a pending project status update against a disposable local stack."""
from datetime import datetime, timedelta
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlencode, urlsplit

from session_check import Browser, reference_signup

phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
assert phase in ("reference", "queue", "produce", "candidate", "return")
path = Path(scratch) / "catalog.json"
client = Browser(base)
slug = "batch-status"
target = "ignored" if os.environ.get("GOODSENTRY_TEST_STATUS_IGNORE") == "1" else "resolved"
source = os.environ.get("GOODSENTRY_TEST_REOPEN_FROM", "unresolved")
assert source in ("resolved", "ignored", "unresolved")
if source != "unresolved":
    target = "unresolved"
prior_control = "resolved" if "ignored" in (source, target) else "ignored"
multiple = os.environ.get("GOODSENTRY_TEST_STATUS_PROJECTS") == "1"
results_tag = os.environ.get("GOODSENTRY_TEST_RESULTS_TAG") == "1"
results_text = os.environ.get("GOODSENTRY_TEST_RESULTS_TEXT") == "1"
date_search = os.environ.get("GOODSENTRY_TEST_STATUS_DATES") == "1"
tag_search = os.environ.get("GOODSENTRY_TEST_STATUS_TAGS") == "1"
text_search = tag_search or os.environ.get("GOODSENTRY_TEST_STATUS_TEXT") == "1"
filtered = os.environ.get("GOODSENTRY_TEST_STATUS_ENVIRONMENT") == "1"


all_projects = os.environ.get("GOODSENTRY_TEST_ORG_ALL") == "1"
if all_projects:
    assert multiple and filtered

if date_search or text_search:
    assert not filtered


def selection():
    params = []
    if multiple and not all_projects:
        params.extend([("project", state["project"]), ("project", state["other"]["project"])])
    if filtered:
        params.extend([("environment", "absent"), ("environment", "reference-test")])
    if multiple or text_search:
        query = "is:" + source
        if tag_search:
            query += " level:error has:fruit color:green"
        if text_search:
            query += " pears"
        params.append(("query", query))
    elif source != "unresolved":
        params.append(("status", source))
    if date_search:
        params.extend(state["interval"].items())
    return "?" + urlencode(params) if params else ""


def capture(state, label, environment="reference-test", *, tags=None, warning=False):
    options = {}
    if results_tag:
        options["GOODSENTRY_FIXTURE_TAGS"] = json.dumps(tags if tags is not None else {"color": "green"})
    if tag_search:
        options["GOODSENTRY_FIXTURE_TAGS"] = json.dumps(tags if tags is not None else {"fruit": "pear", "color": "green"})
        options["GOODSENTRY_FIXTURE_WARNING"] = "1" if warning else "0"
    event_id = subprocess.check_output([os.environ["GOODSENTRY_STATUS_SDK"]], text=True, timeout=20, env={
        **os.environ, **options, "SENTRY_ENVIRONMENT": environment, "SENTRY_DSN": state["dsn"], "GOODSENTRY_FIXTURE_TEXT_PROBE": label,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()
    for _ in range(80):
        code, body = client.request(state["root"] + "events/" + event_id + "/", (200, 404), headers=state["reader"])
        if code == 200:
            event = json.loads(body)
            assert event["eventID"] == event_id and label in event["title"]
            return str(event["groupID"]), event_id
        time.sleep(0.25)
    raise AssertionError("SDK event did not arrive")


def statuses():
    rows = client.document(state["scope"] + "issues/?limit=100", headers=state["reader"])
    return {row["id"]: row["status"] for row in rows}


def initial_statuses():
    rows = dict.fromkeys(state["issues"], source)
    if filtered or text_search:
        rows[state["control"][0]] = source
    if results_tag:
        rows[state["other_tag"][0]] = source
    if results_text:
        rows[state["nonmatch"][0]] = source
    if date_search:
        rows.update(dict.fromkeys(state["outside_dates"], source))
    if tag_search:
        rows.update(dict.fromkeys(state["excluded_tags"], source))
    if multiple:
        rows[state["outside"][0]] = source
    return rows


def create_project(name, organization=None):
    organization = organization or org
    project = owner.document(f"/api/0/teams/{organization}/triage/projects/", 201, method="POST",
                             payload={"name": name, "slug": name, "platform": "go"})
    root = f"/api/0/projects/{organization}/{name}/"
    keys = owner.document(root + "keys/")
    if not keys:
        keys = [owner.document(root + "keys/", 201, method="POST", payload={"name": "Local test"})]
    return {"root": root, "project": str(project["id"]), "dsn": keys[0]["dsn"]["public"]}


def verify_results():
    expected = dict.fromkeys(state["issues"], target)
    expected[state["control"][0]] = source
    expected[state["closed"][0]] = prior_control
    if results_tag:
        expected[state["other_tag"][0]] = source
    if results_text:
        expected[state["nonmatch"][0]] = source
    for _ in range(40):
        if statuses() == expected:
            break
        time.sleep(0.5)
    assert statuses() == expected, "filtered browser operation changed the wrong rows"
    controls = [state["control"], state["closed"]]
    if results_tag:
        controls.append(state["other_tag"])
        print(phase, "kept different tag", state["other_tag"][1], flush=True)
    if results_text:
        controls.append(state["nonmatch"])
        print(phase, "kept nonmatching event", state["nonmatch"][1], flush=True)
    for key, ident in [*controls, *list(state["issues"].items())[::50]]:
        item = client.document(state["root"] + "events/" + ident + "/", headers=state["reader"])
        assert item["eventID"] == ident and str(item["groupID"]) == key
    print(phase, f"verified 51 {target} and retained qa and {prior_control}", state["control"][1], state["closed"][1],
          "first and last", list(state["issues"].values())[::50], flush=True)


def update_results():
    if phase in ("reference", "produce"):
        subprocess.run(["node", str(Path(__file__).with_name("issue-results-browser.mjs")),
                        phase, base, str(path)], check=True)
    verify_results()
    if phase == "reference":
        ids = list(state["issues"])
        for index in range(0, len(ids), 25):
            client.document(state["root"] + "issues/?id=" + "&id=".join(ids[index:index+25]),
                            method="PUT", payload={"status": source}, headers=state["writer"])
        assert statuses() == initial_statuses() | {state["closed"][0]: prior_control}


page_resolution = os.environ.get("GOODSENTRY_TEST_RESOLVE_PAGE") == "1"
if page_resolution:
    assert filtered and not multiple and phase != "queue"

if phase == "reference":
    owner, login = reference_signup(base, "batch-status-owner@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Status checks"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "triage"})
    state = create_project(slug)
    if os.environ.get("GOODSENTRY_TEST_PAGE_SELECTION") == "1":
        state["login"] = login
    state["org"] = org
    state["scope"] = f"/api/0/organizations/{org}/" if multiple else state["root"]
    state["roots"] = {}
    for role, scope in [("reader", "event:read"), ("writer", "event:write")]:
        token = owner.document("/api/0/api-tokens/", 201, method="POST",
                               payload={"label": role, "scopes": [scope, "project:read"]})["token"]
        state[role] = {"Authorization": "Bearer " + token}
    if multiple:
        for key in ("other", "excluded"):
            state[key] = create_project(slug + "-" + key)
            state[key]["reader"] = state["reader"]
    if all_projects:
        other_org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other status checks"})["slug"]
        owner.document(f"/api/0/organizations/{other_org}/teams/", 201, method="POST", payload={"slug": "triage"})
        foreign = create_project("outside-scope", other_org)
        foreign["reader"] = state["reader"]
        state["foreign"] = foreign
        state["foreign_issue"] = capture(foreign, "other-organization")
    prefix = "pears " if text_search or results_text else ""
    if results_text:
        assert page_resolution
        state["nonmatch"] = capture(state, "no match")
    if date_search:
        before = capture(state, prefix + "earlier")
    issues = {}
    for i in range(51):
        if text_search and i == 1:
            state["control"] = capture(state, "keep-open")
        if tag_search and i == 1:
            state["excluded_tags"] = dict([
                capture(state, "pears red", tags={"fruit": "pear", "color": "red"}),
                capture(state, "pears missing", tags={"color": "green"}),
                capture(state, "pears warning", warning=True),
            ])
        if results_tag and i == 1:
            assert page_resolution
            state["other_tag"] = capture(state, prefix + "red", tags={"color": "red"})
        if filtered and i == 1:
            state["control"] = capture(state, prefix + "keep-open", "qa")
        if multiple and i == 1:
            state["outside"] = capture(state["excluded"], prefix + "unselected-project", "qa" if all_projects else "reference-test")
        project = state["other"] if multiple and i % 2 else state
        key, identifier = capture(project, prefix + "batch-item-" + str(i))
        state["roots"][key] = project["root"]
        issues[key] = identifier
    if date_search:
        state["outside_dates"] = dict([before, capture(state, prefix + "later")])
        records = owner.document(state["scope"] + "issues/?limit=100")
        stamps = sorted(row["firstSeen"] for row in records if row["id"] in issues)
        assert len(stamps) == 51 and stamps[0] < stamps[-1]
        # The list exposes milliseconds but PostgreSQL stores microseconds.
        # Include the whole last visible millisecond, then verify the selection.
        end = datetime.fromisoformat(stamps[-1].replace("Z", "+00:00")) + timedelta(microseconds=999)
        state["interval"] = {"start": stamps[0], "end": end.isoformat()}
        selected = owner.document(state["scope"] + "issues/" + selection() + "&limit=100")
        assert {row["id"] for row in selected} == set(issues)
        print("First seen window", stamps[0], end.isoformat(), flush=True)
    state["issues"] = issues
    print("Unique SDK issues", len(state["issues"]), flush=True)
    assert len(state["issues"]) == 51
    if source != "unresolved":
        assert filtered
        # Prepare the same prior status even for the environment and project controls.
        for root in set(state["roots"].values()):
            ids = [key for key, route in state["roots"].items() if route == root]
            for offset in range(0, len(ids), 25):
                client.document(root + "issues/?id=" + "&id=".join(ids[offset:offset+25]),
                                method="PUT", payload={"status": source}, headers=state["writer"])
        controls = [(state["root"], state[key][0]) for key in ("control", "nonmatch", "other_tag") if key in state]
        if multiple:
            controls.append((state["excluded"]["root"], state["outside"][0]))
        for root, key in controls:
            client.document(root + "issues/?id=" + key, method="PUT",
                            payload={"status": source}, headers=state["writer"])
        print("Prepared prior status", source, flush=True)
    assert statuses() == initial_statuses()
    if page_resolution:
        state["login"] = login
        state["closed"] = capture(state, prefix + "already-" + prior_control)
        client.document(state["root"] + "issues/?id=" + state["closed"][0],
                        method="PUT", payload={"status": prior_control}, headers=state["writer"])
    path.write_text(json.dumps(state))
    if page_resolution:
        update_results()
else:
    state = json.loads(path.read_text())
    assert state["dsn"] == client.document(state["root"] + "keys/", headers=state["reader"])[0]["dsn"]["public"]
    if multiple:
        for key in ("other", "excluded"):
            project = state[key]
            assert project["dsn"] == client.document(project["root"] + "keys/", headers=state["reader"])[0]["dsn"]["public"]
    if page_resolution:
        update_results()
        sys.exit(0)
    if phase == "produce" and "login" in state:
        assert not multiple and not filtered
        subprocess.run(["node", str(Path(__file__).with_name("issue-page-selection-limit.mjs")),
                        base, str(path)], check=True)
    if phase == "produce":
        if multiple:
            endpoint = state["scope"] + f"issues/?project={state['project']}&project={state['other']['project']}"
            unsupported = [("&query=is:unresolved&start=invalid", target),
                           ("&query=is:unresolved&query=is:unresolved", target)]
        else:
            endpoint = state["root"] + "issues/"
            unsupported = [("?environment=reference-test&start=unknown", target),
                           ("?start=now-1d&start=now-1d", target)]
        for suffix, body in unsupported:
            client.request(endpoint + suffix, 422, method="PUT",
                           payload={"status": body}, headers=state["writer"])
            assert statuses() == initial_statuses()
        client.request(state["root"] + "issues/", 403, method="PUT",
                       payload={"status": target}, headers=state["reader"])
        assert statuses() == initial_statuses()
    if phase in ("queue", "produce"):
        query = selection()
        if multiple or date_search or text_search or source != "unresolved":
            client.request(state["scope"] + "issues/" + query, 403, method="PUT",
                           payload={"status": target}, headers=state["reader"])
            assert statuses() == initial_statuses()
        response = client.document(state["scope"] + "issues/" + query, method="PUT",
                                   payload={"status": target}, headers=state["writer"])
        assert response["status"] == target
        rows = statuses()
        assert list(rows.values()).count(target) == 50
        print("50", target, "and 1 pending", flush=True)
        assert set(rows) == initial_statuses().keys()
        pending, = [key for key, value in rows.items() if value == source and key in state["issues"]]
        state["pending"] = pending
        reopened = next(key for key, value in rows.items() if value == target)
        client.document(state["roots"][reopened] + "issues/?id=" + reopened, method="PUT",
                        payload={"status": source}, headers=state["writer"])
        rows[reopened] = source
        assert statuses() == rows
        state["reopened"] = reopened
        path.write_text(json.dumps(state))
        print("Pending issue", pending, "SDK event", state["issues"][pending], flush=True)
    else:
        if "late" not in state:
            late, ident = capture(state, "pears after-cutover" if text_search else "after-cutover")
            assert int(late) > max(map(int, state["issues"]))
            if source != "unresolved":
                client.document(state["root"] + "issues/?id=" + late, method="PUT",
                                payload={"status": source}, headers=state["writer"])
            state["late"] = [late, ident]
            path.write_text(json.dumps(state))
        late, ident = state["late"]
        expected = dict.fromkeys(state["issues"], target)
        if filtered or text_search:
            control, control_id = state["control"]
            expected[control] = source
            detail = client.document(state["root"] + "events/" + control_id + "/", headers=state["reader"])
            assert detail["eventID"] == control_id and str(detail["groupID"]) == control
            print(phase, "retained excluded text" if text_search else "retained excluded environment", control, control_id, flush=True)
        if date_search:
            for key, event_id in state["outside_dates"].items():
                expected[key] = source
                detail = client.document(state["root"] + "events/" + event_id + "/", headers=state["reader"])
                assert detail["eventID"] == event_id and str(detail["groupID"]) == key
            print(phase, "verified date controls", list(state["outside_dates"].values()), flush=True)
        if tag_search:
            for key, event_id in state["excluded_tags"].items():
                expected[key] = source
                detail = client.document(state["root"] + "events/" + event_id + "/", headers=state["reader"])
                assert detail["eventID"] == event_id and str(detail["groupID"]) == key
            print(phase, "verified tag and level controls", list(state["excluded_tags"].values()), flush=True)
        if multiple:
            outside, outside_id = state["outside"]
            expected[outside] = source
            detail = client.document(state["excluded"]["root"] + "events/" + outside_id + "/", headers=state["reader"])
            assert detail["eventID"] == outside_id and str(detail["groupID"]) == outside
            print(phase, "retained third project qa" if all_projects else "retained excluded project", outside, outside_id, flush=True)
        expected[late] = source
        expected[state["reopened"]] = source
        for _ in range(20):
            if statuses() == expected:
                break
            time.sleep(1)
        assert statuses() == expected, "unprocessed status continuation or wrong selection"
        if all_projects:
            foreign = state["foreign"]
            outside, outside_id = state["foreign_issue"]
            rows = client.document(foreign["root"] + "issues/", headers=state["reader"])
            assert [(row["id"], row["status"]) for row in rows] == [(outside, "unresolved")]
            event = client.document(foreign["root"] + "events/" + outside_id + "/", headers=state["reader"])
            assert event["eventID"] == outside_id and str(event["groupID"]) == outside
            print(phase, "retained separate organization", outside, outside_id, flush=True)
        for key in (state["pending"], state["reopened"], late):
            event_id = ident if key == late else state["issues"][key]
            detail = client.document(state["roots"].get(key, state["root"]) + "events/" + event_id + "/", headers=state["reader"])
            assert detail["eventID"] == event_id and str(detail["groupID"]) == key
        print(phase, f"verified pending {target}, retained manual reversal of issue", state["reopened"],
              f"and later {source} event", ident, flush=True)
