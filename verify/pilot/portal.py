"""Provision and inspect only the two synthetic pilot projects on local GoodSentry."""

import base64
import html
import json
import re
import sys
import time
from html.parser import HTMLParser
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, request, fp, code, msg, headers, url):
        return None


class ProjectPage(HTMLParser):
    def __init__(self, body):
        super().__init__()
        self.links = []
        self.dsn = ""
        self.webhook = None
        self.in_dsn = False
        self.in_frames = False
        self.in_frame_function = False
        self.frame_functions = []
        self.feed(body)

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "a" and "href" in attrs:
            self.links.append(attrs["href"])
        if tag == "code" and attrs.get("class") == "dsn":
            self.in_dsn = True
        if tag == "ol" and attrs.get("class") == "frames":
            self.in_frames = True
        if tag == "strong" and self.in_frames:
            self.in_frame_function = True
        if tag == "input" and attrs.get("id") == "webhook-url":
            self.webhook = attrs.get("value")

    def handle_endtag(self, tag):
        if tag == "code":
            self.in_dsn = False
        if tag == "strong":
            self.in_frame_function = False
        if tag == "ol":
            self.in_frames = False

    def handle_data(self, data):
        if self.in_dsn:
            self.dsn += data.strip()
        if self.in_frame_function:
            self.frame_functions.append(data.strip())


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def link_paths(body, pattern):
    return sorted({path for path in ProjectPage(body).links if re.fullmatch(pattern, path)})


class Portal:
    def __init__(self, run):
        self.run = run
        env = dict(line.split("=", 1) for line in (run / "compose.env").read_text().splitlines())
        self.port = int(env["SMOKE_PORT"])
        self.base = f"http://127.0.0.1:{self.port}"
        self.authorization = "Basic " + base64.b64encode(
            ("smoke:" + env["SMOKE_PASSWORD"]).encode()
        ).decode()
        self.opener = build_opener(ProxyHandler({}), NoRedirect())

    def request(self, path, data=None):
        require(path.startswith("/") and not path.startswith("//"), "Invalid portal path")
        request = Request(self.base + path, data=data, headers={"Authorization": self.authorization})
        try:
            with self.opener.open(request, timeout=4) as response:
                return response.status, response.headers, response.read().decode()
        except HTTPError as error:
            return error.code, error.headers, error.read().decode()

    def get(self, path, expected=200):
        status, _, body = self.request(path)
        require(status == expected, f"GET {path}: expected {expected}, got {status}")
        return body

    def wait_for_health(self):
        for _ in range(60):
            try:
                if self.request("/healthz")[0] == 204:
                    return
            except (URLError, TimeoutError, ConnectionError):
                pass
            time.sleep(1)
        raise SystemExit("GoodSentry did not become ready")

    def setup(self):
        self.wait_for_health()
        projects = {}
        keys = set()
        for alias, name in (("dietapp", "DietApp"), ("guia", "Guía Redactado")):
            status, headers, _ = self.request("/projects", urlencode({"name": name}).encode())
            project = headers.get("Location", "")
            require(status == 303 and re.fullmatch(r"/projects/[1-9][0-9]*", project),
                    f"Could not create project {name}")
            page = ProjectPage(self.get(project))
            require(page.webhook == "", f"Webhook must be disabled for {name}")
            dsn = urlsplit(page.dsn)
            require(dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and
                    dsn.port == self.port and dsn.path == "/" + project.rsplit("/", 1)[1] and
                    dsn.username and not dsn.password and not dsn.query and not dsn.fragment,
                    f"Unexpected DSN destination for {name}")
            require(dsn.username not in keys, "Projects returned a shared DSN key")
            keys.add(dsn.username)
            with (self.run / f"{alias}.dsn").open("x", encoding="utf-8") as private:
                private.write(page.dsn + "\n")
            projects[alias] = project
            print(f"{name}: {project}, webhook disabled")
        with (self.run / "projects.json").open("x", encoding="utf-8") as state:
            json.dump(projects, state)
        print("The two local DSN files are ready in RUN_DIR.")

    def occurrences(self, project):
        issue_pattern = re.escape(project) + r"/issues/[1-9][0-9]*"
        project_body = self.get(project)
        require(ProjectPage(project_body).webhook == "", "A pilot webhook is configured")
        issues = link_paths(project_body, issue_pattern)
        pages = {}
        listings = [project_body]
        for issue in issues:
            issue_body = self.get(issue)
            listings.append(issue_body)
            for event in link_paths(issue_body, re.escape(issue) + r"/events/[0-9a-f]{32}"):
                pages[event] = self.get(event)
        return pages, html.unescape("\n".join(listings))

    def verify(self, expectations):
        projects = json.loads((self.run / "projects.json").read_text())
        markers = {alias: pair[0] for alias, pair in expectations.items()}
        require(len(set(markers.values())) == 2 and all(markers.values()), "Use two distinct markers")
        found = {}
        browsed = {alias: self.occurrences(project) for alias, project in projects.items()}
        for alias, (marker, frame) in expectations.items():
            own, _ = browsed[alias]
            foreign_alias = next(other for other in projects if other != alias)
            foreign, foreign_listings = browsed[foreign_alias]
            matches = {path: body for path, body in own.items() if marker in html.unescape(body)}
            require(len(matches) == 1, f"Expected exactly one occurrence for {alias}, found {len(matches)}")
            path, body = next(iter(matches.items()))
            require(frame and frame in ProjectPage(body).frame_functions,
                    f"Expected application stack frame for {alias}")
            event_id = path.rsplit("/", 1)[1]
            require(marker not in foreign_listings and
                    all(marker not in html.unescape(page) for page in foreign.values()) and
                    all(not other_path.endswith("/" + event_id) for other_path in foreign),
                    f"Occurrence leaked into {foreign_alias}")
            cross_path = projects[foreign_alias] + path.removeprefix(projects[alias])
            self.get(cross_path, 404)
            found[alias] = path
            print(f"{alias}: {path} — {marker} — frame {frame}; other project absent and cross-read 404")
        require(len(set(path.rsplit("/", 1)[1] for path in found.values())) == 2,
                "The backends must return different event IDs")


def main():
    mode, directory, *args = sys.argv[1:]
    portal = Portal(Path(directory))
    if mode == "setup" and not args:
        portal.setup()
    elif mode == "verify" and len(args) == 4:
        portal.verify({"dietapp": tuple(args[:2]), "guia": tuple(args[2:])})
    else:
        raise SystemExit("Invalid pilot verification command")


if __name__ == "__main__":
    main()
