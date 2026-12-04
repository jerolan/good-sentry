"""Compare two ordinary CLI-uploaded artifacts through the scoped release catalog."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener

phase, origin, cli, state_file, evidence_dir = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
assert urlsplit(origin).scheme == "http" and urlsplit(origin).hostname == "127.0.0.1"
fixture = json.loads(Path(state_file).read_text())
evidence = Path(evidence_dir)
organization, project, version = fixture["org"], "synthetic-backend", "source-map-bundle"
assert urlsplit(fixture["dsn"]).hostname == "127.0.0.1"
assert urlsplit(fixture["dsn"]).port == urlsplit(origin).port
org_path = f"/api/0/organizations/{organization}/releases/{version}/files/"
project_path = f"/api/0/projects/{organization}/{project}/releases/{version}/files/"
opener = build_opener(ProxyHandler({}))


def get(path, *, token=fixture["token"], status=200):
    url = origin + path if path.startswith("/") else path
    assert urlsplit(url).netloc == urlsplit(origin).netloc, "unexpected fixture page URL"
    request = Request(url, headers={"Authorization": f"Bearer {token}"} if token else {})
    try:
        response = opener.open(request, timeout=5)
    except HTTPError as error:
        response = error
    with response:
        assert response.code == status, (path, response.code, status)
        return json.load(response), response.headers


def link(headers, relation):
    target = re.search(rf'<([^>]+)>; rel="{relation}"; results="true"', headers["Link"])
    assert target, headers["Link"]
    return target[1]


artifacts, headers = get(org_path)
assert headers["X-Hits"] == "2" and headers["X-Max-Hits"] == "1000"
assert [item["name"] for item in artifacts] == ["extra.min.js", "app.min.js"]
for item in artifacts:
    assert set(item) == {"id", "name", "sha1", "size", "headers", "dateCreated"}
    assert item["id"].isdecimal() and re.fullmatch(r"[0-9a-f]{40}", item["sha1"])
    assert item["headers"]["sourcemap"] == item["name"] + ".map"
    assert re.fullmatch(r"[0-9a-f-]{36}", item["headers"]["debug-id"])
assert get(project_path)[0] == artifacts
assert get(project_path.replace("/synthetic-backend/", "/control/"))[0] == []
assert get(org_path.replace("/source-map-bundle/", "/source-map-missing/"))[0] == []
get(org_path, token=None, status=401)
first, headers = get(org_path + "?limit=1")
next_page = link(headers, "next")
second, headers = get(next_page)
previous_page = link(headers, "previous")
previous, _ = get(previous_page)
assert first == previous == artifacts[:1] and second == artifacts[1:]
result = subprocess.run(
    [cli, "releases", "files", version, "list"],
    env={
        **os.environ,
        "SENTRY_URL": origin,
        "SENTRY_ORG": organization,
        "SENTRY_PROJECT": project,
        "SENTRY_AUTH_TOKEN": fixture["token"],
        "SENTRY_DISABLE_UPDATE_CHECK": "1",
    },
    text=True,
    stdout=subprocess.PIPE,
    check=True,
)
for item in artifacts:
    assert item["name"] in result.stdout and item["headers"]["sourcemap"] in result.stdout
if phase != "reference":
    other = "reference" if phase == "candidate" else "candidate"
    other_next, other_previous = json.loads((evidence / f"{other}-artifact-links.json").read_text())
    assert get(other_next)[0] == second and get(other_previous)[0] == previous
(evidence / f"{phase}-artifact-links.json").write_text(json.dumps([next_page, previous_page]))
if phase == "reference":
    (evidence / "reference-artifacts.json").write_text(json.dumps(artifacts))
else:
    assert artifacts == json.loads((evidence / "reference-artifacts.json").read_text())
print(json.dumps({"phase": phase, "artifacts": artifacts, "missing": 200, "control": 200, "anonymous": 401}))
