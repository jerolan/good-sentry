#!/usr/bin/env python3
"""Exercise public HTTP pages and the unchanged Sentry SDK fixture."""
import base64
import html
from http.cookiejar import CookieJar
import json
import os
import re
import subprocess
import sys
import time
from html.parser import HTMLParser
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urljoin, urlsplit
from urllib.request import HTTPCookieProcessor, HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4

class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None

class Links(HTMLParser):
    def __init__(self):
        super().__init__()
        self.links = []
    def handle_starttag(self, tag, attrs):
        for key, value in attrs:
            if tag == "a" and key == "href" and value:
                self.links.append(value)

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "fixtures"))
from ingest_wire import COMPRESSION_FORMATS, GZIP_DECODED_LIMITS, PLAIN_WIRE_LIMITS, send_ingest

phase, env_file, fixture, state_file = sys.argv[1:]
with open(env_file, encoding="utf-8") as f:
    env = dict(line.rstrip("\n").split("=", 1) for line in f)
base = "http://127.0.0.1:" + env["SMOKE_PORT"]
auth = "Basic " + base64.b64encode(("smoke:" + env["SMOKE_PASSWORD"]).encode()).decode()
opener = build_opener(ProxyHandler({}), NoRedirect())

def request(path, data=None, *, headers=None):
    if headers is None:
        headers = {"Authorization": auth}
    req = Request(urljoin(base, path), data=data, headers=headers)
    try:
        with opener.open(req, timeout=3) as response:
            return response.status, response.headers, response.read().decode()
    except HTTPError as error:
        return error.code, error.headers, error.read().decode()

def verify_operator_session():
    cookies = CookieJar()
    browser = build_opener(ProxyHandler({}), HTTPCookieProcessor(cookies))
    with browser.open(base + "/login", timeout=3) as reply:
        assert 'name="identity"' in reply.read().decode()
    data = urlencode({"identity": "smoke", "password": env["SMOKE_PASSWORD"]}).encode()
    with browser.open(Request(base + "/login", data=data), timeout=3) as reply:
        assert reply.geturl() == base + "/"
        assert 'action="/logout"' in reply.read().decode()
    cookie = next(cookie for cookie in cookies if cookie.name == "goodsentry_session")
    assert cookie.path == "/" and not cookie.domain_specified
    assert cookie.has_nonstandard_attr("HttpOnly") and cookie.get_nonstandard_attr("SameSite") == "Lax"
    with browser.open(Request(base + "/logout", data=b""), timeout=3) as reply:
        assert reply.geturl() == base + "/login"
    assert request("/", headers={"Cookie": f"{cookie.name}={cookie.value}"})[0] == 401
    assert request("/")[0] == 200
    print("Native operator session signed in and out while Basic access remained available.")

def ready():
    for _ in range(90):
        try:
            status, _, _ = request("/")
            if status < 500:
                return
        except (URLError, TimeoutError, ConnectionError):
            pass
        time.sleep(1)
    raise AssertionError("Application did not become ready within 90 seconds")

def get(path, expected=200):
    status, _, body = request(path)
    assert status == expected, f"GET {path}: expected {expected}, got {status}"
    return body

def links(body, pattern):
    parser = Links()
    parser.feed(body)
    return sorted({urlsplit(urljoin(base, href)).path for href in parser.links
                   if urlsplit(urljoin(base, href)).netloc == urlsplit(base).netloc
                   and re.fullmatch(pattern, urlsplit(urljoin(base, href)).path)})

def inspect(project):
    issue_pattern = re.escape(project) + r"/issues/[^/]+"
    event_pattern = issue_pattern + r"/events/[^/]+"
    events = {}
    for issue in links(get(project), issue_pattern):
        for event in links(get(issue), event_pattern):
            events[event.rsplit("/", 1)[-1]] = event
    return events

def create_project(name, **fields):
    status, headers, _ = request("/projects", urlencode({"name": name, **fields}).encode())
    location = headers.get("Location", "")
    assert status == 303 and re.fullmatch(r"/projects/[1-9][0-9]*", location), (
        f"Project creation returned HTTP {status}"
    )
    return location

def listed_dsns(body):
    matches = re.findall(r"http://[^\s\"'<>]+", body)
    dsns = [value for value in matches if urlsplit(value).hostname == "127.0.0.1" and
            urlsplit(value).port == int(env["SMOKE_PORT"]) and urlsplit(value).username]
    return dsns

def project_dsn(location):
    dsns = listed_dsns(html.unescape(get(location)))
    assert dsns, "Project page did not contain a local DSN"
    return dsns[0]

def reject_revoked_dsn(dsn):
    parsed = urlsplit(dsn)
    event_id = uuid4().hex
    status, _, _ = request(f"/api{parsed.path}/store/", json.dumps({
        "event_id": event_id, "message": "Revoked test DSN",
    }).encode(), headers={
        "Content-Type": "application/json",
        "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={parsed.username}",
    })
    assert status == 401, f"Native revoked DSN returned HTTP {status}"
    return event_id

def observe_native_project_settings():
    project = create_project("Native Metadata", platform="go")
    dsn = project_dsn(project)
    installed = {**os.environ, "SENTRY_DSN": dsn}
    first = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    settings = project + "/settings"
    assert f'href="{settings}"' in get(project)
    form = get(settings)
    assert 'value="Native Metadata"' in form and 'value="go"' in form
    status, _, invalid = request(settings, urlencode({"name": "", "platform": "python"}).encode())
    assert status == 422 and "Enter a project name" in invalid and 'value="python"' in invalid
    assert "<h1>Native Metadata</h1>" in get(project)
    status, headers, _ = request(settings, urlencode({
        "name": "Native Metadata Updated", "platform": "python",
    }).encode())
    assert status == 303 and headers["Location"] == project
    second = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    result = {"project": project, "dsn": dsn, "events": [first, second]}
    verify_native_project_settings(result)
    return result


def verify_native_project_settings(state):
    project = state["project"]
    body = get(project)
    assert "<h1>Native Metadata Updated</h1>" in body and " · python" in body
    assert project_dsn(project) == state["dsn"]
    assert set(inspect(project)) == set(state["events"])
    assert 'value="python"' in get(project + "/settings")
    print("Native project settings preserved the original DSN and both SDK occurrences.")


def observe_native_project_team_link():
    project = create_project("Native Portal Teams", platform="go")
    dsn = project_dsn(project)
    installed = {**os.environ, "SENTRY_DSN": dsn}
    original = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    path = project + "/teams"
    assert f'href="{path}"' in get(project)
    page = get(path)
    assert "<h1>Project teams</h1>" in page and ">default<" in page and "portal-foreign" not in page
    team = re.search(r'<option value="([0-9]+)">portal-attach</option>', page).group(1)
    form = urlencode({"team_id": team}).encode()
    for _ in range(2):
        status, headers, _ = request(path, form)
        assert status == 303 and headers["Location"] == path
    new = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    result = {"project": project, "dsn": dsn, "events": [original, new]}
    verify_native_project_team_link(result)
    return result


