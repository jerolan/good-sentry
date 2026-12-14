import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, reference_signup

phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
path = Path(scratch) / "catalog.json"
browser = Browser(base)
project_slug = "notification-link-project"
historical = os.environ.get("GOODSENTRY_TEST_ISSUE_HISTORY") == "1"
chained = os.environ.get("GOODSENTRY_FIXTURE_CHAIN") == "1"
cross_hour = os.environ.get("GOODSENTRY_TEST_CROSS_HOUR") == "1"


def setup(actor, label, requested_slug):
    org = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": label})
    slug = org["slug"]
    actor.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    project = actor.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST",
                             payload={"name": requested_slug, "slug": requested_slug, "platform": "go"})
    return slug, str(project["id"]), project["slug"]


def dsn(state):
    return browser.document(f"/api/0/projects/{state['org']}/{state['project_slug']}/keys/",
                            headers=state["headers"])[0]["dsn"]["public"]


def send(state, variant=""):
    if variant == "alternate":
        tags = {"color": "red", "region": "south", "team": "fixture team"}
    elif phase == "candidate":
        tags = {"color": "green", "region": "west"}
    else:
        tags = {"color": "blue", "region": "north", "team": "fixture team"}
    route = "parcel" if variant == "alternate" else "orchard"
    return subprocess.check_output([os.environ["GOODSENTRY_ISSUE_LINK_SDK"]], text=True, env={
        **os.environ, "GOODSENTRY_FIXTURE_TAGS": json.dumps(tags),
        "GOODSENTRY_FIXTURE_REQUEST_URL": f"https://{route}.example.test/flower/{route}?probe=hazelnut#walnut",
        "GOODSENTRY_FIXTURE_TRANSACTION": "apricot dispatch" if variant == "alternate" else "juniper checkout",
        "SENTRY_ENVIRONMENT": "qa" if variant == "alternate" else "stage",
        "SENTRY_DSN": state["dsn"], "GOODSENTRY_FIXTURE_VARIANT": variant,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1",
    }).strip()


def event(state, event_id):
    resource = f"/api/0/projects/{state['org']}/{state['project_slug']}/events/{event_id}/"
    for _ in range(30):
        code, data = browser.request(resource, (200, 404), headers=state["headers"])
        if code == 200:
            break
        time.sleep(1)
    assert code == 200
    body = json.loads(data)
    assert body["eventID"] == event_id and re.fullmatch(r"[0-9]+", str(body["groupID"]))
    if chained:
        url = f"/api/0/organizations/{state['org']}/issues/{body['groupID']}/events/{event_id}/"
        issue = browser.document(url, headers=state["headers"])
        raw = browser.document(url + "json/", headers=state["headers"])
        assert issue["eventID"] == raw["event_id"] == event_id
        for label, doc in [("project", body), ("issue", issue), ("json", raw)]:
            values = (doc["exception"] if label == "json" else
                      next(entry["data"] for entry in doc["entries"] if entry["type"] == "exception"))["values"]
            assert len(values) == 2, (phase, label, event_id, len(values))
            cause, outer = values
            assert cause["type"] == "CatalogError" and cause["value"] == "record unavailable"
            assert "synthetic backend exception" in outer["value"]
            if os.environ.get("GOODSENTRY_TEST_FRAME_ORDER") == "1":
                calls = [frame["function"] for frame in outer["stacktrace"]["frames"]]
                assert calls.index("main") < calls.index("captureSyntheticException")
            frame, = cause["stacktrace"]["frames"]
            name = "dahlia.go" if "distinct" in outer["value"] else "orchid.go"
            assert frame["filename"] == "samples/" + name and frame["function"] == "readCatalog"
            assert frame["lineno" if label == "json" else "lineNo"] == 42
        print(phase, "verified exception chain", event_id, name, flush=True)
    return {"id": event_id, "issue": str(body["groupID"])}


