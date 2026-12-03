import json
from pathlib import Path
import sys
from urllib.parse import urlsplit

from session_check import ACCOUNT_API, SESSION_API, Browser, reference_signup

assert len(sys.argv) == 4, "Usage: status-page-create.py PHASE ORIGIN PRIVATE_STATE_PATH"
phase, base, saved = sys.argv[1:]
assert phase in {"reference", "baseline", "candidate", "return"}
origin = urlsplit(base)
assert origin.scheme == "http" and origin.hostname == "127.0.0.1" and origin.port
state_path = Path(saved)
state = {} if phase == "reference" else json.loads(state_path.read_text())
client = Browser(base)


def login(credentials, candidate):
    actor = Browser(base)
    if candidate:
        actor.request("/login", method="POST",
                      form={"identity": credentials["email"], "password": credentials["password"]})
    else:
        actor.request(SESSION_API, 401)
        actor.request(ACCOUNT_API + "/login", method="POST", payload=credentials)
    return actor


def token(actor, scope):
    document = actor.document("/api/0/api-tokens/", 201, method="POST",
                              payload={"scopes": [scope], "label": "Status page creation fixture"})
    return {"Authorization": "Bearer " + document["token"]}


def collection(numeric=False, org=None):
    org = org or state["org"]
    return f"/api/0/organizations/{org['id' if numeric else 'slug']}/status-pages/"


def document_page(page, expected):
    assert page == expected, "Status-page creation returned unexpected fields"


def create(actor, headers, name, public=None, *, numeric=False):
    payload = {"name": name}
    if public is not None:
        payload["isPublic"] = public
    return actor.document(collection(numeric), 201, method="POST", payload=payload, headers=headers)


def view(page, owner, outsider, org=None):
    organization = org or state["org"]
    path = f"/status-pages/{organization['slug']}/{page['slug']}/"
    if page["isPublic"]:
        _, body = client.request(path)
    else:
        _, body = owner.request(path)
        client.request(path, 404)
        outsider.request(path, 404)
    assert page["name"] in body


def deny():
    path = collection()
    payload = {"name": "Denied status fixture", "isPublic": True}
    client.request(path, 403, method="POST", payload=payload)
    for scope in ("read", "admin"):
        error = client.document(path, 403, method="POST", payload=payload, headers=state[scope])
        assert error == {"detail": "Permission denied. This endpoint requires one of ['project:write']; "
                                  "your token grants none of them."}, scope
    error = client.document(path, 404, method="POST", payload=payload, headers=state["outside_write"])
    assert error == {"detail": "Organization not found."}
    issue = client.document(path, 422, method="POST", payload={"isPublic": False}, headers=state["write"])
    assert any(item["loc"][-1] == "name" and item["type"] == "missing" for item in issue["detail"])


def make_pages(actor, outside, suffix, untranslated_name, untranslated_slug):
    visible_name = f"Estado del café {suffix}"
    visible_slug = "estado-del-cafe-" + suffix.lower()
    private_name = f"Operations   {suffix} dashboard"
    long_prefix = f"Published availability {suffix} "
    long_name = long_prefix + "a" * (200 - len(long_prefix) - len("end")) + "end"
    long_slug = long_name.lower().replace(" ", "-")
    pages = [
        (create(client, state["write"], visible_name, True, numeric=True), visible_name, visible_slug, True),
        (create(actor, None, private_name), private_name, "operations-" + suffix.lower() + "-dashboard", False),
        (create(actor, None, visible_name), visible_name, visible_slug + "-2", False),
        (create(actor, None, untranslated_name), untranslated_name, untranslated_slug, False),
        (create(actor, None, long_name), long_name, long_slug, False),
        (create(actor, None, long_name), long_name, long_slug[:198] + "-2", False),
    ]
    for page, name, slug, public in pages:
        document_page(page, {"name": name, "slug": slug, "isPublic": public, "monitors": []})
        view(page, actor, outside)
    return [page for page, _, _, _ in pages]


def make_other_page(outsider, owner, suffix):
    org = state["outside_org"]
    name = f"Estado del café {suffix}"
    page = outsider.document(collection(org=org), 201, method="POST", payload={"name": name})
    document_page(page, {"name": name, "slug": "estado-del-cafe-" + suffix.lower(),
                         "isPublic": False, "monitors": []})
    view(page, outsider, owner, org)
    return page


if phase == "reference":
    owner, credentials = reference_signup(base, "status-publisher@example.test")
    outsider, outsider_credentials = reference_signup(base, "status-publisher-outsider@example.test")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Status Publishing Fixture"})
    other = outsider.document("/api/0/organizations/", 201, method="POST",
                              payload={"name": "Second Status Publishing Fixture"})
    state = {
        "org": org, "outside_org": other, "owner": credentials, "outsider": outsider_credentials, "read": token(owner, "org:read"),
        "write": token(owner, "project:write"), "admin": token(owner, "project:admin"),
        "outside_write": token(outsider, "project:write"),
    }
    deny()
    state["reference"] = make_pages(owner, outsider, "Reference", "中文", "-2")
    state["reference_other"] = make_other_page(outsider, owner, "Reference")
    state_path.write_text(json.dumps(state))
    print("Pinned GlitchTip created a public status page and a page with default member visibility.")
elif phase == "baseline":
    code, _ = client.request(collection(), (401, 404, 405), method="POST",
                             payload={"name": "Missing creation route", "isPublic": True}, headers=state["write"])
    print(f"Previous GoodSentry did not create a status page through REST. HTTP {code}.")
    sys.exit(3)
else:
    candidate = phase == "candidate"
    owner, outside = login(state["owner"], candidate), login(state["outsider"], candidate)
    for page in state["reference"]:
        view(page, owner, outside)
    view(state["reference_other"], outside, owner, state["outside_org"])
    if candidate:
        deny()
        state["candidate"] = make_pages(owner, outside, "Candidate", "✨", "-3")
        state["candidate_other"] = make_other_page(outside, owner, "Candidate")
        state_path.write_text(json.dumps(state))
        print("GoodSentry created public and private status pages and retained the older pages.")
    else:
        catalog = client.document(collection(), headers=state["read"])
        assert {page["slug"] for page in catalog} == {page["slug"] for page in state["reference"] + state["candidate"]}
        for page in state["reference"] + state["candidate"]:
            assert page in catalog
            view(page, owner, outside)
        view(state["candidate_other"], outside, owner, state["outside_org"])
        print("Returning GlitchTip listed and rendered the newly created status pages with their original visibility.")
