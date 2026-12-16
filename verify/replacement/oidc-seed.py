"""Create only disposable browser fixtures through the pinned public API."""
import os

import session_check as sc

url = os.environ["PUBLIC_URL"]
assert url.startswith("http://127.0.0.1:")
owner = sc.Browser(url)
mode = os.environ.get("OIDC_EMPTY_CHECK", "seed")
credentials = {"email": "pilot@example.com", "password": os.environ["FIXTURE_PASSWORD"]}
if mode == "candidate":
    owner.request("/login", method="POST", form={"identity": credentials["email"], "password": credentials["password"]})
else:
    owner.request(sc.SESSION_API, 401)
    owner.request(sc.ACCOUNT_API + ("/signup" if mode == "seed" else "/login"), method="POST", payload=credentials)
assert owner.document("/_allauth/browser/v1/account/providers") == {"status": 200, "data": []}
print(mode, "empty providers")
if mode != "seed":
    raise SystemExit
org = owner.document(sc.ORGANIZATIONS, 201, method="POST", payload={"name": "Pilot Lab"})
path = sc.ORGANIZATIONS + org["slug"] + "/social-apps/"
assert owner.document(path) == []
secret = os.environ["OIDC_FIXTURE_SECRET"]
payload = dict(name="Zephyr", provider="openid_connect", client_id="isolated-client",
               client_secret=secret, server_url="https://idp.example.test:" + os.environ["ISSUER_PORT"])
_, body = owner.request(path, 201, method="POST", payload=payload)
assert secret not in body and "clientSecret" not in body
assert owner.document(path)[0]["name"] == "Zephyr"
