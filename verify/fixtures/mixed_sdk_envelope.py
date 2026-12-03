"""Observe event and log items submitted together through the public SDK interface."""
from datetime import datetime, timezone
import json
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import Request
from uuid import uuid4

import session_check


def _fixture_token(actor, scope):
    token = actor.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": f"Mixed envelope {scope}", "scopes": [scope]})
    return {"Authorization": "Bearer " + token["token"]}


def _seed_projects(base):
    owner, _ = session_check.reference_signup(base, "mixed-envelope-owner@example.test")
    outsider, _ = session_check.reference_signup(base, "mixed-envelope-outsider@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Mixed Envelope Fixture"})
    org_root = f"/api/0/organizations/{org['slug']}/"
    team = owner.document(org_root + "teams/", 201, method="POST", payload={"slug": "inventory"})
    projects = []
    for name in ("Mixed Envelope Main", "Mixed Envelope Control"):
        route = f"/api/0/teams/{org['slug']}/{team['slug']}/projects/"
        project = owner.document(route, 201, method="POST", payload={"name": name, "platform": "python"})
        project["root"] = f"/api/0/projects/{org['slug']}/{project['slug']}/"
        key, = owner.document(project["root"] + "keys/")
        project["key"] = key
        projects.append(project)
    return {"organization": org, "project": projects[0], "separate": projects[1],
            "scopes": {scope: _fixture_token(owner, scope) for scope in ("event:read", "project:read")},
            "outsider": _fixture_token(outsider, "event:read"), "records": []}


def verify_mixed_sdk_envelopes(base, phase, replacement_state):
    if phase == "reference":
        replacement_state["mixed_sdk_envelope"] = _seed_projects(base)
    state = replacement_state["mixed_sdk_envelope"]
    public = urlsplit(base)
    assert public.scheme == "http" and public.hostname in ("localhost", "127.0.0.1") and public.port
    org = state["organization"]
    project = state["project"]
    reader = state["scopes"]["event:read"]
    browser = session_check.Browser(base)
    log_root = f"/api/0/organizations/{org['slug']}/logs/"

    def log_rows(body):
        return browser.document(log_root + "?" + urlencode({"project": project["id"], "query": body}), headers=reader)


    def read_event(event_id, message):
        route = project["root"] + "events/" + event_id + "/"
        for attempt in range(45):
            status, payload = browser.request(route, (200, 404), headers=reader)
            if status == 200:
                break
            if attempt == 44:
                raise AssertionError("The mixed Sentry envelope event did not become visible")
            time.sleep(1)
        row = json.loads(payload)
        assert row["eventID"] == event_id
        exception, = [item["data"] for item in row["entries"] if item["type"] == "exception"]
        value, = exception["values"]
        assert value["type"] == "InventorySyncError" and value["value"] == message
        return row["groupID"]


    def capture(label, *, log_first=False):
        dsn_value = project["key"]["dsn"]["public"]
        dsn = urlsplit(dsn_value)
        assert dsn.hostname in ("localhost", "127.0.0.1") and dsn.port == public.port
        assert dsn.username and dsn.path == f"/{project['id']}"
        event_id = uuid4().hex
        message = f"Inventory synchronization failed, mixed envelope {label}"
        body = f"Mixed Sentry envelope inventory log {label}"
        trace = uuid4()
        service = "mixed-" + label
        timestamp = int(time.time()) - 1 + 0.145
        event = {
            "event_id": event_id,
            "platform": "python",
            "level": "error",
            "timestamp": datetime.fromtimestamp(timestamp, timezone.utc).isoformat(),
            "fingerprint": ["mixed-envelope", label],
            "exception": {"values": [{"type": "InventorySyncError", "value": message,
                                      "stacktrace": {"frames": [{"filename": "inventory.py",
                                                                "function": "sync_inventory", "lineno": 41,
                                                                "in_app": True}]}}]},
        }
        log = {"items": [{"timestamp": timestamp, "level": "warn", "body": body, "trace_id": trace.hex,
                          "attributes": {
                              "sentry.service": {"value": service, "type": "string"},
                              "sentry.environment": {"value": "mixed-local", "type": "string"},
                              "host.name": {"value": "inventory-worker", "type": "string"},
                              "fixture.batch": {"value": 5, "type": "integer"},
                          }}]}
        envelope = json.dumps({"event_id": event_id, "dsn": dsn_value}).encode()
        items = [("event", event), ("log", log)]
        if log_first:
            items.reverse()
        wire = [envelope]
        for kind, item in items:
            payload = json.dumps(item, separators=(",", ":")).encode()
            wire.extend([json.dumps({"type": kind, "length": len(payload), "content_type": "application/json"}).encode(), payload])
        req = Request(base + "/api" + dsn.path + "/envelope/", b"\n".join(wire) + b"\n",
                      headers={"Content-Type": "application/x-sentry-envelope",
                               "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}"})
        with browser.opener.open(req, timeout=6) as reply:
            assert reply.status == 200 and json.load(reply) == {"id": event_id}
        group = read_event(event_id, message)
        for attempt in range(45):
            rows = log_rows(body)
            if rows:
                break
            if attempt == 44:
                raise AssertionError("The valid log item from the mixed Sentry envelope did not become visible")
            time.sleep(1)
        row, = rows
        assert row["body"] == body and row["traceID"] == str(trace) and row["data"]["fixture.batch"] == 5
        assert (row["level"], row["projectId"], row["service"], row["environment"], row["host"]) == (
            "warn", int(project["id"]), service, "mixed-local", "inventory-worker")
        return {"event": event_id, "message": message, "group": group, "log": row}


    def check(stored):
        for record in stored:
            row = record["log"]
            assert read_event(record["event"], record["message"]) == record["group"]
            assert log_rows(row["body"]) == [row]
            assert browser.document(log_root + row["id"] + "/", headers=reader) == row
            query = urlencode({"project": project["id"], "service": row["service"], "level": "warn"})
            stats = browser.document(log_root + "stats/?" + query, headers=reader)
            assert stats["series"] == [{"name": "warn", "data": [1]}]
            interval, = stats["intervals"]
            hour = datetime.fromisoformat(row["timestamp"]).astimezone(timezone.utc).replace(minute=0, second=0, microsecond=0)
            assert datetime.fromisoformat(interval) == hour
        resources = browser.document(log_root + "resources/?resource_type=service", headers=reader)
        assert {row["name"] for row in resources} == {record["log"]["service"] for record in stored}
        for target in (project, state["separate"]):
            key, = browser.document(target["root"] + "keys/", headers=state["scopes"]["project:read"])
            assert key["id"] == target["key"]["id"] and key["dsn"]["public"] == target["key"]["dsn"]["public"]
        other = log_root + "?" + urlencode({"project": state["separate"]["id"]})
        assert browser.document(other, headers=reader) == []
        browser.request(log_root, 404, headers=state["outsider"])


    stored = state["records"]
    if stored:
        check(stored)
    if phase in ("reference", "candidate"):
        stored.extend([capture(f"{phase}-event-first"), capture(f"{phase}-log-first", log_first=True)])
        check(stored)
    if phase == "reference":
        print("Pinned GlitchTip stored both valid item types within mixed Sentry envelopes.")
    elif phase == "candidate":
        print("GoodSentry acknowledged mixed envelopes and exposed both the event and log records.")
    else:
        print("Returning GlitchTip read original and candidate mixed envelope events, logs and aggregates.")
