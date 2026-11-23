#!/usr/bin/env python3
"""Exercise public HTTP pages and the unchanged Sentry SDK fixture."""
import base64
import html
import json
import os
import re
import subprocess
import sys
import time
from html.parser import HTMLParser
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urljoin, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener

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

phase, env_file, fixture, state_file = sys.argv[1:]
with open(env_file, encoding="utf-8") as f:
    env = dict(line.rstrip("\n").split("=", 1) for line in f)
base = "http://127.0.0.1:" + env["SMOKE_PORT"]
auth = "Basic " + base64.b64encode(("smoke:" + env["SMOKE_PASSWORD"]).encode()).decode()
opener = build_opener(ProxyHandler({}), NoRedirect())

def request(path, data=None):
    req = Request(urljoin(base, path), data=data, headers={"Authorization": auth})
    try:
        with opener.open(req, timeout=3) as response:
            return response.status, response.headers, response.read().decode()
    except HTTPError as error:
        return error.code, error.headers, error.read().decode()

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
        foreign_path = found[1-i][other].replace(state["projects"][1-i] + "/", state["projects"][i] + "/", 1)
        get(foreign_path, 404)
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
    projects, ids = [], []
    for name in ("smoke one", "smoke two"):
        status, headers, _ = request("/projects", urlencode({"name": name}).encode())
        location = headers.get("Location", "")
        assert status == 303 and re.fullmatch(r"/projects/[^/]+", location), f"Project creation: HTTP {status}, Location {location!r}"
        projects.append(location)
        body = html.unescape(get(location))
        matches = re.findall(r"http://[^\s\"'<>]+", body)
        dsns = [value for value in matches if urlsplit(value).hostname == "127.0.0.1" and
                urlsplit(value).port == int(env["SMOKE_PORT"]) and urlsplit(value).username]
        assert dsns, "Project page did not contain a local DSN"
        result = subprocess.run([fixture], env={**os.environ, "SENTRY_DSN": dsns[0]}, capture_output=True, text=True, timeout=30)
        assert result.returncode == 0, "SDK fixture failed: " + result.stderr
        event_id = result.stdout.strip()
        assert re.fullmatch(r"[0-9a-f]{32}", event_id), "Fixture did not return an SDK event ID"
        ids.append(event_id)
    assert ids[0] != ids[1], "Fixture returned duplicate SDK event IDs"
    state = {"projects": projects, "ids": ids}
    verify(state)
    with open(state_file, "w", encoding="utf-8") as f:
        json.dump(state, f)
elif phase == "verify":
    with open(state_file, encoding="utf-8") as f:
        verify(json.load(f))
else:
    raise SystemExit("Unknown phase")