def verify_native_project_team_link(state):
    project = state["project"]
    page = get(project + "/teams")
    assert page.count(">portal-attach<") == 1 and ">default<" in page
    assert "All teams in this organization are linked." in page and "portal-foreign" not in page
    assert "default, portal-attach" in get(project)
    assert project_dsn(project) == state["dsn"]
    assert set(inspect(project)) == set(state["events"])
    print("Native portal team attachment preserved exactly one link, the original DSN and both occurrences.")


def observe_native_project_team_unlink():
    project = create_project("Native Portal Unlink", platform="go")
    dsn = project_dsn(project)
    installed = {**os.environ, "SENTRY_DSN": dsn}
    old = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    path = project + "/teams"
    actions = links(get(path), re.escape(path) + r"/[0-9]+/unlink")
    assert len(actions) == 1
    action = actions[0]
    view = get(action)
    assert re.search(r'<h1(?:\s[^>]*)?>Unlink team</h1>', view) and "Native Portal Unlink" in view and "default" in view
    assert f'href="{path}">Cancel</a>' in view
    assert actions == links(get(path), re.escape(path) + r"/[0-9]+/unlink")
    status, headers, _ = request(action, b"")
    assert status == 303 and headers["Location"] == path
    assert request(action, b"")[0] == 404
    new = subprocess.check_output([fixture], text=True, timeout=30, env=installed).strip()
    result = {"project": project, "dsn": dsn, "events": [old, new]}
    verify_native_project_team_unlink(result)
    return result


def verify_native_project_team_unlink(state):
    project = state["project"]
    path = project + "/teams"
    page = get(path)
    assert "No teams are linked to this project." in page
    assert 'aria-label="Unlink default"' not in page
    assert project_dsn(project) == state["dsn"] and set(inspect(project)) == set(state["events"])
    print("Native portal unlink preserved an active project, original DSN and both occurrences after its last link.")


def rotate_native_key():
    project = create_project("native key rotation")
    original = project_dsn(project)
    status, _, _ = request(project + "/keys", urlencode({"name": "Replacement"}).encode())
    assert status == 303
    body = html.unescape(get(project))
    active = listed_dsns(body)
    assert len(active) == 2 and active[0] == original
    replacement = active[1]
    original_row = next(row for row in body.split('<div class="project-key">')[1:] if original in row)
    removal = re.search(r'action="([^"]+/revoke)"', original_row).group(1)

    # The same installed SDK continues to work throughout the overlap.
    overlap = [subprocess.check_output([fixture], text=True, timeout=30,
                                       env={**os.environ, "SENTRY_DSN": dsn}).strip()
               for dsn in active]
    status, _, _ = request(removal, b"")
    assert status == 303
    assert listed_dsns(html.unescape(get(project))) == [replacement]
    rejected = reject_revoked_dsn(original)
    after = subprocess.check_output([fixture], text=True, timeout=30,
                                    env={**os.environ, "SENTRY_DSN": replacement}).strip()
    return {"project": project, "original": original, "replacement": replacement,
            "events": [*overlap, after], "rejected": rejected}

def verify_native_rotation(rotation):
    assert listed_dsns(html.unescape(get(rotation["project"]))) == [rotation["replacement"]]
    events = inspect(rotation["project"])
    assert all(event in events for event in rotation["events"])
    assert rotation["rejected"] not in events
    reject_revoked_dsn(rotation["original"])
    print("Native DSN rotation preserved overlapping and post-rotation SDK events and revoked the original key.")

def observe_native_environment(project, control):
    name = "native-preprod"
    dsn = project_dsn(project)
    event_id = subprocess.check_output([fixture], text=True, timeout=30,
                                       env={**os.environ, "SENTRY_DSN": dsn, "SENTRY_ENVIRONMENT": name}).strip()
    path = project + "/environments"
    visible = html.unescape(get(path))
    row = next(row for row in re.findall(r"<tr>(.*?)</tr>", visible, re.S) if f">{name}<" in row)
    assert "Hide environment" in row
    action = re.search(r'action="([^"]+)"', row).group(1)
    status, _, _ = request(action, urlencode({"hidden": "true"}).encode())
    assert status == 303
    state = {"project": project, "control": control, "name": name, "events": [event_id]}
    # Another occurrence must not make a hidden environment visible again.
    state["events"].append(subprocess.check_output([fixture], text=True, timeout=30,
                            env={**os.environ, "SENTRY_DSN": dsn, "SENTRY_ENVIRONMENT": name}).strip())
    verify_native_environment(state)
    return state

def verify_native_environment(state):
    path = state["project"] + "/environments"
    name = state["name"]
    assert name not in get(path)
    assert name in get(path + "?visibility=hidden")
    assert name in get(path + "?visibility=all")
    assert name not in get(state["control"] + "/environments?visibility=all")
    events = inspect(state["project"])
    for event_id in state["events"]:
        body = html.unescape(get(events[event_id]))
        assert re.search(r"<dt>Environment</dt>\s*<dd>" + re.escape(name) + r"</dd>", body)
    print("Native environment stayed hidden and both events kept the original environment.")

def observe_native_issue_filter():
    project = create_project("native environment filtering")
    dsn = project_dsn(project)
    events = []
    for environment, variant in (("native-filter-preprod", ""), ("native-filter-production", ""),
                                 ("native-filter-production", "alternate")):
        event_id = subprocess.check_output([fixture], text=True, timeout=30, env={
            **os.environ, "SENTRY_DSN": dsn, "SENTRY_ENVIRONMENT": environment,
            "GOODSENTRY_FIXTURE_VARIANT": variant,
            "GOODSENTRY_FIXTURE_RELEASE": "filter-secondary@1" if variant == "alternate" else "",
        }).strip()
        events.append(event_id)
    paths = inspect(project)
    group = paths[events[0]].split("/events/", 1)[0]
    assert paths[events[1]].split("/events/", 1)[0] == group
    unrelated = paths[events[2]].split("/events/", 1)[0]
    assert unrelated != group
    state = {"project": project, "group": group, "unrelated": unrelated}
    verify_native_issue_filter(state)
    return state

