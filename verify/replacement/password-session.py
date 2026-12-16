"""Exercise password and recovery sign-in against an isolated loopback deployment."""
import os
import sys
import time

import session_check as sc

base = os.environ["PUBLIC_URL"]
assert base.startswith("http://127.0.0.1:")
phase = sys.argv[1]


def credentials(name):
    return {"email": name + "@example.com", "password": os.environ["FIXTURE_PASSWORD"]}


# Wait for a new time step so the previous writer's TOTP cannot be reused.
mfa = {"credentials": credentials("factor"), "seed": os.environ["MFA_SEED"], "counter": int(time.time()) // 30}
sc.verify_password_api(base, credentials("plain"), mfa, phase)
codes = os.environ["RECOVERY_FIXTURE"]
n = {"reference": 0, "candidate": 1, "return": 2}[phase]
browser = sc.Browser(base)
browser.request(sc.SESSION_API, 401)
pending = browser.document(sc.ACCOUNT_API + "/login", 401, method="POST", payload=mfa["credentials"])
assert any("recovery_codes" in row.get("types", []) for row in pending["data"]["flows"])
factor = sc.ACCOUNT_API + "/2fa/authenticate"
if n:
    browser.request(factor, 400, method="POST", payload={"code": codes[16 * (n - 1):16 * n]})
    browser.request("/api/0/users/me/", (401, 403))
doc = browser.document(factor, method="POST", payload={"code": codes[16 * n:16 * (n + 1)]})
assert doc["data"]["methods"][-1]["type"] == "recovery_codes"
assert doc == browser.document(sc.SESSION_API)
sc.reference_logout(browser)
print("Recovery API", phase, "verified")
