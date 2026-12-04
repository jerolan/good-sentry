"""Verify a same-project bulk merge and grouping through the original SDK DSN."""
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPError, ProxyHandler, Request, build_opener

phase, origin, workspace, *options = sys.argv[1:]
assert options in ([], ["--ui"])
use_browser = bool(options)
assert phase in ("reference", "candidate", "return")
work = Path(workspace)
state = json.loads((work / "sdk.json").read_text())
dsn = urlsplit(state["dsn"])
base = urlsplit(origin)
assert base.scheme == dsn.scheme == "http"
assert base.hostname == dsn.hostname == "127.0.0.1" and base.port == dsn.port
project = f"/api/0/projects/{state['org']}/synthetic-backend"
organization = f"/api/0/organizations/{state['org']}"
opener = build_opener(ProxyHandler({}))
proof = work / ("merge-ui-proof.json" if use_browser else "merge-proof.json")
destination_note = "Keep the destination investigation note"
source_note = "Keep the source investigation note"


def request(path, payload=None, expected=200, method=None):
    headers = {"Authorization": f"Bearer {state['token']}"}
    data = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(payload).encode()
    query = Request(origin + path, data=data, headers=headers, method=method or ("PUT" if data else "GET"))
    try:
        response = opener.open(query, timeout=6)
    except HTTPError as error:
        response = error
    with response:
        assert response.code == expected, (path, response.code, expected)
        return json.load(response)


def capture(marker):
    event_id = subprocess.check_output(
        [work / "sdk"], text=True, timeout=15, env={
            **os.environ,
            "SENTRY_DSN": state["dsn"],
            "GOODSENTRY_FIXTURE_TEXT_PROBE": marker,
        },
    ).strip()
    for attempt in range(40):
        try:
            event = request(project + f"/events/{event_id}/")
            assert event["eventID"] == event_id
            assert marker in event["title"]
            return {"event": event_id, "issue": str(event["groupID"]), "marker": marker, "serverID": event["id"]}
        except AssertionError as error:
            if not error.args or error.args[0] != (project + f"/events/{event_id}/", 404, 200) or attempt == 39:
                raise
            time.sleep(0.2)


def selected_issues(source, target):
    return project + "/issues/?" + urlencode([("id", source), ("id", target)])


def hashes(issue):
    return sorted(row["id"] for row in request(organization + f"/issues/{issue}/hashes/"))


def comments(issue):
    return organization + f"/issues/{issue}/comments/"


def note(issue, text):
    result = request(comments(issue), {"data": {"text": text}}, expected=201, method="POST")
    assert result["data"]["text"] == text
    return result["id"]


def inspect(item):
    source, target = item["source"], item["target"]
    survivor, = request(selected_issues(source, target))
    for key in ("id", "title", "firstSeen", "status"):
        assert survivor[key] == item["survivor"][key], (key, survivor[key])
    assert int(survivor["count"]) == len(item["events"])
    assert hashes(target) == item["hashes"]
    if use_browser and phase != "candidate":
        assert [(entry["id"], entry["data"]["text"]) for entry in request(comments(target))] == [
            (item["destination_note_id"], destination_note)
        ]
        assert request(comments(source)) == []
    for prior in item["events"]:
        event = request(project + f"/events/{prior['event']}/")
        assert str(event["groupID"]) == target and event["id"] == prior["serverID"]
        assert prior["marker"] in event["title"]


if phase == "reference":
    work_items = {}
    for side in ("reference", "candidate"):
        events = [capture(f"merge {'browser route' if use_browser else 'replay'} {side} {word}") for word in ("orchid", "dahlia", "orchid")]
        source, target, repeat = [event["issue"] for event in events]
        assert source == repeat and int(target) > int(source)
        issues = request(selected_issues(source, target))
        assert len(issues) == 2
        by_id = {issue["id"]: issue for issue in issues}
        assert int(by_id[source]["count"]) == 2 and int(by_id[target]["count"]) == 1
        work_items[side] = {
            "source": source, "target": target, "events": events,
            "survivor": {key: by_id[target][key] for key in ("id", "title", "firstSeen", "status")},
            "hashes": sorted(hashes(source) + hashes(target)),
        }
        if use_browser:
            work_items[side]["source_note_id"] = note(source, source_note)
            work_items[side]["destination_note_id"] = note(target, destination_note)
else:
    work_items = json.loads(proof.read_text())


def merge(item):
    # Select the newer issue first to show that request order does not choose the survivor.
    path = selected_issues(item["target"], item["source"])
    expected = {"status": None, "status_details": None, "merge": 1, "assigned_to": None}
    if use_browser:
        subprocess.run(
            ["node", Path(__file__).with_name("project-issue-merge-browser.mjs"), phase, origin, work,
             item["source"], item["target"]],
            check=True, timeout=60,
        )
        inspect(item)
    else:
        assert request(path, {"merge": True}) == expected
        inspect(item)
        assert request(path, {"merge": True}) == expected
        inspect(item)
    recurrence = capture(item["events"][0]["marker"])
    assert recurrence["issue"] == item["target"]
    item["events"].append(recurrence)
    inspect(item)


if phase == "return":
    item = work_items["candidate"]
    inspect(item)
    recurrence = capture(item["events"][0]["marker"])
    assert recurrence["issue"] == item["target"]
    item["events"].append(recurrence)
    inspect(item)
else:
    item = work_items[phase]
    merge(item)
proof.write_text(json.dumps(work_items))
print(json.dumps({"phase": phase, "source": item["source"], "target": item["target"],
                  "event_ids": [event["event"] for event in item["events"]], "hashes": item["hashes"],
                  "destination_note_id": item.get("destination_note_id")},
                 sort_keys=True))
