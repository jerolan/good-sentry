import json
import os
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urlsplit

from session_check import Browser, observe_reference_event, reference_signup


phase, base, scratch, sdk_binary = sys.argv[1:]
work = Path(scratch)
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_file = work / "state.json"
browser = Browser(base)


def capture(dsn):
    return subprocess.check_output([sdk_binary], text=True, timeout=25,
                                   env={**os.environ, "SENTRY_DSN": dsn}).strip()


if phase == "prepare":
    owner, _ = reference_signup(base, "issue-json-archive@example.com")
    organization = owner.document("/api/0/organizations/", 201, method="POST",
                                  payload={"name": "Archived JSON Fixture"})
    org = organization["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST",
                   payload={"slug": "triage"})
    project = owner.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST",
                             payload={"name": "Synthetic Backend", "slug": "synthetic-backend", "platform": "go"})
    token = owner.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Archived fixture reader", "scopes": ["event:read"]})["token"]
    dsn = owner.document(f"/api/0/projects/{org}/synthetic-backend/keys/")[0]["dsn"]["public"]
    assert urlsplit(dsn).hostname == origin.hostname and urlsplit(dsn).port == origin.port
    older_event = capture(dsn)
    observe_reference_event(owner, {"event_id": older_event, "org": org, "project": project})
    sdk_event = capture(dsn)
    observe_reference_event(owner, {"event_id": sdk_event, "org": org, "project": project})
    state_file.write_text(json.dumps({"org": org, "org_id": str(organization["id"]), "project": int(project["id"]), "token": token,
                                      "dsn": dsn, "sdk_event": sdk_event}))
    print(sdk_event, older_event)
    sys.exit()

state = json.loads(state_file.read_text())
proof = json.loads((work / "proof.json").read_text())
headers = {"Authorization": "Bearer " + state["token"]}
route = f"/api/0/organizations/{state['org']}/issues/{proof['issue']}/events/"


def export(identifier, expected=200):
    return browser.document(route + identifier + "/json/", expected, headers=headers)


def fields(document, sdk_event, *, archived=False):
    assert document["event_id"] == sdk_event
    assert document["project"] == state["project"]
    assert document["type"] == "error" and document["level"] == "error"
    assert document["hashes"]
    if archived:
        assert document["sdk"]["name"] == "sentry.go"
    assert "synthetic backend exception" in json.dumps(document["exception"])
    assert "captureSyntheticException" in json.dumps(document["exception"])


def latest_detail():
    scoped = browser.document(route + "latest/", headers=headers)
    direct = browser.document(f"/api/0/issues/{proof['issue']}/events/latest/", headers=headers)
    assert scoped == direct
    return scoped


def archived_detail():
    identifier = proof["serverEvent"]
    scoped = browser.document(route + identifier + "/", headers=headers)
    bare = browser.document(f"/api/0/issues/{proof['issue']}/events/{identifier}/", headers=headers)
    assert scoped == bare
    for organization in (state["org"], state["org_id"]):
        project = browser.document(f"/api/0/projects/{organization}/synthetic-backend/events/{identifier}/",
                                   headers=headers)
        assert project == scoped
    print(f"{phase} read the same archived project detail by slug and organization ID.")
    assert scoped["id"] == identifier and scoped["eventID"] == proof["sdkEvent"]
    assert scoped["projectID"] == state["project"] and str(scoped["groupID"]) == proof["issue"]
    assert scoped["type"] == "error" and scoped["sdk"]["name"] == "sentry.go"
    assert scoped["previousEventID"] is None and scoped["nextEventID"] is None
    assert "synthetic backend exception" in json.dumps(scoped["entries"])
    assert "captureSyntheticException" in json.dumps(scoped["entries"])
    if phase != "return":
        older = browser.document(route + proof["olderServerEvent"] + "/", headers=headers)
        assert older["eventID"] == proof["olderSDKEvent"]
        assert latest_detail() == scoped
        print(f"{phase} selected the newer archived event on both latest routes.")
    snapshot = work / "archived-detail.json"
    if phase == "reference":
        snapshot.write_text(json.dumps(scoped))
        print("Pinned GlitchTip returned the archived detail on both issue routes by server UUIDv7.")
    else:
        assert scoped == json.loads(snapshot.read_text())
        print(f"{phase} read identical archived detail on both issue routes.")


def check_hot_contexts(raw):
    sdk_event = raw["event_id"]
    issue_detail = browser.document(route + sdk_event + "/", headers=headers)
    project_detail = browser.document(
        f"/api/0/projects/{state['org']}/synthetic-backend/events/{sdk_event}/", headers=headers,
    )
    expected = issue_detail["contexts"]
    assert issue_detail["eventID"] == project_detail["eventID"] == sdk_event
    assert latest_detail() == issue_detail
    print(f"{phase} selected the active event on both latest routes.")
    assert expected == project_detail["contexts"]
    for name in ("device", "os", "runtime", "trace"):
        assert expected[name]["type"] == name
    assert expected["trace"]["trace_id"] == raw["contexts"]["trace"]["trace_id"]
    assert expected["trace"]["span_id"] == raw["contexts"]["trace"]["span_id"]
    for name, field in (("device", "num_cpu"), ("runtime", "go_maxprocs")):
        assert field in raw["contexts"][name] and field not in expected[name]
    snapshot = work / "hot-contexts.json"
    if phase == "candidate":
        snapshot.write_text(json.dumps(expected))
        print("GoodSentry normalized the Go SDK detail contexts and kept the raw event.")
    else:
        assert expected == json.loads(snapshot.read_text())
        print("Returning GlitchTip exposed the same Go SDK detail contexts and raw event.")


if phase == "baseline":
    export(proof["serverEvent"], 404)
    print("Exact GoodSentry baseline returned 404 for the archived JSON.")
    sys.exit()
document = export(proof["serverEvent"])
fields(document, proof["sdkEvent"], archived=True)
export(proof["sdkEvent"], 404)
archived_detail()
if phase == "reference":
    (work / "archived.json").write_text(json.dumps(document))
    print("Pinned GlitchTip exported archived event JSON by server UUIDv7.")
    print(f"Fixture archived server UUID {proof['serverEvent']} and SDK ID {proof['sdkEvent']}.")
else:
    assert document == json.loads((work / "archived.json").read_text())
    if phase == "candidate":
        event = capture(state["dsn"])
        state["new_event"] = event
        state_file.write_text(json.dumps(state))
    for attempt in range(15):
        status, body = browser.request(route + state["new_event"] + "/json/", (200, 404), headers=headers)
        if status == 200:
            newest = json.loads(body)
            fields(newest, state["new_event"])
            check_hot_contexts(newest)
            if phase == "candidate":
                (work / "new.json").write_text(json.dumps(newest))
            else:
                assert newest == json.loads((work / "new.json").read_text())
                print(f"Returning GlitchTip read new SDK event {state['new_event']}.")
            break
        time.sleep(0.5)
    else:
        raise AssertionError("The new SDK event did not appear with its original DSN.")
    print(f"{phase} preserved archived JSON and read the new occurrence.")