def trends(state, expected):
    endpoint = f"/api/0/organizations/{state['org']}/issues-stats/"
    headers = state["headers"]
    group = state["original"]["issue"]
    if historical:
        expected[state["history"]] = 120
    query = "?groups=" + group
    for bad in ["", "?groups=bad", query + "&statsPeriod=7d"]:
        browser.request(endpoint + bad, 422, headers=headers)
    browser.request(endpoint + query, 401)
    browser.request(endpoint + query, 403, headers=state["limited"])
    browser.request(endpoint.replace(state["org"], state["other"]) + query, 404, headers=headers)
    assert browser.document(endpoint + "?groups=0", headers=headers) == []
    query += "&groups=" + group + "&groups=0"
    for other in expected:
        if other != group:
            query += "&groups=" + other
    results = {}
    for period, size in [("24h", 3600), ("14d", 86400)]:
        uri = endpoint + query + "&statsPeriod=" + period
        rows = browser.document(uri, headers=headers)
        by_id = {row["id"]: row for row in rows}
        assert len(rows) == len(expected) and by_id.keys() == expected.keys()
        numeric = uri.replace(state["org"], state["org_id"])
        assert {r["id"]: r for r in browser.document(numeric, headers=headers)} == by_id
        if period == "24h":
            assert {r["id"]: r for r in browser.document(endpoint + query, headers=headers)} == by_id
        for key, row in by_id.items():
            count = expected[key]
            assert row["count"] == str(count) and row["userCount"] == count
            assert row["isUnhandled"] is False
            assert row["firstSeen"] <= row["lastSeen"]
            assert row["stats"]["14d" if period == "24h" else "24h"] is None
            series = row["stats"][period]
            if historical and key == state["history"]:
                from datetime import datetime
                last = int(datetime.fromisoformat(row["lastSeen"]).timestamp()) // 3600 * 3600
                volumes = {}
                for offset in range(0, 24 if period == "24h" else 336, 3):
                    stamp = (last - offset * 3600) // size * size
                    volumes[stamp] = volumes.get(stamp, 0) + 1
                print(phase, period, "history", series, "lifetime", count, flush=True)
                assert sorted(series) == [[k, v] for k, v in sorted(volumes.items())]
            else:
                assert sum(value for _, value in series) == count, (phase, period, series, count)
            assert all(stamp % size == 0 and value > 0 for stamp, value in series)
        results[period] = by_id
    print(phase, "checked issue trends for both windows", expected, flush=True)
    if cross_hour and phase != "reference" and expected[group] > 1:
        hours = results["24h"][group]["stats"]["24h"]
        days = results["14d"][group]["stats"]["14d"]
        assert len(hours) == 2 and hours[1][0] == hours[0][0] + 3600, hours
        assert [value for _, value in hours] == [1, expected[group] - 1]
        daily = {}
        for stamp, count in hours:
            day = stamp - stamp % 86400
            daily[day] = daily.get(day, 0) + count
        assert days == [[day, total] for day, total in sorted(daily.items())], days
        print(phase, "observed consecutive hours", hours, "and days", days, flush=True)
    return results


def check_trends():
    group = state["original"]["issue"]
    if phase == "reference":
        state["before"] = trends(state, {group: 1})
        path.write_text(json.dumps(state))
    elif phase == "candidate":
        assert trends(state, {group: 1}) == state["before"]
        state["repeat"] = event(state, send(state))
        assert state["repeat"]["issue"] == group
        state["after"] = trends(state, {group: 2, state["replacement"]["issue"]: 1})
        print("Repeated SDK event", state["repeat"]["id"])
        path.write_text(json.dumps(state))
    else:
        assert event(state, state["repeat"]["id"]) == state["repeat"]
        assert trends(state, {group: 2, state["replacement"]["issue"]: 1}) == state["after"]
        returned = event(state, send(state))
        assert returned["issue"] == group
        state["after"] = trends(state, {group: 3, state["replacement"]["issue"]: 1})
        path.write_text(json.dumps(state))
        print("Returning SDK event", returned["id"])


