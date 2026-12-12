import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup


phase, base, scratch = sys.argv[1:]
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(scratch) / "catalog.json"
browser = Browser(base)
project = "ordinary-alert-edit"
full_payload = {
    "name": "Deployment errors",
    "timespanMinutes": 10,
    "quantity": 3,
    "uptime": False,
    "environments": [" release ", "", "test", "release"],
    "alertRecipients": [{"recipientType": "email", "tagsToAdd": ["environment"]}],
}


def route(org, suffix="alerts"):
    return f"/api/0/projects/{org}/{project}/{suffix}/"


def organization(actor, name):
    doc = actor.document("/api/0/organizations/", 201, method="POST", payload={"name": name})
    slug = doc["slug"]
    actor.document(f"/api/0/organizations/{slug}/teams/", 201, method="POST", payload={"slug": "triage"})
    actor.document(f"/api/0/teams/{slug}/triage/projects/", 201, method="POST",
                   payload={"name": project, "slug": project, "platform": "go"})
    return doc


def token(actor, scope):
    doc = actor.document("/api/0/api-tokens/", 201, method="POST",
                         payload={"label": "Disposable rule edit", "scopes": [scope]})
    return {"Authorization": "Bearer " + doc["token"]}


def create(actor, path, payload, headers=None):
    return actor.document(path, 201, method="POST", headers=headers, payload=payload)


def dsn(org, headers):
    return browser.document(route(org, "keys"), headers=headers)[0]["dsn"]["public"]


