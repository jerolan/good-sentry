import json
from datetime import datetime
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit
from uuid import UUID

assert len(sys.argv) == 4, "Usage: heartbeat-detail.py PHASE URL PRIVATE_STATE_PATH"
phase, base, saved = sys.argv[1:]
assert phase in {"seed", "baseline", "candidate", "return"}
public = urlsplit(base)
assert public.scheme == "http" and public.hostname in {"localhost", "127.0.0.1"} and public.port
from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

state_path = Path(saved)
state = {} if phase == "seed" else json.loads(state_path.read_text())
public_actor = Browser(base)


def authorization(actor, scope):
    response = actor.document("/api/0/api-tokens/", 201, method="POST",
                              payload={"scopes": [scope], "label": "Heartbeat detail fixture " + scope})
    return {"Authorization": "Bearer " + response["token"]}


def session(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def report(monitor, org):
    endpoint = urlsplit(monitor["heartbeatEndpoint"])
    assert (endpoint.scheme, endpoint.hostname, endpoint.port) == (public.scheme, public.hostname, public.port)
    assert UUID(monitor["endpointID"]).version == 4
    assert endpoint.path.endswith("/heartbeat_check/" + monitor["endpointID"] + "/") and not endpoint.query
    assert f"/organizations/{org['slug']}/" in endpoint.path
    try:
        reply = public_actor.document(endpoint.path, 200, method="POST", payload={})
    except AssertionError:
        raise AssertionError("The disposable heartbeat endpoint rejected an ordinary check-in.") from None
    if "start_check" in reply:
        reply = {"startCheck": reply["start_check"], "isUp": reply["is_up"], "reason": reply["reason"]}
    assert reply == {"startCheck": reply["startCheck"], "isUp": True, "reason": None}
    datetime.fromisoformat(reply["startCheck"])
    return reply


def detail(org, monitor, *, alias=False, actor=public_actor, headers=None):
    identifier = org["id"] if alias else org["slug"]
    route = f"/api/0/organizations/{identifier}/monitors/{monitor['id']}/"
    return actor.document(route, headers=headers)


def check_document(actual, original, checks):
    assert actual["id"] == original["id"] and actual["organizationID"] == original["organizationID"]
    assert actual["monitorType"] == "Heartbeat"
    assert actual["projectID"] == original["projectID"] and actual["projectName"] == original["projectName"]
    for key in ("created", "interval", "confirmationThreshold", "name", "timeout", "url",
                "expectedStatus", "expectedBody", "environmentID", "envName", "endpointID", "heartbeatEndpoint"):
        assert actual[key] == original[key], key
    actual_checks = actual["checks"]
    assert len(actual_checks) == len(checks)
    for logged, expected in zip(actual_checks, checks):
        assert logged == {**expected, "responseTime": None}
    assert actual["isUp"] is (True if checks else None)
    if not checks:
        assert actual["lastChange"] is None


def read_scope(candidate):
    org, main, quiet = state["org"], state["main"], state["quiet"]
    credentials = state["scopes"]["org:read"]
    archived = state["history"]
    observed = detail(org, main, headers=credentials)
    assert observed.keys() == archived.keys(), "Heartbeat document fields differ"
    for key, value in archived.items():
        assert observed[key] == value, f"Heartbeat document differs in {key}"
    assert detail(org, main, alias=True, headers=credentials) == archived
    assert detail(org, main, actor=session(state["owner"], candidate)) == archived
    check_document(detail(org, quiet, headers=credentials), quiet, [])
    detail_path = f"/api/0/organizations/{org['slug']}/monitors/{main['id']}/"
    assert public_actor.document(detail_path, 401) == {"detail": "Unauthorized"}
    for scope in ("project:read", "org:write", "org:admin"):
        assert public_actor.document(detail_path, 403, headers=state["scopes"][scope]) == {
            "detail": "Permission denied. This endpoint requires one of ['org:read']; "
                      "your token grants none of them."
        }, scope
    assert public_actor.document(detail_path, 404, headers=state["outsider"]) == {
        "detail": "Organization not found."
    }
    public_actor.request(f"/api/0/organizations/{org['slug']}/monitors/{main['id'] + 10000}/",
                         404, headers=credentials)
    print(("GoodSentry" if candidate else "Pinned GlitchTip") +
          " returned scoped heartbeat configuration and the same bounded check history.")


if phase == "seed":
    owner, credentials = reference_signup(base, "heartbeat-owner@example.test")
    stranger, _ = reference_signup(base, "heartbeat-outsider@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST",
                         payload={"name": "Heartbeat Detail Fixture"})
    org_root = f"/api/0/organizations/{org['slug']}/"
    team = owner.document(org_root + "teams/", 201, method="POST", payload={"slug": "monitoring"})
    project = owner.document(f"/api/0/teams/{org['slug']}/{team['slug']}/projects/", 201, method="POST",
                             payload={"name": "Fixture Heartbeat Service", "platform": "go"})
    scopes = {scope: authorization(owner, scope) for scope in ("org:read", "org:write", "org:admin",
                                                               "project:read", "project:write")}
    outside = authorization(stranger, "org:read")
    payload = {"monitorType": "Heartbeat", "url": "", "interval": 3600, "expectedStatus": None,
               "expectedBody": "", "timeout": None, "confirmationThreshold": 2}
    route = org_root + "monitors/"
    main = public_actor.document(route, 201, method="POST", headers=scopes["project:write"],
                                 payload={**payload, "project": str(project["id"]), "name": "Monitor heartbeat fixture"})
    quiet = public_actor.document(route, 201, method="POST", headers=scopes["project:write"],
                                  payload={**payload, "name": "Monitor waiting for a heartbeat"})
    assert main["projectID"] == str(project["id"]) and main["projectName"] == project["name"]
    assert quiet["projectID"] is None and quiet["projectName"] is None
    check_document(detail(org, main, headers=scopes["org:read"]), main, [])
    checks = []
    for _ in range(61):
        checks.append(report(main, org))
        time.sleep(0.015)
    assert len({item["startCheck"] for item in checks}) == 61
    history = detail(org, main, headers=scopes["org:read"])
    check_document(history, main, list(reversed(checks[-60:])))
    assert datetime.fromisoformat(history["lastChange"]) == datetime.fromisoformat(checks[0]["startCheck"])
    state = {"org": org, "main": main, "quiet": quiet, "history": history,
             "owner": credentials, "scopes": scopes, "outsider": outside}
    read_scope(False)
    state_path.write_text(json.dumps(state))
elif phase == "baseline":
    route = f"/api/0/organizations/{state['org']['slug']}/monitors/{state['main']['id']}/"
    code, _ = public_actor.request(route, (401, 404, 501), headers=state["scopes"]["org:read"])
    print(f"GoodSentry did not serve authorized heartbeat detail. HTTP {code}.")
    raise SystemExit(3)
elif phase == "candidate":
    read_scope(True)
else:
    read_scope(False)
    ping = report(state["main"], state["org"])
    result = detail(state["org"], state["main"], headers=state["scopes"]["org:read"])
    history = state["history"]
    assert result["heartbeatEndpoint"] == history["heartbeatEndpoint"]
    assert result["lastChange"] == history["lastChange"]
    assert result["checks"] == [{**ping, "responseTime": None}] + history["checks"][:59]
    print("Pinned GlitchTip used the same local heartbeat endpoint and appended a check after the switch.")