def check_quoted_search(state):
    from urllib.parse import urlencode

    all_issues = {state["original"]["issue"]: 1}
    original = all_issues.copy()
    distinct = {}
    if phase != "reference":
        all_issues[state["original"]["issue"]] = 2 if phase == "candidate" else 3
        distinct[state["replacement"]["issue"]] = 1
        original = all_issues.copy()
        all_issues.update(distinct)
    for endpoint in (f"/api/0/projects/{state['org']}/{state['project_slug']}/issues/",
                     f"/api/0/organizations/{state['org']}/issues/"):
        cases = (
            ("orchard.example.test", original),
            ("parcel.example.test", distinct),
            ("/flower/orchard", original),
            ("/flower/parcel", distinct),
            ("hazelnut", {}),
            ("walnut", {}),
            ("juniper", original),
            ("is:unresolved juniper checkout", original),
            ("apricot dispatch", distinct),
            ("juniper apricot", {}),
            ('"synthetic backend"', all_issues),
            ('"backend synthetic"', all_issues),
            ('"synthetic exception"', all_issues),
            ('"backend missing"', {}),
            ('is:unresolved "synthetic backend"', all_issues),
            ('is:resolved "synthetic backend"', {}),
            ('"synthetic" backend', all_issues),
            ('"synthetic backend" is:unresolved', {}),
            ('"distinct synthetic"', distinct),
            ('"reference distinct"', distinct),
        )
        cases += (
            ("'synthetic backend'", all_issues),
            ("'backend synthetic'", all_issues),
            ("'distinct synthetic'", distinct),
            ("is:resolved 'synthetic backend'", {}),
            ("is:unresolved 'synthetic backend'", all_issues),
            (r"synthetic\ backend", all_issues),
            (r"distinct\ synthetic", distinct),
            (r"missing\ synthetic", {}),
            ("'distinct syn*'", distinct),
            (r"distinct\ syn*", distinct),
        )
        if chained:
            cases += (("orchid.go", original), ("dahlia.go", distinct), ("samples", {}))
        for query, expected in cases:
            result = browser.document(endpoint + "?" + urlencode({"query": query}), headers=state["headers"])
            assert len(result) == len(expected), (phase, query, len(result))
            assert {row["id"]: int(row["count"]) for row in result} == expected, (phase, query)
        print(phase, "verified URL, transaction and quoted search including single quotes and escaped spaces", endpoint.split("/")[3], all_issues, flush=True)


def check_tag_combinations(state):
    from urllib.parse import urlencode

    old = {state["original"]["issue"]: {"reference": 1, "candidate": 2, "return": 3}[phase]}
    new = {} if phase == "reference" else {state["replacement"]["issue"]: 1}
    changed = old if new else {}
    cases = (
        ("color:blue region:north", old),
        ("color:red region:north", {}),
        ("region:west color:blue", changed),
        ("region:north color:red", {}),
        ("color:blue color:red", {}),
        ("color:red color:blue", {}),
        ("color:blue color:blue", old),
        ("color:blue region:south", {}),
        ("color:green region:north", changed),
        ("color:green color:blue", changed),
        ("color:blue color:green", changed),
        ('color:blue team:"fixture team"', old),
        ('color:red team:"fixture team"', new),
        ("has:color has:region", old | new),
        ("has:missing has:color", {}),
        ("has:color has:missing", {}),
        ("is:unresolved has:team color:blue region:north synthetic", old),
        ("is:resolved has:team color:blue region:north synthetic", {}),
    )
    for endpoint in (f"/api/0/projects/{state['org']}/{state['project_slug']}/issues/",
                     f"/api/0/organizations/{state['org']}/issues/"):
        for query, expected in cases:
            result = browser.document(endpoint + "?" + urlencode({"query": query}), headers=state["headers"])
            assert len(result) == len(expected), (phase, query, len(result))
            assert {row["id"]: int(row["count"]) for row in result} == expected, (phase, query)
        print(phase, "verified tag combinations", endpoint.split("/")[3], old | new, flush=True)