def verify_native_issue_filter(state):
    path = state["project"] + "?environment=native-filter-preprod"
    page = html.unescape(get(path))
    assert 'name="environment"' in page and 'value="native-filter-preprod" selected' in page
    row = next(row for row in re.findall(r"<tr>(.*?)</tr>", page, re.S) if state["group"] in row)
    assert "<td>2</td>" in row
    assert state["unrelated"] + '"' not in page
    page = html.unescape(get(state["project"] + "?environment=native-filter-production"))
    assert state["group"] + '"' in page and state["unrelated"] + '"' in page
    page = html.unescape(get(state["project"] + "?environment=unknown-environment"))
    assert 'value="unknown-environment" selected hidden' in page
    assert "No issues in unknown-environment" in page
    print("Native issue environment filter preserved totals and excluded the unrelated issue.")


def verify_native_issue_order(state):
    project = state["project"]
    primary_first = [state["group"], state["unrelated"]]
    secondary_first = [state["unrelated"], state["group"]]
    for sort, expected in {
        "-last_seen": secondary_first,
        "first_seen": primary_first,
        "-count": primary_first,
        "count": secondary_first,
        "-priority": primary_first,
        "priority": secondary_first,
    }.items():
        query = urlencode({"sort": sort, "environment": "native-filter-production"})
        page = html.unescape(get(project + "?" + query))
        assert 'id="issue-sort"' in page
        assert f'value="{sort}" selected' in page
        assert 'value="native-filter-production" selected' in page
        assert re.findall(r'<a class="table-link" href="(' + re.escape(project) + r'/issues/[0-9]+)">', page) == expected
    query = urlencode({"sort": "count", "status": "unresolved", "environment": "native-filter-production"})
    filtered = get(project + "?" + query)
    assert state["group"] + '"' in filtered and state["unrelated"] + '"' not in filtered
    assert 'value="count" selected' in filtered and 'value="unresolved" selected' in filtered
    get(project + "?sort=unsupported", expected=400)
    print("Native issue list preserved all six orders and combined filters.")



def verify_native_issue_search(state, control):
    project = state["project"]
    for query in ("distinct synthetic", "distin*"):
        params = urlencode({"query": query, "status": "ignored", "environment": "native-filter-production"})
        page = html.unescape(get(project + "?" + params))
        assert 'id="issue-search"' in page and f'value="{query}"' in page
        assert 'value="ignored" selected' in page and 'value="native-filter-production" selected' in page
        assert state["unrelated"] + '"' in page and state["group"] + '"' not in page
    assert "No issues match these filters" in get(project + "?query=distin")
    assert "No issues match these filters" in get(project + "?query=distinct&status=unresolved")
    assert "No issues match these filters" in get(control + "?query=distinct")
    get(project + "?query=%00", expected=400)
    print("Native issue search matched words and title wildcards within project and selected filters.")



def verify_native_issue_tags(state):
    project = state["project"]
    body = get(state["group"])
    match = re.search(r'<section[^>]+aria-labelledby="issue-tags-heading"[^>]*>(.*?)</section>', body, re.S)
    assert match, "Native issue detail did not show tag counts"
    for key, expected in {
        "environment": {"native-filter-preprod": (1, 50), "native-filter-production": (1, 50)},
        "release": {"goodsentry-reference-fixture@1": (2, 100)},
    }.items():
        table = re.search(r"<h3>" + key + r"</h3>.*?<tbody>(.*?)</tbody>", match[1], re.S)
        assert table
        rows = re.findall(r"<tr>\s*<th[^>]*>(.*?)</th>\s*<td>([0-9]+)</td>\s*<td>([0-9]+)%</td>", table[1], re.S)
        actual = {html.unescape(re.sub(r"<[^>]+>", "", text)).strip(): (int(count), int(share))
                  for text, count, share in rows}
        assert actual == expected
    href = project + "?environment=native-filter-preprod"
    assert f'href="{href}"' in match[1]
    page = get(href)
    assert 'value="native-filter-preprod" selected' in page and state["group"] + '"' in page
    assert state["unrelated"] + '"' not in page
    print("Native issue detail displayed tag counts and shares and linked its project environment.")



def verify_native_issue_tag_filter(state, control):
    project = state["project"]
    detail = html.unescape(get(state["unrelated"]))
    tag = {"tag_key": "release", "tag_value": "filter-secondary@1"}
    query = urlencode(tag)
    assert f'href="{project}?{query}"' in detail
    filtered = get(project + "?" + query)
    assert state["unrelated"] + '"' in filtered and state["group"] + '"' not in filtered
    assert "No issues match these filters" in get(control + "?" + query)
    assert "No issues match these filters" in get(project + "?" + query + "&status=unresolved")
    get(project + "?tag_key=release", expected=400)
    print("Native issue detail filtered exact release tags in the correct project.")


def set_native_project_filter_states(state):
    for key, status in (("group", "resolved"), ("unrelated", "ignored")):
        assert request(state[key] + "/status", urlencode({"status": status}).encode())[0] == 303
    verify_native_status_filter(state, "resolved")
    assert request(state["group"] + "/status", b"status=unresolved")[0] == 303
    verify_native_status_filter(state, "unresolved")
    verify_native_issue_order(state)
    get(state["project"] + "?status=not-a-status", expected=400)


def verify_native_status_filter(state, status):
    prefix = state["project"]
    def filtered(query_status, environment):
        query = urlencode({"status": query_status, "environment": environment})
        page = html.unescape(get(prefix + "?" + query))
        assert 'id="issue-status-filter"' in page
        assert f'value="{query_status}" selected' in page
        assert f'value="{environment}" selected' in page
        return page

    body = filtered(status, "native-filter-preprod")
    row = next(row for row in re.findall(r"<tr>(.*?)</tr>", body, re.S) if state["group"] in row)
    assert "<td>2</td>" in row and state["unrelated"] + '"' not in body
    assert state["unrelated"] + '"' in filtered("ignored", "native-filter-production")
    assert "No issues match these filters" in filtered("ignored", "native-filter-preprod")
    print("Native status and environment filters preserved issue totals.")


def observe_native_issue_status():
    project = create_project("native triage")
    dsn = project_dsn(project)
    env_for_fixture = {**os.environ, "SENTRY_DSN": dsn}
    original = subprocess.check_output([fixture], text=True, timeout=30, env=env_for_fixture).strip()
    issue = inspect(project)[original].split("/events/", 1)[0]

    def update(status):
        response, _, _ = request(issue + "/status", urlencode({"status": status}).encode())
        assert response == 303

    update("resolved")
    retry_env = {**env_for_fixture, "GOODSENTRY_FIXTURE_EVENT_ID": original}
    assert subprocess.check_output([fixture], text=True, timeout=30, env=retry_env).strip() == original
    assert 'data-issue-status="resolved"' in get(issue) and "1 events" in get(issue)

    reopened = subprocess.check_output([fixture], text=True, timeout=30, env=env_for_fixture).strip()
    assert 'data-issue-status="unresolved"' in get(issue) and "2 events" in get(issue)
    update("ignored")
    ignored = subprocess.check_output([fixture], text=True, timeout=30, env=env_for_fixture).strip()
    state = {"project": project, "issue": issue, "events": [original, reopened, ignored]}
    verify_native_issue_status(state)
    return state

