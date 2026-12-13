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


def edit_webhook(rule, label, state, member):
    path = route(state["org"]["id"], f"alerts/{rule['id']}")
    old, = rule["alertRecipients"]
    equivalent = {"recipientType": "webhook", "url": "HTTPS://Alerts.Example:443/previous"}
    body = {"name": f"Edited webhook {label}", "alertRecipients": [equivalent]}
    for key, status in (("reader", 403), ("outside", 404)):
        browser.request(path, status, method="PUT", headers=state[key], payload=body)
    member.request(path, 403, method="PUT", payload=body)
    malformed = {**equivalent, "url": "an invalid destination"}
    browser.request(path, 422, method="PUT", headers=state["writer"],
                    payload={**body, "alertRecipients": [malformed]})
    preserved = update(path, body, state["writer"])
    assert preserved == {**rule, "name": body["name"]}
    nulled = update(path, {"alertRecipients": [{**equivalent, "tagsToAdd": None}]}, state["writer"])
    assert nulled == {**preserved, "alertRecipients": [{**old, "tagsToAdd": None}]}
    tags = ["release", "environment"]
    changed_tags = update(path, {"alertRecipients": [{**equivalent, "tagsToAdd": tags}]}, state["writer"])
    assert changed_tags == {**preserved, "alertRecipients": [{**old, "tagsToAdd": tags}]}
    target = f"https://alerts.example/{label}"
    replacement = {"alertRecipients": [{"recipientType": "webhook", "url": target}]}
    updated = update(path, replacement, state["writer"])
    saved, = updated["alertRecipients"]
    assert saved["id"] != old["id"]
    assert updated == {**preserved, "alertRecipients": [
        {"id": saved["id"], "recipientType": "webhook", "url": target, "config": {}, "tagsToAdd": []},
    ]}
    assert update(path, replacement, state["writer"]) == updated
    return updated


def edit_batch(rule, state, member):
    collection = route(state["org"]["slug"])
    path = route(state["org"]["id"], f"alerts/{rule['id']}")
    kept, email, removed = rule["alertRecipients"]
    equivalent = {"recipientType": "webhook", "url": "HTTPS://Alerts.Example:443/keep"}
    added = {"recipientType": "webhook", "url": "https://alerts.example/new", "tagsToAdd": ["release"]}
    payload = {"name": f"Edited group {phase}", "alertRecipients": [equivalent, added, {"recipientType": "email"}]}
    for key, status in (("reader", 403), ("outside", 404)):
        browser.request(path, status, method="PUT", headers=state[key], payload=payload)
    member.request(path, 403, method="PUT", payload=payload)
    browser.request(path, 422, method="PUT", headers=state["writer"],
                    payload={**payload, "alertRecipients": [equivalent, {**added, "url": "missing scheme"}]})
    assert selected(collection, state["reader"], rule["id"]) == rule
    result = update(path, payload, state["writer"])
    by_url = {r["url"]: r for r in result["alertRecipients"]}
    assert by_url[kept["url"]] == kept and by_url[""] == email
    new = by_url[added["url"]]
    assert new["id"] not in (removed["id"], kept["id"], email["id"])
    assert new == {**added, "id": new["id"], "config": {}}
    assert result == {**rule, "name": payload["name"], "alertRecipients": [kept, email, new]}
    assert update(path, payload, state["writer"]) == result
    changed = {**equivalent, "tagsToAdd": ["environment", "release"]}
    pair = update(path, {"alertRecipients": [changed, added]}, state["admin"])
    assert pair == {**result, "alertRecipients": [{**kept, "tagsToAdd": changed["tagsToAdd"]}, new]}
    print(f"{phase} retained recipient {kept['id']}, replaced {removed['id']} with {new['id']} and removed email {email['id']}.")
    return pair


def clear_webhooks(rule, state):
    path = route(state["org"]["slug"], f"alerts/{rule['id']}")
    result = update(path, {"name": "Cleared by omission"}, state["writer"])
    assert result == {**rule, "name": "Cleared by omission", "alertRecipients": []}
    print(f"{phase} cleared the webhook list when recipients were omitted.")
    return result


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
        {"recipientType": "slack", "url": "https://alerts.example/ordinary-alert-fixture"}]})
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

    original_webhook = {"quantity": 3, "timespanMinutes": 10, "alertRecipients": [
        {"recipientType": "webhook", "url": "https://alerts.example/previous", "tagsToAdd": ["environment"]},
    ]}
    initial_webhook = create(owner, collection, {**original_webhook, "name": "Webhook for GoodSentry"})
    reference_webhook = create(owner, collection, {**original_webhook, "name": "Webhook to edit in reference"})
    state["webhook_rules"] = [initial_webhook, edit_webhook(reference_webhook, "reference", state, member)]
    batch = {"name": "Webhook group", "alertRecipients": [
        {"recipientType": "webhook", "url": "https://alerts.example/keep", "tagsToAdd": ["environment"]},
        {"recipientType": "email", "tagsToAdd": ["release"]},
        {"recipientType": "webhook", "url": "https://alerts.example/replace"},
    ]}
    state["batch"] = create(owner, collection, batch)
    state["clear"] = create(owner, collection, original_webhook)
    state["reference_batch"] = edit_batch(create(owner, collection, batch), state, member)
    state["reference_clear"] = clear_webhooks(create(owner, collection, original_webhook), state)
    print("Pinned GlitchTip kept the webhook recipient ID at the same normalized URL and replaced it when the URL changed.")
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
        member = signer(state["member"])
        member.request(first_path, 403, method="PUT", payload={"name": "Denied for role"})
        different_project = first_path.replace(f"/{project}/", "/missing-project/")
        browser.request(different_project, 404, method="PUT", headers=state["writer"], payload={"name": "Missing"})
        browser.request(third_path, 422, method="PUT", headers=state["writer"], payload={"name": "Preserve chat destination"})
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
        webhook, reference_webhook = state["webhook_rules"]
        assert selected(collection, state["reader"], reference_webhook["id"]) == reference_webhook
        changed_webhook = edit_webhook(webhook, "candidate", state, member)
        state["candidate"] = [restored, next_second, third, reference_webhook, changed_webhook]
        state["candidate"].extend([state["reference_batch"], state["reference_clear"],
                                   edit_batch(state["batch"], state, member), clear_webhooks(state["clear"], state)])
        print("GoodSentry kept the same-URL webhook recipient and replaced only the changed destination.")
        assert all(selected(collection, state["reader"], rule["id"]) == rule for rule in state["candidate"])
        state_path.write_text(json.dumps(state))
        print("GoodSentry updated standard email rules atomically and preserved the out-of-scope recipient.")
    elif phase == "return":
        assert all(selected(collection, state["reader"], rule["id"]) == rule for rule in state["candidate"])
        print("Returning GlitchTip observed the same edited rules and recipient identities with the same DSN.")
        print("Returning GlitchTip read both updated webhook rules and recipient IDs on the original DSN.")