def check_selection(state, entering):
    from urllib.parse import urlencode

    endpoint = f"/api/0/projects/{state['org']}/{state['project_slug']}/issues/"
    original = state["original"]["issue"]
    alternate = state.get("replacement", {}).get("issue")

    def verify(first, second=None):
        for key, expected in [(original, first), (alternate, second)]:
            if key:
                item = browser.document(f"/api/0/organizations/{state['org']}/issues/{key}/", headers=state["headers"])
                assert item["status"] == expected, (phase, key, expected, item["status"])

    def change(target, **fields):
        url = endpoint + "?" + urlencode(fields, doseq=True)
        document = browser.document(url, method="PUT", payload={"status": target}, headers=state["writer"])
        assert document["status"] == target

    if entering:
        if phase == "candidate":
            verify("ignored")
            change("unresolved", status="ignored", environment="stage")
            verify("unresolved")
        else:
            verify("unresolved", "ignored")
            change("unresolved", status="ignored", environment="qa")
            verify("unresolved", "unresolved")
        print(phase, "retained and restored environment-selected statuses", flush=True)
        return

    if phase == "reference":
        token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
            "label": "Disposable status writer", "scopes": ["event:write"],
        })["token"]
        state["writer"] = {"Authorization": "Bearer " + token}
        path.write_text(json.dumps(state))
    browser.request(endpoint + "?environment=stage", 403, method="PUT",
                    payload={"status": "ignored"}, headers=state["headers"])
    control = "unresolved" if alternate else None
    if phase == "candidate":
        for invalid in ("start=unknown", "end=", "start=now&start=now-1d", "environment=stage&id=",
                        "query=color:blue&query=color:red", "query=is:unknown", "query=team:%22partial",
                        "status=ignored&query=is:unresolved"):
            browser.request(endpoint + "?" + invalid, 422, method="PUT",
                            payload={"status": "ignored"}, headers=state["writer"])
        browser.request(endpoint + "?environment=stage&id=" + original + "&id=" + alternate, 422,
                        method="PUT", payload={"merge": 1}, headers=state["writer"])
        browser.request(endpoint + "?query=color:blue&id=" + original + "&id=" + alternate, 422,
                        method="PUT", payload={"merge": 1}, headers=state["writer"])
    verify("unresolved", control)
    change("resolved", environment="absent")
    verify("unresolved", control)
    change("resolved", environment="stage", end="2000-01-01T00:00:00Z")
    verify("unresolved", control)
    change("resolved", environment="stage", start="2099-01-01T00:00:00Z")
    verify("unresolved", control)
    ids = [original, alternate] if alternate else [original]
    browser.request(endpoint + "?query=color%3Ablue", 403, method="PUT",
                    payload={"status": "ignored"}, headers=state["headers"])
    change("resolved", query="level:warning synthetic")
    verify("unresolved", control)
    change("ignored", query='is:unresolved level:error has:region color:blue team:"fixture team" synthetic')
    verify("ignored", control)
    change("resolved", status="unresolved", query="color:blue")
    verify("ignored", control)
    change("resolved", query='color:blue "backend synthetic"')
    verify("resolved", control)
    change("unresolved", query="is:resolved color:blue")
    verify("unresolved", control)
    if alternate:
        change("ignored", query="color:blue color:green", environment="qa")
        verify("unresolved", "unresolved")
        change("resolved", query="distinct", id=original)
        verify("unresolved", "unresolved")
        change("ignored", query="color:red distin*", id=ids)
        verify("unresolved", "ignored")
        change("unresolved", query="is:ignored region:south")
        verify("unresolved", "unresolved")
    print(phase, "verified bulk status selection by text, severity, status and tags", flush=True)
    change("ignored", id=ids, environment=["absent", "stage"], start="now-1d", end="now")
    verify("ignored", control)
    if alternate:
        change("resolved", status="unresolved", environment="stage")
        verify("ignored", "unresolved")
        change("unresolved", status="ignored", environment="stage")
        change("ignored", environment="qa")
        verify("unresolved", "ignored")
    print(phase, "verified status changes by environment and first-seen interval", flush=True)