def verify_native_issue_status(state):
    body = get(state["issue"])
    assert 'data-issue-status="ignored"' in body and "3 events" in body
    assert all(event in body for event in state["events"])
    print("Native issue kept its ID, occurrences and ignored status.")

def assign_native_issue_team(state):
    page = get(state["issue"])
    assert 'id="assigned-team"' in page, "Native issue did not expose team assignment"
    selector = re.search(r'<select id="assigned-team"[^>]*>(.*?)</select>', page, re.S)
    team = re.search(r'<option value="([0-9]+)"[^>]*>#default</option>', selector.group(1))
    assert team
    action = state["issue"] + "/assignment"
    payload = urlencode({"team_id": team.group(1)}).encode()
    status, headers, _ = request(action, payload)
    assert status == 303 and headers["Location"] == state["issue"]
    state["assigned_team"] = team.group(1)
    verify_native_issue_team(state)

    assert request(action, urlencode({"team_id": "999999"}).encode())[0] == 404
    assert request(action, b"")[0] == 400
    verify_native_issue_team(state)
    assert request(action, urlencode({"team_id": "unassigned"}).encode())[0] == 303
    assert 'data-assigned-team-id="0"' in get(state["issue"])
    assert request(action, payload)[0] == 303


def verify_native_issue_team(state):
    page = get(state["issue"])
    assert f'data-assigned-team-id="{state["assigned_team"]}"' in page and "#default" in page
    assert 'data-issue-status="ignored"' in page and all(event in page for event in state["events"])
    print("Native issue retained its team assignment, status and event links.")


def write_native_issue_comment(triage):
    path = triage["issue"]
    page = get(path)
    assert 'id="issue-comment-text"' in page
    assert "No comments yet." in page
    text = "Native issue comment <review> & evidence.\nRetain its occurrences."
    action = path + "/comments"
    assert request(action, urlencode({"text": ""}).encode())[0] == 400
    status, headers, _ = request(action, urlencode({"text": text}).encode())
    assert status == 303 and headers["Location"] == path
    page = get(path)
    comment = re.search(r'data-issue-comment-id="([0-9]+)"', page)
    assert comment
    triage["comment"] = {"id": comment.group(1), "text": text}
    verify_native_issue_comment(triage)


def verify_native_issue_comment(triage):
    page = get(triage["issue"])
    sample = triage["comment"]
    article = re.search(r'data-issue-comment-id="' + sample["id"] + r'"[^>]*>(.*?)</article>', page, re.S)
    assert article and sample["text"] in html.unescape(article.group(1))
    assert "Operator" in article.group(1) and re.search(r'<time\b[^>]*\bdatetime="[^"]+"', article.group(1))
    assert "&lt;review&gt; &amp; evidence." in page
    assert 'data-issue-status="ignored"' in page and all(event in page for event in triage["events"])
    print("Native portal retained the issue comment with its author and original event history.")


def moderate_native_issue_comment(triage):
    path = triage["issue"] + "/comments"
    sample = triage["comment"]
    body = get(triage["issue"])
    existing = re.search(r'data-issue-comment-id="' + sample["id"] + r'"[^>]*>(.*?)</article>', body, re.S).group(1)
    clock = re.search(r'<time\b[^>]*\bdatetime="([^"]+)"', existing).group(1)
    assert f'action="{path}/{sample["id"]}/edit"' in existing
    replacement = sample["text"] + "\nEdited while preserving <review> & evidence."
    status, _, _ = request(path + f"/{sample['id']}/edit", urlencode({"text": replacement}).encode())
    assert status == 303
    sample["text"] = replacement
    edited = re.search(r'data-issue-comment-id="' + sample["id"] + r'"[^>]*>(.*?)</article>', get(triage["issue"]), re.S).group(1)
    assert clock in edited
    assert request(path, b"text=Disposable+native+comment")[0] == 303
    body = get(triage["issue"])
    ids = re.findall(r'data-issue-comment-id="([0-9]+)"', body)
    assert len(ids) == 2 and ids[1] == sample["id"]
    assert request(path + f"/{ids[0]}/delete", b"")[0] == 303
    assert request(path + f"/{ids[0]}/delete", b"")[0] == 404
    assert f'data-issue-comment-id="{ids[0]}"' not in get(triage["issue"])
    verify_native_issue_comment(triage)
    print("Native comment edit retained its timestamp and author and deletion removed only the chosen comment.")


def observe_native_named_issue_resolution():
    project = create_project("native named resolution")
    dsn = project_dsn(project)

    def occurrence(version):
        return subprocess.check_output([fixture], text=True, timeout=30, env={
            **os.environ, "SENTRY_DSN": dsn, "GOODSENTRY_FIXTURE_RELEASE": version or "",
            "GOODSENTRY_FIXTURE_NO_RELEASE": "1" if version is None else "",
        }).strip()

    version = "native-named@1"
    events = [occurrence(version)]
    path = inspect(project)[events[0]].split("/events/", 1)[0]
    target = path + "/resolve-in-release"

    def resolve(release):
        status, headers, _ = request(target, urlencode({"version": release}).encode())
        assert status == 303 and headers["Location"] == path

    page = get(path)
    assert 'id="resolution-release"' in page
    assert request(target, urlencode({"version": "missing-local-release"}).encode())[0] == 404
    resolve(version)
    for release in (version, None):
        events.append(occurrence(release))
        page = get(path)
        assert 'data-issue-status="resolved"' in page and f'data-resolved-release="{version}"' in page
    newer = "native-named@2"
    events.append(occurrence(newer))
    page = get(path)
    assert 'data-issue-status="unresolved"' in page and "data-resolved-release=" not in page
    resolve(newer)
    assert request(path + "/status", urlencode({"status": "ignored"}).encode())[0] == 303
    assert "data-resolved-release=" not in get(path)
    assert request(path + "/status", urlencode({"status": "resolved"}).encode())[0] == 303
    assert "data-resolved-release=" not in get(path)
    resolve(newer)
    state = {"issue": path, "version": newer, "events": events}
    verify_native_named_issue_resolution(state)
    return state


def verify_native_named_issue_resolution(state):
    page = get(state["issue"])
    assert 'data-issue-status="resolved"' in page
    assert f'data-resolved-release="{state["version"]}"' in page
    assert all(event in page for event in state["events"])
    print("Native issue retained its named resolution and occurrences.")