def signer(credentials):
    signed = Browser(base)
    if phase == "candidate":
        signed.request("/login", method="POST",
                       form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        signed.request(SESSION_API, 401)
        signed.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return signed


def update(path, payload, headers=None, actor=browser):
    return actor.document(path, method="PUT", headers=headers, payload=payload)


def selected(collection, token, rule_id):
    return next(rule for rule in browser.document(collection, headers=token) if rule["id"] == rule_id)


if phase == "reference":
    owner, login = reference_signup(base, "alert-edit-owner@example.com")
    outsider, _ = reference_signup(base, "alert-edit-outsider@example.com")
    member, credentials = reference_signup(base, "alert-edit-member@example.com")
    org = organization(owner, "Rules to edit")
    pending = owner.document(f"/api/0/organizations/{org['slug']}/members/", 201, method="POST",
                             payload={"email": credentials["email"], "orgRole": "member", "sendInvite": False})
    link = urlsplit(pending["inviteLink"])
    assert (link.scheme, link.netloc) == (origin.scheme, origin.netloc)
    try:
        joined = member.document("/api/0" + link.path, method="POST", payload={"acceptInvite": True})
    except AssertionError:
        raise AssertionError("The local member could not accept its own invitation") from None
    assert joined["acceptInvite"] and joined["orgUser"]["id"] == pending["id"]
    other = organization(outsider, "Rules outside the edit")
    state = {"org": org, "other": other, "login": login, "member": credentials,
             "writer": token(owner, "project:write"), "admin": token(owner, "project:admin"),
             "reader": token(owner, "project:read"), "outside": token(outsider, "project:write")}
    collection = route(org["slug"])
    first = create(owner, collection, full_payload)
    second = create(owner, collection, {**full_payload, "name": "Omitted recipients"})
    other_rule = create(outsider, route(other["slug"]), {"name": "Separate organization"})
    third = create(owner, collection, {"name": "Separate recipient", "alertRecipients": [
        {"recipientType": "webhook", "url": "https://example.com/ordinary-alert-fixture"}]})
    first_path = route(org["id"], f"alerts/{first['id']}")
    second_path = route(org["slug"], f"alerts/{second['id']}")
    member.request(first_path, 403, method="PUT", payload={"name": "Denied for role"})
    after = update(first_path, {"name": "Pinned edit", "environments": [" prod ", "prod", "test"],
                                "alertRecipients": [{"recipientType": "email"}]}, state["writer"])
    assert after == {**first, "name": "Pinned edit", "environments": ["prod", "test"]}
    nulled = update(first_path, {"timespan_minutes": None,
                                 "alertRecipients": [{"recipientType": "email", "tagsToAdd": None}]}, state["admin"])
    assert nulled == {**after, "timespanMinutes": None,
                     "alertRecipients": [{**after["alertRecipients"][0], "tagsToAdd": None}]}
    restored = update(first_path, {"timespanMinutes": after["timespanMinutes"],
                                   "alertRecipients": [{"recipientType": "email", "tagsToAdd": ["environment"]}]},
                      state["writer"])
    assert restored == after
    no_recipient = update(second_path, {"quantity": None}, actor=owner)
    assert no_recipient == {**second, "quantity": None, "alertRecipients": []}
    state.update(dsn=dsn(org["slug"], state["reader"]), rules=[after, no_recipient, third], outside_rule=other_rule)
    print("Pinned alert update retained field and recipient identity and cleared omitted recipients.")
    state_path.write_text(json.dumps(state))
else:
    state = json.loads(state_path.read_text())
    org = state["org"]
    collection = route(org["slug"])
    first, second, third = state["rules"]
    first_path = route(org["id"], f"alerts/{first['id']}")
    second_path = route(org["slug"], f"alerts/{second['id']}")
    third_path = route(org["slug"], f"alerts/{third['id']}")
    assert dsn(org["slug"], state["reader"]) == state["dsn"]
    assert browser.document(route(state["other"]["slug"]), headers=state["outside"]) == [state["outside_rule"]]

    if phase == "baseline":
        assert selected(collection, state["reader"], first["id"]) == first
        status, _ = browser.request(first_path, (401, 404, 405), method="PUT", headers=state["writer"],
                                    payload={"name": "Ordinary edit", "alertRecipients": [{"recipientType": "email"}]})
        assert selected(collection, state["reader"], first["id"]) == first
        print(f"Exact baseline PUT returned HTTP {status} for an authorized writer.")
    elif phase == "candidate":
        for rule in state["rules"]:
            assert selected(collection, state["reader"], rule["id"]) == rule
        for headers, status in ((state["reader"], 403), (state["outside"], 404)):
            browser.request(first_path, status, method="PUT", headers=headers, payload={"name": "Denied"})
        signer(state["member"]).request(first_path, 403, method="PUT", payload={"name": "Denied for role"})
        different_project = first_path.replace(f"/{project}/", "/missing-project/")
        browser.request(different_project, 404, method="PUT", headers=state["writer"], payload={"name": "Missing"})
        browser.request(third_path, 422, method="PUT", headers=state["writer"], payload={"name": "Preserve webhook"})
        assert selected(collection, state["reader"], third["id"]) == third

        after = update(first_path, {"name": "GoodSentry edit", "timespan_minutes": None,
                                   "environments": [" production ", "", "production"],
                                   "alertRecipients": [{"recipientType": "email", "tagsToAdd": None}]}, state["writer"])
        assert after == {**first, "name": "GoodSentry edit", "timespanMinutes": None, "environments": ["production"],
                         "alertRecipients": [{**first["alertRecipients"][0], "tagsToAdd": None}]}
        unchanged = update(first_path, {"alertRecipients": [{"recipientType": "email"}]}, state["admin"])
        assert unchanged == after
        cleared = update(first_path, {"uptime": True, "alertRecipients": []}, actor=signer(state["login"]))
        assert cleared == {**after, "uptime": True, "alertRecipients": []}
        restored = update(first_path, {"alertRecipients": [{"recipientType": "email"}]}, state["writer"])
        replacement = restored["alertRecipients"][0]
        assert replacement["id"] != first["alertRecipients"][0]["id"]
        assert restored == {**cleared, "alertRecipients": [
            {"id": replacement["id"], "recipientType": "email", "url": "", "config": {}, "tagsToAdd": []}]}
        next_second = update(second_path, {"quantity": 8}, state["writer"])
        assert next_second == {**second, "quantity": 8}
        state["candidate"] = [restored, next_second, third]
        assert all(selected(collection, state["reader"], rule["id"]) == rule for rule in state["candidate"])
        state_path.write_text(json.dumps(state))
        print("GoodSentry updated standard email rules atomically and preserved the out-of-scope recipient.")
    elif phase == "return":
        assert all(selected(collection, state["reader"], rule["id"]) == rule for rule in state["candidate"])
        print("Returning GlitchTip observed the same edited rules and recipient identities with the same DSN.")
