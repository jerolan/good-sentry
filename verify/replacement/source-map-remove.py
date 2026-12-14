"""Remove two auxiliary fixture files, preserving the script used by the browser."""
import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import Browser

folder, origin, version = sys.argv[1:]
assert version in ("large-reference", "large-candidate")
work = Path(folder)
state = json.loads((work / "sdk.json").read_text())
dsn = urlsplit(state["dsn"])
assert dsn.hostname == "127.0.0.1" and origin == f"http://127.0.0.1:{dsn.port}"
client = Browser(origin)
proof = work / "candidate-artifact.json"
rows = json.loads(proof.read_text())
assert len(rows) == 7 and rows[0]["name"] == "app.min.js"
org = state["org"]
project = f"/api/0/projects/{org}/synthetic-backend/releases/{version}/files/"
organization = f"/api/0/organizations/{org}/releases/{version}/files/"
headers = {"Authorization": "Bearer " + state["token"]}
reader = {"Authorization": "Bearer " + state["reader"]}
for route in (project, organization):
    item = rows[1]
    assert item["name"].startswith(("asset-", "companion-"))
    detail = route + item["id"] + "/"
    client.request(detail, 403, method="DELETE")
    client.request(detail, 403, method="DELETE", headers=reader)
    client.request(detail.replace(version, "no-such-release"), 404, method="DELETE", headers=headers)
    if route == project:
        client.request(detail.replace("/synthetic-backend/", "/control/"), 404, method="DELETE", headers=headers)
    assert sorted(client.document(project, headers=headers), key=lambda r: r["name"]) == rows
    client.request(detail, 204, method="DELETE", headers=headers)
    client.request(detail, 404, method="DELETE", headers=headers)
    client.request(project + item["id"] + "/", 404, headers=headers)
    rows.remove(item)
    for path in (project, organization):
        assert sorted(client.document(path, headers=headers), key=lambda r: r["name"]) == rows
    print("Removed release artifact", version, item["name"], "remaining", len(rows), flush=True)
proof.write_text(json.dumps(rows))