def observe_native_next_issue_resolution():
    project = create_project("native next release resolution")
    dsn = project_dsn(project)

    def occurrence(version):
        return subprocess.check_output([fixture], text=True, timeout=30, env={
            **os.environ, "SENTRY_DSN": dsn, "GOODSENTRY_FIXTURE_RELEASE": version or "",
            "GOODSENTRY_FIXTURE_NO_RELEASE": "1" if version is None else "",
        }).strip()

    events = [occurrence(None)]
    path = inspect(project)[events[0]].split("/events/", 1)[0]
    action = path + "/resolve-in-next-release"
    assert f'action="{action}"' in get(path)
    assert request(action, b"")[0] == 303
    page = get(path)
    assert 'data-issue-status="resolved"' in page and "data-resolved-release=" not in page
    events.append(occurrence(None))
    assert 'data-issue-status="unresolved"' in get(path)

    for version in ("native-next@9", "native-next@1"):
        assert request(project + "/releases", urlencode({"version": version}).encode())[0] == 303
    assert request(action, b"")[0] == 303
    for release in ("native-next@1", None):
        events.append(occurrence(release))
        page = get(path)
        assert 'data-issue-status="resolved"' in page and 'data-resolved-release="native-next@1"' in page
    newer = "native-next@2"
    events.append(occurrence(newer))
    assert 'data-issue-status="unresolved"' in get(path)
    assert request(action, b"")[0] == 303
    state = {"issue": path, "version": newer, "events": events}
    verify_native_named_issue_resolution(state)
    print("Native next-release resolution handled both empty and populated catalogs.")
    return state


def observe_native_release(control):
    project = create_project("native SDK release")
    version = "native-sdk@1.0.0"
    event = subprocess.check_output([fixture], text=True, timeout=30, env={
        **os.environ, "SENTRY_DSN": project_dsn(project), "GOODSENTRY_FIXTURE_RELEASE": version,
    }).strip()
    state = {"project": project, "event": event, "version": version, "control": control}
    verify_native_release(state)
    return state

def verify_native_release(state):
    project, version = state["project"], state["version"]
    body = html.unescape(get(inspect(project)[state["event"]]))
    target = re.search(r'<a href="([^"]+/releases\?version=[^"]+)">' + re.escape(version) + r"</a>", body).group(1)
    assert version in get(target)
    assert version in get(project + "/releases")
    get(state["control"] + "/releases?" + urlencode({"version": version}), 404)
    print(f"Native SDK release {version} matched its event and project catalog.")

def observe_native_manual_release():
    project = create_project("native manual release")
    version, ref = "native-ship@2.0", "refs/tags/native-ship-2.0"
    path = project + "/releases"
    target = path + "?" + urlencode({"version": version})
    dates = []
    for supplied in (ref, "ignored-ref"):
        status, headers, _ = request(path, urlencode({"version": version, "ref": supplied}).encode())
        assert status == 303 and headers["Location"] == target
        body = get(target)
        assert f"<dd>{ref}</dd>" in body
        dates.append(re.search(r'<time datetime="([^"]+)"', body).group(1))
    assert dates[0] == dates[1]

    event = subprocess.check_output([fixture], text=True, timeout=30, env={
        **os.environ, "SENTRY_DSN": project_dsn(project), "GOODSENTRY_FIXTURE_RELEASE": version,
    }).strip()
    state = {"project": project, "event": event, "version": version, "ref": ref, "date": dates[0]}
    verify_native_manual_release(state)
    return state

def verify_native_manual_release(state):
    project, version = state["project"], state["version"]
    path = project + "/releases"
    assert get(path).count(f">{version}</a>") == 1
    detail = get(path + "?" + urlencode({"version": version}))
    assert f"<dd>{state['ref']}</dd>" in detail and f'datetime="{state["date"]}"' in detail
    event = get(inspect(project)[state["event"]])
    assert f">{version}</a>" in event
    print(f"Manual native release {version} retained its metadata and linked occurrence.")

def observe_native_deployment(release):
    path = release["project"] + "/releases"
    data = urlencode({
        "version": release["version"], "environment": "native-stage",
        "url": "https://deploy.example.test/native", "date_finished": "2026-11-30T04:16",
    }).encode()
    status, headers, _ = request(path + "/deploys", data)
    assert status == 303
    detail = headers["Location"]
    verify_native_deployment(detail)
    return detail

def verify_native_deployment(detail):
    page = get(detail)
    row = re.search(r'<tr data-deploy-id="[0-9]+">(.*?)</tr>', page, re.S).group(1)
    assert "<td>native-stage</td>" in row and 'href="https://deploy.example.test/native"' in row
    assert 'datetime="2026-11-30T04:16:00Z"' in row and row.count('datetime=') == 1
    print("Native release deployment retained its environment, link and optional timestamps.")

def observe_native_release_commits(release):
    path = release["project"] + "/releases"
    final = [{"id": "native-final", "message": "Native commit fixture", "authorName": "Fixture Author"}]
    for items in ([{"id": "native-initial"}], final):
        status, headers, _ = request(path + "/commits", urlencode({
            "version": release["version"], "commits": json.dumps(items),
        }).encode())
        assert status == 303
    detail = headers["Location"]
    verify_native_release_commits(detail)
    return detail

def verify_native_release_commits(detail):
    page = get(detail)
    assert 'data-commit-count="1"' in page and 'data-commit-id="native-final"' in page
    assert "Fixture Author" in page and "Native commit fixture" in page
    assert "native-initial" not in page and "<td>native-stage</td>" in page
    print("Native release preserved replacement commits alongside its deployment.")

def observe_native_repository(release):
    project = release["project"]
    name = "example/native"
    path = project + "/repositories"
    data = urlencode({"name": name, "url": "https://code.example.test/native",
                      "provider": json.dumps({"id": "local-git", "name": "Local Git"})}).encode()
    status, headers, _ = request(path, data)
    assert status == 303 and headers["Location"] == path
    assert request(path, data)[0] == 409
    body = get(path)
    assert "Local Git" in body and "https://code.example.test/native" in body
    repo_id = re.search(r'<li data-repository-id="([0-9]+)">\s*<strong>example/native</strong>', body).group(1)
    assign = project + "/releases/repository"
    version = {"version": release["version"]}
    association = urlencode({**version, "repository_id": repo_id}).encode()
    status, headers, _ = request(assign, association)
    assert status == 303
    state = {"catalog": path, "name": name, "id": repo_id, "detail": headers["Location"]}
    assert request(assign, urlencode(version).encode())[0] == 400
    verify_native_repository(state)
    assert request(assign, urlencode({**version, "repository_id": ""}).encode())[0] == 303
    assert f">{name}</a>" not in get(state["detail"])
    assert request(assign, association)[0] == 303
    return state


def verify_native_repository(state):
    body = get(state["catalog"])
    assert re.search(r'<li data-repository-id="' + state["id"] + r'">\s*<strong>' + state["name"], body)
    detail = get(state["detail"])
    assert f'>{state["name"]}</a>' in detail
    assert 'data-commit-id="native-final"' in detail and "<td>native-stage</td>" in detail
    print("Native repository association retained the release commit and deployment.")


