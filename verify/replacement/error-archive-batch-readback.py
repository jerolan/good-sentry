"""Read every occurrence in the local batch through pinned GlitchTip."""

import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import Browser

origin, directory = sys.argv[1:]
work = Path(directory)
state = json.loads((work / "sdk.json").read_text())
batch = json.loads((work / "batch-proof.json").read_text())
dsn = urlsplit(state["dsn"])
assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1"
assert origin == f"http://127.0.0.1:{dsn.port}"
assert len(batch) >= 2
issue = batch[0]["issue"]
assert all(row["issue"] == issue for row in batch)
headers = {"Authorization": "Bearer " + state["token"]}
browser = Browser(origin)
base = f"/api/0/organizations/{state['org']}/issues/{issue}/events/"
newest = max(batch, key=lambda row: row["serverEvent"])

for event in batch:
    document = browser.document(base + event["serverEvent"] + "/", headers=headers)
    assert str(document["groupID"]) == issue
    assert document["id"].replace("-", "") == event["serverEvent"]
    assert document["eventID"] == event["sdkEvent"]
    assert "goodsentry reference: synthetic backend exception" in json.dumps(document["entries"])
    assert "captureSyntheticException" in json.dumps(document["entries"])

latest = browser.document(base + "latest/", headers=headers)
assert latest["eventID"] == newest["sdkEvent"]
assert latest["id"].replace("-", "") == newest["serverEvent"]
print(json.dumps({"readbackSDKIDs": [event["sdkEvent"] for event in batch],
                  "latestSDKID": newest["sdkEvent"], "latestServerID": newest["serverEvent"]}))