def organization_selection_fixture():
    actor, _ = reference_signup(base, "organization-selection@example.com")
    org, first_id, first = setup(actor, "Selected issues", "selection-one")
    second = actor.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST",
                            payload={"name": "selection-two", "slug": "selection-two", "platform": "go"})
    selection = {"org": org, "projects": [], "ids": [first_id, str(second["id"])]}
    for key, scopes in [("headers", ["event:read", "project:read"]), ("writer", ["event:write"])]:
        token = actor.document("/api/0/api-tokens/", 201, method="POST",
                               payload={"label": "Selection " + key, "scopes": scopes})["token"]
        selection[key] = {"Authorization": "Bearer " + token}
    for slug in (first, second["slug"]):
        keys = f"/api/0/projects/{org}/{slug}/keys/"
        if not actor.document(keys):
            actor.document(keys, 201, method="POST", payload={"name": "Selection fixture"})
        project = {"org": org, "project_slug": slug, "headers": selection["headers"]}
        project["dsn"] = dsn(project)
        project["chosen"] = event(project, send(project))
        selection["projects"].append(project)
    project["control"] = event(project, send(project, "alternate"))
    return selection


def check_organization_selection(state):
    selection = state["selection"]
    projects = selection["projects"]
    chosen = [p["chosen"]["issue"] for p in projects]
    control = projects[1]["control"]["issue"]
    assert len(set(chosen + [control])) == 3
    root = f"/api/0/organizations/{selection['org']}/issues/"
    outside = f"/api/0/organizations/{state['org']}/issues/"
    outside_id = state["original"]["issue"]
    previous = browser.document(outside + outside_id + "/", headers=state["headers"])["status"]
    endpoint = root + "?id=" + "&id=".join(chosen)

    def verify(status, second=None):
        assert browser.document(outside + outside_id + "/", headers=state["headers"])["status"] == previous
        for project in projects:
            assert dsn(project) == project["dsn"]
            for key in ("chosen", "control"):
                if key not in project:
                    continue
                item = project[key]
                assert event(project, item["id"]) == item
                detail = browser.document(root + item["issue"] + "/", headers=selection["headers"])
                expected = second if second and project is projects[1] else status
                assert detail["status"] == (expected if key == "chosen" else "unresolved")

    before, after = {"reference": ("unresolved", "resolved"), "candidate": ("resolved", "ignored"),
                     "return": ("ignored", "unresolved")}[phase]
    verify(before)
    browser.request(endpoint, 403, method="PUT", payload={"status": after}, headers=selection["headers"])
    browser.request(endpoint, 400, method="PUT", payload={"merge": 1}, headers=selection["writer"])
    browser.request(outside + "?id=" + outside_id, 404, method="PUT",
                    payload={"status": after}, headers=selection["writer"])
    if phase == "candidate":
        for invalid in (root, root + "?project=bad", root + "?project=&query=is:resolved",
                        root + "?query=is:unknown", root + "?start=bad", root + "?query=color:blue&query=color:red"):
            browser.request(invalid, 422, method="PUT", payload={"status": after}, headers=selection["writer"])
    verify(before)
    result = browser.document(endpoint + "&id=" + outside_id, method="PUT",
                              payload={"status": after}, headers=selection["writer"])
    assert result == {"status": after, "status_details": None, "merge": None, "assigned_to": None}, result
    verify(after)
    check_filtered_selection(selection, root, after, before, verify)
    print(phase, "organization selection", before, "to", after, [p["chosen"]["id"] for p in projects],
          "control", projects[1]["control"]["id"], flush=True)