def edit_native_release(release, detail):
    path = release["project"] + "/releases/metadata"
    ref = "refs/heads/native-edited"
    canonical_date = "2026-11-30T07:22:00.125Z"
    fields = {"version": release["version"], "ref": ref}
    assert request(path, urlencode(fields).encode())[0] == 400
    assert request(path, urlencode({**fields, "date_released": "2026-11-30T07:22:00"}).encode())[0] == 400
    verify_native_manual_release(release)

    blank = {"version": release["version"], "ref": "", "date_released": ""}
    assert request(path, urlencode(blank).encode())[0] == 303
    page = get(detail)
    assert "<dt>Release date</dt>" not in page and "<dt>Source reference</dt>" not in page
    assert 'data-commit-id="native-final"' in page and "<td>native-stage</td>" in page

    changed = {**fields, "date_released": "2026-11-30T01:22:00.125-06:00"}
    status, headers, _ = request(path, urlencode(changed).encode())
    assert status == 303 and headers["Location"] == detail
    release.update({"ref": ref, "date": canonical_date})
    verify_native_manual_release(release)
    print("Native release metadata accepted an offset, preserved milliseconds, and kept its release link.")


def send_stackless_occurrence(project):
    dsn = urlsplit(project_dsn(project))
    event_id = uuid4().hex
    event = {"event_id": event_id, "exception": {"values": [{"type": "Error", "value": "Stack omitted by SDK"}]}}
    payload = "\n".join(json.dumps(part) for part in (
        {"event_id": event_id}, {"type": "event"}, event
    )).encode()
    status, _, body = request(f"/api{dsn.path}/envelope/", payload, headers={
        "Content-Type": "application/x-sentry-envelope",
        "X-Sentry-Auth": f"Sentry sentry_key={dsn.username}",
    })
    assert status == 200, f"Stackless envelope should be accepted, got HTTP {status}"
    assert json.loads(body)["id"] == event_id, "Ingest response did not identify the occurrence"
    return event_id

def observe_native_short_id(project, event_id):
    event_path = inspect(project)[event_id]
    issue_path = event_path.split("/events/", 1)[0]
    detail = get(issue_path)
    code = re.search(r'<p class="eyebrow">([A-Z0-9_-]+)</p>', detail).group(1)
    assert re.fullmatch(r"VERIFIED-NATIVE-ONBOARDING-[0-9A-V]+", code)
    query = urlencode({"organization": "workspace", "short_id": code.lower()})
    status, headers, _ = request("/issues/lookup?" + query)
    assert status == 303 and headers.get("Location") == issue_path
    query = urlencode({"organization": "other-workspace", "short_id": code})
    get("/issues/lookup?" + query, 404)
    print(f"Native short ID {code} resolved to the original issue.")

def verify_stackless_occurrence(project, event_id):
    events = inspect(project)
    assert event_id in events, "Sanitized occurrence without frames is missing from the portal"
    page = html.unescape(get(events[event_id]))
    assert "Stack omitted by SDK" in page
    assert "No stack trace available" in page
    print(f"Stackless occurrence {event_id}: {events[event_id]}")

def verify_legacy_occurrence(project, event_id):
    events = inspect(project)
    assert event_id in events, "Legacy store occurrence is missing from the portal"
    page = html.unescape(get(events[event_id]))
    assert "goodsentry reference: synthetic backend exception" in page
    assert "store_fixture.py" in page and "captureSyntheticException" in page
    assert 'aria-labelledby="event-tags-heading"' in page
    assert "<dt>legacy_channel</dt>" in page and "synthetic & gold" in page
    print(f"Legacy store occurrence {event_id}: {events[event_id]}")


def verify_csp_occurrence(project):
    for event_id, event_url in inspect(project).items():
        detail = html.unescape(get(event_url))
        if "https://native.assets.example.test/theme.css" not in detail:
            continue
        assert "Content Security Policy report" in detail and "style-src-elem" in detail
        assert "https://app.example.test/csp/native" in detail
        assert "report" in detail and "200" in detail
        assert "fixture sample [Filtered]" in detail and "contact=[Filtered]" in detail
        assert "fixturecsp@example.test" not in detail
        print(f"Native CSP occurrence {event_id}: {event_url}")
        return event_id
    raise AssertionError("CSP report is missing from the project")


def native_wire_id(project, transport, marker, event_id):
    if transport != "security":
        return event_id
    return next(
        captured for captured, path in inspect(project).items()
        if f"https://{marker}.assets.example.test/theme.css" in get(path)
    )


def capture_native_compressed(project, security_url):
    fixture = {"dsn": project_dsn(project), "security_url": security_url}
    events = {}
    for codec, formats in COMPRESSION_FORMATS.items():
        for transport in ("envelope", "store", "security"):
            for encoding in formats:
                marker = "nativewire" + transport + encoding
                event_id, status, _, _ = send_ingest(fixture, transport, marker, encoding)
                assert status == (201 if transport == "security" else 200), (transport, encoding, status)
                events[marker] = native_wire_id(project, transport, marker, event_id)
            _, status, _, _ = send_ingest(fixture, transport, "nativeinvalid" + transport + codec, "invalid-" + codec)
            assert status == 400, (transport, codec, status)
    assert "nativeinvalid" not in get(project)
    return events


def capture_native_wire_limits(project, security_url, limits, encoding=""):
    fixture = {"dsn": project_dsn(project), "security_url": security_url}
    events = {}
    mode = encoding or "plain"
    for transport, limit in limits.items():
        marker = f"native{mode}-{transport}"
        event_id, status, _, _ = send_ingest(fixture, transport, marker, encoding, body_size=limit)
        assert status == (201 if transport == "security" else 200), (transport, status)
        events[marker] = native_wire_id(project, transport, marker, event_id)
        _, status, _, _ = send_ingest(fixture, transport, f"nativeoversized-{mode}-{transport}", encoding, body_size=limit + 1)
        exceeds_limit = 400 if encoding and transport != "envelope" else 413
        assert status == exceeds_limit, (transport, encoding, status)
    assert "nativeoversized" not in get(project)
    return events


def verify_native_wire_captures(project, events):
    occurrences = inspect(project)
    for marker, event_id in events.items():
        page = get(occurrences[event_id])
        expected = (f"https://{marker}.assets.example.test/theme.css"
                    if "security" in marker else "local wire " + marker)
        assert expected in page
    print("Native envelope, store, and CSP preserved plain and gzip boundary captures and the compressed fixtures.")


