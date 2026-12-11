import base64
import json
from pathlib import Path
import re
import sys
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup


phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(scratch) / "catalog.json"
browser = Browser(base)


def project(actor, org, name):
    return actor.document(f"/api/0/teams/{org}/triage/projects/", 201, method="POST",
                          payload={"name": name, "slug": name, "platform": "go"})


def organization(actor, name):
    doc = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    actor.document(f"/api/0/organizations/{doc['slug']}/teams/", 201, method="POST",
                   payload={"slug": "triage"})
    return doc


def token(actor, scope):
    reply = actor.document("/api/0/api-tokens/", 201, method="POST",
                           payload={"label": "Disposable alert catalog", "scopes": [scope]})
    return {"Authorization": "Bearer " + reply["token"]}


def route(org, project="shared-alert-project"):
    return f"/api/0/projects/{org}/{project}/alerts/"


def rule(actor, org, project_slug, name, **kwargs):
    return actor.document(route(org, project_slug), 201, method="POST", payload={"name": name, **kwargs})


def page(path, headers):
    request = Request(base + path, headers=headers)
    with browser.opener.open(request, timeout=5) as response:
        assert response.status == 200
        items = json.load(response)
        hits = response.headers.get("X-Hits")
        assert response.headers.get("X-Max-Hits") == "1000"
        links = {}
        for target, relation, results in re.findall(r'<([^>]+)>; rel="(previous|next)"; results="(true|false)"',
                                                    response.headers["Link"]):
            public = urlsplit(target)
            assert (public.scheme, public.hostname, public.port) == (origin.scheme, origin.hostname, origin.port)
            cursor = parse_qs(public.query).get("cursor", [""])[0]
            links[relation] = {"path": public.path + "?" + public.query,
                               "results": results == "true", "cursor": cursor}
        assert set(links) == {"previous", "next"}
        return {"items": items, "hits": hits, "links": links}


if phase == "reference":
    owner, login = reference_signup(base, "alert-catalog-owner@example.com")
    outsider, _ = reference_signup(base, "alert-catalog-outsider@example.com")
    org = organization(owner, "Alert Catalog")
    outside_org = organization(outsider, "Independent Alert Catalog")
    for actor, group, name in ((owner, org, "shared-alert-project"), (owner, org, "other-project"),
                               (outsider, outside_org, "shared-alert-project")):
        project(actor, group["slug"], name)
    first = rule(owner, org["slug"], "shared-alert-project", "Automatic alerts",
                 timespanMinutes=5, quantity=2, uptime=False, environments=["staging", "production"],
                 alertRecipients=[{"recipientType":"email", "tagsToAdd":["environment"]}])
    second = rule(owner, org["slug"], "shared-alert-project", "Monitor availability",
                  timespanMinutes=None, quantity=None, uptime=True, environments=[], alertRecipients=[])
    rule(owner, org["slug"], "other-project", "Other project", uptime=False)
    rule(outsider, outside_org["slug"], "shared-alert-project", "Independent rule", uptime=False)
    state = {"org": org, "outside_org": outside_org, "rules": [first, second], "login": login,
             "reader": token(owner,"project:read"), "wrong": token(owner,"event:read"),
             "outside": token(outsider,"project:read")}
else:
    state = json.loads(state_path.read_text())

collection = route(state["org"]["slug"])
if phase == "baseline":
    project_path = f"/api/0/projects/{state['org']['slug']}/shared-alert-project/"
    assert browser.document(project_path, headers=state["reader"])["slug"] == "shared-alert-project"
    status, _ = browser.request(collection, (401, 404), headers=state["reader"])
    print(f"Exact baseline catalog request returned HTTP {status} with a valid read token.")
    print("Exact baseline has no project alert rule catalog.")
    sys.exit()

expected = state["rules"]
observed = browser.document(collection, headers=state["reader"])
assert sorted(observed, key=lambda item: item["id"]) == sorted(expected, key=lambda item: item["id"])
assert browser.document(route(state["org"]["id"]), headers=state["reader"]) == observed
browser.request(collection, 403, headers=state["wrong"])
assert browser.document(collection, headers=state["outside"]) == []
assert browser.document(route(state["outside_org"]["slug"]), headers=state["reader"]) == []
assert browser.document(route(state["org"]["slug"], "absent-project"), headers=state["reader"]) == []
assert browser.document(route("absent-organization"), headers=state["reader"]) == []
signed_in = Browser(base)
if phase == "candidate":
    signed_in.request("/login", method="POST", form={"identity": state["login"]["email"],
                                                     "password": state["login"]["password"]})
else:
    signed_in.request(SESSION_API, 401)
    signed_in.request(ACCOUNT_API + "/login", method="POST", payload=state["login"])
assert signed_in.document(collection) == observed

if phase == "reference":
    first = page(collection + "?limit=1", state["reader"])
    second = page(first["links"]["next"]["path"], state["reader"])
    previous = page(second["links"]["previous"]["path"], state["reader"])
    assert first["items"] + second["items"] == observed and previous["items"] == first["items"]
    print(f"Observed alert rule catalog pagination: first hits {first['hits']!r}, continuation hits {second['hits']!r}.")
    print("Observed cursor encoding:", base64.b64decode(first["links"]["next"]["cursor"], validate=True).decode())
    print("Pinned fixture rule order:", [row["id"] for row in observed])
    state["first_page"], state["second_page"] = first, second
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip returned the authorized alert rule catalog and cursors.")
else:
    first = page(collection + "?limit=1", state["reader"])
    assert first["items"] == state["first_page"]["items"] and first["hits"] == state["first_page"]["hits"]
    second = page(state["first_page"]["links"]["next"]["path"], state["reader"])
    assert second["items"] == state["second_page"]["items"] and second["hits"] == state["second_page"]["hits"]
    previous = page(second["links"]["previous"]["path"], state["reader"])
    assert previous["items"] == first["items"]
    print(f"{phase} read the same alert rules and continued the pinned cursors.")
    if phase == "candidate":
        state["candidate_next"] = first["links"]["next"]["path"]
        state_path.write_text(json.dumps(state))
    else:
        assert page(state["candidate_next"], state["reader"])["items"] == second["items"]
        print("Returning GlitchTip continued the GoodSentry alert-rule cursor.")