def check_filtered_selection(selection, root, initial, target, verify):
    from urllib.parse import urlencode

    def change(status, **parameters):
        uri = root + "?" + urlencode(parameters, doseq=True)
        result = browser.document(uri, method="PUT", payload={"status": status}, headers=selection["writer"])
        assert result["status"] == status

    both = selection["ids"]
    terms = f"is:{initial} level:error color:blue synthetic"
    browser.request(root + "?query=color:blue", 403, method="PUT",
                    payload={"status": target}, headers=selection["headers"])
    for filters in ({"environment": "absent"}, {"query": "color:absent"}, {"query": "noresultterm"},
                    {"query": "is:" + target + " color:blue"}, {"end": "2000-01-01T00:00:00Z"},
                    {"start": "2099-01-01T00:00:00Z"}):
        change(target, project=both, **filters)
        verify(initial)
    change(target, project=both[0], query=terms, environment="stage")
    verify(target, initial)
    change(initial, project=both[0], query="color:blue")
    verify(initial)
    change(target, project=both, query=terms, environment=["absent", "stage"], start="now-1d")
    verify(target)
    change(initial, query="color:blue", environment="stage")
    verify(initial)
    print(phase, "verified filtered organization update", initial, target, initial, flush=True)


def check_browser():
    subprocess.run(["node", str(Path(__file__).with_name("organization-issue-link-browser.mjs")), phase, base, str(path)], check=True)


if phase == "prepare" or (phase == "reference" and not historical):
    owner, login = reference_signup(base, "notification-link-owner@example.com")
    outsider, outsider_login = reference_signup(base, "notification-link-outsider@example.com")
    org, project_id, saved_slug = setup(owner, "Notification links", project_slug)
    other, _, _ = setup(outsider, "Separate notification projects", "other-notification-link")
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Disposable issue link", "scopes": ["project:read", "event:read"],
    })["token"]
    state = {"org": org, "project": project_id, "project_slug": saved_slug, "other": other, "login": login,
             "outsider": outsider_login, "headers": {"Authorization": "Bearer " + token}}
    keys_url = f"/api/0/projects/{org}/{saved_slug}/keys/"
    if not owner.document(keys_url):
        owner.document(keys_url, 201, method="POST", payload={"name": "Notification link fixture"})
    state["org_id"] = str(owner.document(f"/api/0/organizations/{state['org']}/")["id"])
    limited = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Disposable project reader", "scopes": ["project:read"],
    })["token"]
    state["limited"] = {"Authorization": "Bearer " + limited}
    state["dsn"] = dsn(state)
    state["original"] = event(state, send(state))
    path.write_text(json.dumps(state))
    if phase == "prepare":
        assert historical and not cross_hour
        sys.exit(0)
elif phase == "reference":
    state = json.loads(path.read_text())
    assert dsn(state) == state["dsn"]
    rows = browser.document(f"/api/0/projects/{state['org']}/{project_slug}/issues/", headers=state["headers"])
    state["history"], = [row["id"] for row in rows if row["id"] != state["original"]["issue"]]
    print("Historical issue", state["history"], flush=True)
else:
    state = json.loads(path.read_text())
    assert dsn(state) == state["dsn"]
    if not historical:
        check_selection(state, entering=True)
    assert event(state, state["original"]["id"]) == state["original"]
    if phase == "candidate":
        state["replacement"] = event(state, send(state, "alternate"))
        assert state["replacement"]["issue"] != state["original"]["issue"]
        path.write_text(json.dumps(state))
    elif phase == "return":
        assert event(state, state["replacement"]["id"]) == state["replacement"]

check_trends()
if historical:
    check_browser()
    sys.exit(0)
check_quoted_search(state)
check_tag_combinations(state)
check_browser()

# Optional real-time replay, with no change to SDK timestamps or database records.
if phase == "reference" and cross_hour:
    start = state["before"]["24h"][state["original"]["issue"]]["stats"]["24h"][0][0]
    delay = max(0, start + 3602 - time.time())
    print("Waiting for next UTC hour before changing writer", round(delay), flush=True)
    time.sleep(delay)

check_selection(state, entering=False)

if phase == "reference":
    state["selection"] = organization_selection_fixture()
    path.write_text(json.dumps(state))
check_organization_selection(state)