def verify_native_frame_search(project, control, ids):
    occurrences = inspect(project)
    paths = [occurrences[event_id] for event_id in ids]
    issue = paths[0].split("/events/")[0]
    assert all(path.split("/events/")[0] == issue for path in paths)
    for name in ("firsthaystack.go", "secondhaystack.go"):
        query = "?" + urlencode({"query": name, "status": "unresolved"})
        page = get(project + query)
        assert issue + '"' in page and "<td>2</td>" in page
        assert "No issues match these filters" in get(control + query)
    assert "No issues match these filters" in get(project + "?query=privatefolder")
    print("Native scope found each basename and preserved the grouped issue and occurrence count.")


def verify_native_frame_scrub(project, ids):
    occurrences = inspect(project)
    paths = [occurrences[event_id] for event_id in ids]
    assert len({path.split("/events/")[0] for path in paths}) == 1
    for path in paths:
        detail = html.unescape(get(path))
        assert "fixtureStackSymbol [Filtered]" in detail
        assert "fixture/frames/[Filtered]" in detail and ":731" in detail
        assert "@example.test" not in detail
    print("Native stack preserved one issue and both captured frames after filtering their text.")


def verify_browser_occurrences(project, ids):
    events = inspect(project)
    for kind, event_id in ids.items():
        assert event_id in events, f"Browser SDK {kind} missing from {project}"
        detail = html.unescape(get(events[event_id]))
        assert f"goodsentry browser {kind} native [Filtered]" in detail
        assert "parity_fixture" in detail and "browser capture" in detail
        assert "before browser capture [Filtered]" in detail
        assert "sample-visible" in detail and "sample-route" in detail
        for original in ("fixture-context-marker", "fixture-nested-marker", "fixture-pair-marker", "é@exemple.test"):
            assert original not in detail
        if kind == "exception":
            assert "captureBrowserFixtureException" in detail
        print(f"Native browser SDK {kind}: {event_id}")


def verify_native_reports(project, ids):
    events = inspect(project)
    for mode, event_id in ids.items():
        event_path = events[event_id]
        issue = event_path.split("/events/", 1)[0]
        articles = re.findall(r'<article class="user-report">(.*?)</article>',
                              html.unescape(get(issue)), flags=re.DOTALL)
        expected = f"goodsentry feedback native {mode}"
        report = next((entry for entry in articles if expected in entry and f'href="{event_path}"' in entry), None)
        assert report, f"Native {mode} report missing for {event_id}"
        assert "Local Reporter" in report and "reporter@example.com" in report
        print(f"Native {mode} feedback: {event_id}")


def receiver_attempts():
    with opener.open("http://127.0.0.1:" + env["RECEIVER_PORT"] + "/inspect", timeout=3) as response:
        return json.load(response) or []

def verify_webhooks(state, found):
    for _ in range(30):
        attempts = receiver_attempts()
        if all(any(a.get("event_id") == event for a in attempts) for event in state["ids"]):
            break
        time.sleep(1)
    for i, event in enumerate(state["ids"]):
        path = found[i][event]
        issue = path.split("/")[-3]
        project = state["projects"][i].split("/")[-1]
        endpoint = "/success" if i == 0 else "/failure"
        matching = [a for a in attempts if a.get("event_id") == event and str(a.get("project_id")) == project and str(a.get("issue_id")) == issue and a.get("path") == endpoint]
        assert matching, f"Missing or invalid webhook attempt for event {event}, project {project}, issue {issue}, endpoint {endpoint}"
        print(f"Webhook {endpoint}: project {project}, issue {issue}, event {event}, receiver status {204 if i == 0 else 503}")

def verify(state):
    for attempt in range(30):
        found = [inspect(p) for p in state["projects"]]
        if all(state["ids"][i] in found[i] for i in range(2)):
            break
        time.sleep(1)
    for i in range(2):
        own, other = state["ids"][i], state["ids"][1-i]
        if own not in found[i]:
            parser = Links()
            parser.feed(get(state["projects"][i]))
            raise AssertionError(f"SDK event {own} absent from project {i}; project links: {parser.links}; discovered event paths: {found[i]}")
        assert other not in found[i], f"SDK event {other} leaked into project {i}"
        page = html.unescape(get(found[i][own]))
        assert "goodsentry reference: synthetic backend exception" in page
        assert "captureSyntheticException" in page
        assert "main.go" in page
        foreign_path = found[1-i][other].replace(state["projects"][1-i] + "/", state["projects"][i] + "/", 1)
        get(foreign_path, 404)
    verify_webhooks(state, found)
    print("Both SDK events are visible only in their own project.")
    if phase == "verify":
        for i in range(2):
            print(f"Persisted SDK event {state['ids'][i]}: {found[i][state['ids'][i]]}")

ready()
try:
    opener.open(Request(base + "/projects"), timeout=3)
    raise AssertionError("Unauthenticated portal request succeeded")
except HTTPError as error:
    assert error.code == 401, f"Unauthenticated portal returned {error.code}, expected 401"
