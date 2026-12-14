"""Upload the ordinary Debug-ID fixture twice and verify a stable release artifact."""
from argparse import ArgumentParser
import json
import os
from pathlib import Path
import subprocess
import time
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener

parser = ArgumentParser(description=__doc__)
parser.add_argument("phase", choices=("upload", "readback"))
parser.add_argument("work", type=Path)
parser.add_argument("origin")
parser.add_argument("cli")
parser.add_argument("--release", default="source-map-candidate-upload")
parser.add_argument("--asset", action="append", default=[])
args = parser.parse_args()
state = json.loads((args.work / "sdk.json").read_text())
dsn = urlsplit(state["dsn"])
origin = urlsplit(args.origin)
assert dsn.scheme == origin.scheme == "http"
assert dsn.hostname == origin.hostname == "127.0.0.1" and dsn.port == origin.port
project, version = "synthetic-backend", args.release
path = f"/api/0/projects/{state['org']}/{project}/releases/{version}/files/"
headers = {"Authorization": f"Bearer {state['token']}"}
opener = build_opener(ProxyHandler({}))
cli_env = {
    **os.environ,
    "SENTRY_URL": args.origin,
    "SENTRY_ORG": state["org"],
    "SENTRY_PROJECT": project,
    "SENTRY_AUTH_TOKEN": state["token"],
    "SENTRY_DISABLE_UPDATE_CHECK": "1",
}


def catalog(path):
    with opener.open(Request(args.origin + path, headers=headers), timeout=5) as response:
        return json.load(response)


assert subprocess.check_output([args.cli, "--version"], text=True).strip() == "sentry-cli 2.58.2"
proof = args.work / "candidate-artifact.json"
expected_names = sorted(["app.min.js", *args.asset])

def artifacts():
    for _ in range(30):
        rows = sorted(catalog(path), key=lambda row: row["name"])
        if len(rows) >= len(expected_names):
            break
        time.sleep(1)
    names = [row["name"] for row in rows]
    assert names == expected_names, names
    for row in rows:
        name = row["name"]
        assert row["headers"]["sourcemap"] == name + ".map"
        debug_map = json.loads((args.work / "browser/dist" / (name + ".map")).read_text())
        assert row["headers"]["debug-id"] == debug_map["debug_id"]
    return rows

if args.phase == "upload":
    assert catalog(path) == [], "candidate fixture already uploaded"
    for attempt in range(2):
        result = subprocess.check_output(
            [args.cli, "sourcemaps", "upload", "--release", version, args.work / "browser/dist"],
            text=True,
            env=cli_env,
            timeout=30,
        )
        assert "Upload type: artifact bundle" in result, result
        rows = artifacts()
        if attempt == 0:
            proof.write_text(json.dumps(rows))
        else:
            assert rows == json.loads(proof.read_text()), "retry changed the artifacts"
else:
    rows = artifacts()
    assert rows == json.loads(proof.read_text())

assert catalog(path.replace("/synthetic-backend/", "/control/")) == []
try:
    opener.open(Request(args.origin + path), timeout=5)
except HTTPError as error:
    assert error.code == 401
else:
    raise AssertionError("anonymous request unexpectedly read the catalog")
listing = subprocess.check_output(
    [args.cli, "releases", "files", version, "list"], text=True, env=cli_env, timeout=15,
)
for name in expected_names:
    assert name in listing and name + ".map" in listing
print(json.dumps({"phase": args.phase, "artifacts": rows}, sort_keys=True))