if phase == "create":
    verify_operator_session()
    metadata = observe_native_project_settings()
    team_link = observe_native_project_team_link()
    team_unlink = observe_native_project_team_unlink()
    projects, ids = [], []
    for name in ("smoke one", "smoke two"):
        location = create_project(name)
        projects.append(location)
        endpoint = "/success" if len(projects) == 1 else "/failure"
        status, headers, _ = request(location + "/webhook", urlencode({"url": "http://receiver:8090" + endpoint}).encode())
        assert status == 303 and headers.get("Location") == location, f"Webhook configuration: HTTP {status}, Location {headers.get('Location')!r}"
        result = subprocess.run([fixture], env={**os.environ, "SENTRY_DSN": project_dsn(location)}, capture_output=True, text=True, timeout=30)
        assert result.returncode == 0, "SDK fixture failed: " + result.stderr
        event_id = result.stdout.strip()
        assert re.fullmatch(r"[0-9a-f]{32}", event_id), "Fixture did not return an SDK event ID"
        ids.append(event_id)
    assert ids[0] != ids[1], "Fixture returned duplicate SDK event IDs"
    team = re.search(r'<option value="([1-9][0-9]*)">Workspace / default</option>', get("/"))
    assert team, "Default organization and team missing from project creation"
    stackless_project = create_project("smoke without frames", team_id=team.group(1),
                                       slug="verified-native-onboarding", platform="go")
    detail = html.unescape(get(stackless_project))
    assert "Workspace / default" in detail
    assert "verified-native-onboarding · go" in detail
    stackless_id = send_stackless_occurrence(stackless_project)
    legacy_fixture = Path(__file__).resolve().parents[1] / "fixtures/legacy_store.py"
    legacy_id = subprocess.check_output(
        ["python3", legacy_fixture],
        env={**os.environ, "SENTRY_DSN": project_dsn(stackless_project),
             "GOODSENTRY_LEGACY_TAGS": json.dumps([["legacy_channel", "synthetic & gold"]])},
        text=True,
        timeout=15,
    ).strip()
    reporting_url = re.search(
        r"http://127[.]0[.]0[.]1:[0-9]+/api/[0-9]+/security/[?]glitchtip_key=[a-f0-9]{32}",
        html.unescape(get(stackless_project)),
    )
    assert reporting_url, "Project page did not display a CSP reporting URL"
    subprocess.run(["python3", legacy_fixture.with_name("csp_report.py"), "native"],
                   env={**os.environ, "CSP_REPORT_URL": reporting_url.group(0),
                        "GOODSENTRY_CSP_POLICY_FIXTURE": "1"}, check=True, timeout=15)
    csp_id = verify_csp_occurrence(stackless_project)
    wire_ids = capture_native_compressed(stackless_project, reporting_url.group(0))
    wire_ids.update(capture_native_wire_limits(stackless_project, reporting_url.group(0), PLAIN_WIRE_LIMITS))
    wire_ids.update(capture_native_wire_limits(stackless_project, reporting_url.group(0), GZIP_DECODED_LIMITS, encoding="gzip"))
    verify_native_wire_captures(stackless_project, wire_ids)
    browser_ids = json.loads(subprocess.check_output(
        ["python3", "-B", legacy_fixture.with_name("browser_sdk.py"), "native"],
        text=True,
        env={**os.environ, "SENTRY_DSN": project_dsn(stackless_project)},
        timeout=65,
    ))
    verify_browser_occurrences(stackless_project, browser_ids)
    frame_ids = [subprocess.check_output([fixture], text=True, timeout=30, env={
        **os.environ, "SENTRY_DSN": project_dsn(stackless_project),
        "GOODSENTRY_FIXTURE_FRAME_PROBE": probe,
    }).strip() for probe in ("nativefirstframe@example.test", "nativesecondframe@example.test")]
    verify_native_frame_scrub(stackless_project, frame_ids)
    frame_search_ids = [subprocess.check_output([fixture], text=True, timeout=30, env={
        **os.environ, "SENTRY_DSN": project_dsn(stackless_project),
        "GOODSENTRY_FIXTURE_SEARCH_FILE": "privatefolder/" + name,
    }).strip() for name in ("firsthaystack.go", "secondhaystack.go")]
    verify_native_frame_search(stackless_project, projects[1], frame_search_ids)
    report_ids = {}
    for mode in ("legacy", "modern", "embed"):
        dsn = project_dsn(stackless_project)
        associated = subprocess.check_output([fixture], text=True, timeout=30,
                                             env={**os.environ, "SENTRY_DSN": dsn}).strip()
        subprocess.run(["python3", "-B", legacy_fixture.with_name("feedback_submit.py"), mode, associated, "native"],
                       check=True, timeout=15, env={**os.environ, "SENTRY_DSN": dsn})
        report_ids[mode] = associated
    verify_native_reports(stackless_project, report_ids)
    environment = observe_native_environment(stackless_project, projects[1])
    issue_filter = observe_native_issue_filter()
    set_native_project_filter_states(issue_filter)
    verify_native_issue_tags(issue_filter)
    verify_native_issue_tag_filter(issue_filter, projects[1])
    verify_native_issue_search(issue_filter, projects[1])
    triage = observe_native_issue_status()
    assign_native_issue_team(triage)
    write_native_issue_comment(triage)
    moderate_native_issue_comment(triage)
    named_resolution = observe_native_named_issue_resolution()
    next_resolution = observe_native_next_issue_resolution()
    release = observe_native_release(projects[1])
    manual = observe_native_manual_release()
    deployment = observe_native_deployment(manual)
    commits = observe_native_release_commits(manual)
    repository = observe_native_repository(manual)
    edit_native_release(manual, commits)
    rotation = rotate_native_key()
    verify_native_rotation(rotation)
    state = {"metadata": metadata, "team_link": team_link, "team_unlink": team_unlink, "environment": environment, "issue_filter": issue_filter, "triage": triage, "named_resolution": named_resolution, "next_resolution": next_resolution, "release": release, "manual_release": manual, "deployment": deployment, "commits": commits, "repository": repository, "rotation": rotation, "projects": projects, "ids": ids, "stackless_project": stackless_project,
             "stackless_id": stackless_id, "legacy_id": legacy_id, "csp_id": csp_id, "browser_ids": browser_ids, "report_ids": report_ids, "frame_ids": frame_ids, "frame_search_ids": frame_search_ids, "wire_ids": wire_ids}
    verify(state)
    verify_stackless_occurrence(stackless_project, stackless_id)
    observe_native_short_id(stackless_project, stackless_id)
    verify_legacy_occurrence(stackless_project, legacy_id)
    with open(state_file, "w", encoding="utf-8") as f:
        json.dump(state, f)
elif phase == "verify":
    with open(state_file, encoding="utf-8") as f:
        state = json.load(f)
    verify(state)
    verify_stackless_occurrence(state["stackless_project"], state["stackless_id"])
    observe_native_short_id(state["stackless_project"], state["stackless_id"])
    verify_legacy_occurrence(state["stackless_project"], state["legacy_id"])
    assert verify_csp_occurrence(state["stackless_project"]) == state["csp_id"]
    verify_browser_occurrences(state["stackless_project"], state["browser_ids"])
    verify_native_frame_scrub(state["stackless_project"], state["frame_ids"])
    verify_native_frame_search(state["stackless_project"], state["projects"][1], state["frame_search_ids"])
    verify_native_wire_captures(state["stackless_project"], state["wire_ids"])
    verify_native_reports(state["stackless_project"], state["report_ids"])
    verify_native_rotation(state["rotation"])
    verify_native_project_settings(state["metadata"])
    verify_native_project_team_link(state["team_link"])
    verify_native_project_team_unlink(state["team_unlink"])
    verify_native_environment(state["environment"])
    verify_native_issue_filter(state["issue_filter"])
    verify_native_status_filter(state["issue_filter"], "unresolved")
    verify_native_issue_order(state["issue_filter"])
    verify_native_issue_tags(state["issue_filter"])
    verify_native_issue_tag_filter(state["issue_filter"], state["projects"][1])
    verify_native_issue_search(state["issue_filter"], state["projects"][1])
    verify_native_issue_status(state["triage"])
    verify_native_issue_team(state["triage"])
    verify_native_issue_comment(state["triage"])
    verify_native_named_issue_resolution(state["named_resolution"])
    verify_native_named_issue_resolution(state["next_resolution"])
    verify_native_release(state["release"])
    verify_native_manual_release(state["manual_release"])
    verify_native_deployment(state["deployment"])
    verify_native_release_commits(state["commits"])
    verify_native_repository(state["repository"])
else:
    raise SystemExit("Unknown phase")
