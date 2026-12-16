"""Verify isolated browser accounts on the same disposable database."""
import base64
from collections import deque
import hmac
from http.cookiejar import CookieJar
import json
import os
import re
from secrets import token_urlsafe
import subprocess
import time
from urllib.error import HTTPError
from urllib.parse import urlencode
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener


ACCOUNT_API = "/_allauth/browser/v1/auth"
SESSION_API = ACCOUNT_API + "/session"
ORGANIZATIONS = "/api/0/organizations/"
AUTHENTICATORS = "/_allauth/browser/v1/account/authenticators"
RECOVERY_CODES = AUTHENTICATORS + "/recovery-codes"
MFA_PROFILE = "/profile/multi-factor-auth"


# The pinned reference permits 30 browser logins per IP per minute.
# Leave room for the administrator signing in outside this client.
_login_times = deque(maxlen=28)


def pace_reference_login():
    if len(_login_times) == _login_times.maxlen:
        remaining = _login_times[0] + 61 - time.monotonic()
        if remaining > 0:
            print(f"Spacing local browser logins by {remaining:.1f}s", flush=True)
            time.sleep(remaining)
    _login_times.append(time.monotonic())


class Browser:
    def __init__(self, base):
        self.base = base
        self.cookies = CookieJar()
        self.opener = build_opener(ProxyHandler({}), HTTPCookieProcessor(self.cookies))

    def request(self, path, expected=200, *, method="GET", payload=None, form=None, headers=None):
        if method == "POST" and path == ACCOUNT_API + "/login":
            pace_reference_login()
        headers = dict(headers or {})
        data = None
        if method != "GET" and path.startswith(("/_allauth/", "/api/0/")):
            token = next((cookie.value for cookie in self.cookies if cookie.name == "csrftoken"), None)
            if token:
                headers.update({"Referer": self.base + "/login", "X-CSRFToken": token})
        if payload is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(payload).encode()
        if form is not None:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            data = urlencode(form).encode()
        try:
            with self.opener.open(Request(self.base + path, data=data, headers=headers, method=method), timeout=5) as reply:
                status, body = reply.status, reply.read().decode()
        except HTTPError as reply:
            status, body = reply.code, reply.read().decode()
        statuses = expected if isinstance(expected, tuple) else (expected,)
        assert status in statuses, f"{method} {path} returned {status}, expected {statuses}"
        return status, body

    def document(self, path, expected=200, **kwargs):
        return json.loads(self.request(path, expected, **kwargs)[1])


def reference_signup(base, email):
    browser = Browser(base)
    browser.request(SESSION_API, 401)
    credentials = {"email": email, "password": token_urlsafe(24)}
    browser.request(ACCOUNT_API + "/signup", method="POST", payload=credentials)
    return browser, credentials


def reference_logout(browser):
    browser.request(SESSION_API, 401, method="DELETE")
    browser.request(SESSION_API, 401)


def totp_code(seed, counter):
    key = base64.b32decode(seed)
    digest = hmac.digest(key, counter.to_bytes(8, "big"), "sha1")
    offset = digest[-1] & 15
    value = int.from_bytes(digest[offset:offset+4], "big") & 0x7fffffff
    return f"{value % 1000000:06d}"


def next_totp(mfa):
    # Each application needs a fresh code. Large replays usually already moved
    # beyond the preceding step, but a fast developer run can finish sooner.
    now = time.time()
    counter = int(now) // 30
    if counter <= mfa.get("counter", -1):
        time.sleep((mfa["counter"] + 1) * 30 + .25 - now)
        counter = int(time.time()) // 30
    mfa["counter"] = counter
    return totp_code(mfa["seed"], counter)


def authenticator_metadata(browser):
    response = browser.document(AUTHENTICATORS)
    assert set(response) == {"status", "data"} and response["status"] == 200
    return response["data"]


def reference_totp_sign_in(base, mfa, email):
    browser = Browser(base)
    browser.request(SESSION_API, 401)
    pending = browser.document(ACCOUNT_API + "/login", 401, method="POST",
                               payload={**mfa["credentials"], "email": email})
    assert any(flow["id"] == "mfa_authenticate" for flow in pending["data"]["flows"])
    browser.request("/api/0/users/me/", (401, 403))
    enrolled = browser.document(ACCOUNT_API + "/2fa/authenticate", method="POST", payload={"code": next_totp(mfa)})
    user_id = str(enrolled["data"]["user"]["id"])
    assert browser.document("/api/0/users/me/")["id"] == user_id
    metadata = authenticator_metadata(browser)
    assert len(metadata) == 1 and metadata[0]["type"] == "totp"
    reference_logout(browser)
    return user_id, metadata[0]


def recovery_metadata(browser):
    return next(row for row in authenticator_metadata(browser) if row["type"] == "recovery_codes")


def reference_recovery_sign_in(base, fixture, *, use, already_used=None):
    browser = Browser(base)
    browser.request(SESSION_API, 401)
    pending = browser.document(ACCOUNT_API + "/login", 401, method="POST",
                               payload={"email": fixture["email"], "password": fixture["password"]})
    assert any(flow["id"] == "mfa_authenticate" for flow in pending["data"]["flows"])
    browser.request("/api/0/users/me/", (401, 403))
    if already_used is not None:
        browser.request(ACCOUNT_API + "/2fa/authenticate", 400, method="POST",
                        payload={"code": fixture["codes"][already_used]})
        browser.request("/api/0/users/me/", (401, 403))
    browser.request(ACCOUNT_API + "/2fa/authenticate", method="POST", payload={"code": fixture["codes"][use]})
    actor = browser.document("/api/0/users/me/")["id"]
    row = recovery_metadata(browser)
    reference_logout(browser)
    return actor, row


def seed_reference(base, state, sdk, mfa_password, mfa_seed, recovery):
    browser, credentials = reference_signup(base, "scoped-login@example.com")
    reference_logout(browser)
    browser.request(ACCOUNT_API + "/login", (400, 401), method="POST", payload={
        **credentials, "password": credentials["password"] + "x",
    })
    identity = browser.document(ACCOUNT_API + "/login", method="POST", payload=credentials)
    user_id = str(identity["data"]["user"]["id"])
    organization = browser.document(ORGANIZATIONS, 201, method="POST", payload={"name": "Login Scope"})
    org = organization["slug"]
    assert {item["slug"] for item in browser.document(ORGANIZATIONS)} == {org}
    browser.document(f"{ORGANIZATIONS}{org}/teams/", 201, method="POST", payload={"slug": "account-team"})
    project = browser.document(f"/api/0/teams/{org}/account-team/projects/", 201, method="POST", payload={
        "name": "Account Portal", "slug": "account-portal", "platform": "go",
    })
    dsns = browser.document(f"/api/0/projects/{org}/{project['slug']}/keys/")
    assert dsns
    event_id = subprocess.check_output([sdk], text=True, timeout=20, env={
        **os.environ, "SENTRY_DSN": dsns[0]["dsn"]["public"],
    }).strip()
    account = {"credentials": credentials, "user_id": user_id, "org": org, "project": project, "event_id": event_id}
    account["alert_preference_token"] = browser.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Shared project alert preference", "scopes": ["project:read"],
    })["token"]
    observe_reference_event(browser, account)
    status, body = browser.request(f"{ORGANIZATIONS}{state['org']}/projects/", (200, 404))
    assert status == 404 or json.loads(body) == []
    reference_logout(browser)

    mfa = {"credentials": {"email": "scoped-mfa@example.com", "password": mfa_password}, "seed": mfa_seed}
    mfa["id"], mfa["metadata"] = reference_totp_sign_in(base, mfa, "scoped-mfa-alias@example.com")
    print("GlitchTip verified signed-in organization scope and required the enrolled second factor.")
    recovery["id"], before = reference_recovery_sign_in(base, recovery, use=0)
    assert before["total_code_count"] == before["unused_code_count"] == 2
    recovery["last_used_at"] = before["last_used_at"]
    staged_owner, staged_credentials = reference_signup(base, "scoped-mfa-staged@example.com")
    preview_path = "/api/0/generate-recovery-codes/"
    staged_codes = staged_owner.document(preview_path)["codes"]
    staged_owner.request(preview_path, 204, method="POST", payload={"code": staged_codes[0]})
    staged = {
        "credentials": staged_credentials,
        "id": staged_owner.document("/api/0/users/me/")["id"],
        "metadata": recovery_metadata(staged_owner),
    }
    assert authenticator_metadata(staged_owner) == [staged["metadata"]]
    reference_logout(staged_owner)
    return {"account": account, "mfa": mfa, "recovery": recovery, "staged": staged}


def observe_reference_event(browser, state):
    event = state["event_id"]
    path = f"/api/0/projects/{state['org']}/{state['project']['slug']}/events/{event}/"
    for _ in range(25):
        status, body = browser.request(path, (200, 404))
        if status == 200:
            assert json.loads(body)["eventID"] == event
            return
        time.sleep(.2)
    raise AssertionError(f"Scoped reference event {event} did not become visible")


def verify_signup_profile(browser, account):
    profile = browser.document("/api/0/users/me/")
    assert str(profile["id"]) == str(account["id"])
    assert profile["email"] == account["credentials"]["email"]
    assert profile["isActive"] and profile["hasPasswordAuth"] and not profile["isSuperuser"]
    assert browser.document("/api/0/users/me/emails/") == [
        {"email": profile["email"], "isPrimary": True, "isVerified": False}
    ]


def verify_candidate_signup(base):
    browser = Browser(base)
    credentials = {"email": "candidate-replacement-signup@example.com", "password": token_urlsafe(24)}
    result = browser.document(ACCOUNT_API + "/signup", method="POST", payload=credentials)
    assert result["status"] == 200 and result["meta"]["is_authenticated"]
    assert [method["method"] for method in result["data"]["methods"]] == ["signup"]
    user = result["data"]["user"]
    assert isinstance(user["id"], int) and user["email"] == credentials["email"]
    account = {"id": user["id"], "credentials": credentials}
    verify_signup_profile(browser, account)
    assert browser.document(ORGANIZATIONS) == []
    browser.request("/logout", method="POST", form={})
    print("GoodSentry opened a session for a new password account and saved the unverified primary email.")
    return account


def verify_candidate(base, state):
    fixture = state["session_fixture"]
    Browser(base).request(ORGANIZATIONS, 401)
    fixture["candidate_signup"] = verify_candidate_signup(base)
    account = fixture["account"]
    browser = Browser(base)
    _, page = browser.request("/login")
    assert 'name="identity"' in page and 'name="password"' in page
    creds = account["credentials"]
    browser.request("/login", 401, method="POST", form={
        "identity": creds["email"], "password": creds["password"] + "x",
    })
    browser.request("/login", method="POST", form={"identity": creds["email"], "password": creds["password"]})
    session = next(cookie for cookie in browser.cookies if cookie.name == "goodsentry_session")
    _, page = browser.request("/")
    assert "Account Portal" in page and "Synthetic Backend" not in page and "Lookup Control" not in page
    assert 'action="/logout"' in page and 'action="/projects" method="post"' not in page
    assert {item["slug"] for item in browser.document(ORGANIZATIONS)} == {account["org"]}
    project = f"/projects/{account['project']['id']}"
    _, project_page = browser.request(project)
    assert "Account Portal" in project_page
    assert "Revoke key" in project_page and "Create key" in project_page
    event_id = account["event_id"]
    issue_path = re.search(r'href="(' + re.escape(project) + r'/issues/[0-9]+)"', browser.request(project)[1]).group(1)
    assert event_id in browser.request(issue_path)[1]
    assert "captureSyntheticException" in browser.request(issue_path + "/events/" + event_id)[1]

    control = f"/projects/{state['projects']['synthetic-backend']}"
    for path in (control, control + "/environments", control + "/releases", control + "/repositories"):
        browser.request(path, 404)
    other = state["grouping"]["reference"]
    browser.request(f"/projects/{other['id']}/issues/{other['issue_id']}", 404)
    query = urlencode({"organization": state["org"], "short_id": other["short_id"]})
    browser.request("/issues/lookup?" + query, 404)
    browser.request(control + "/keys", 404, method="POST", form={"name": "Other organization"})
    browser.request(issue_path + "/status", 403, method="POST", form={"status": "resolved"})
    browser.request(issue_path + "/assignment", 403, method="POST", form={"team_id": ""})
    browser.request(issue_path + "/assignment/person", 403, method="POST", form={"person_id": "1"})
    browser.request(issue_path + "/resolve-in-release", 403, method="POST", form={"version": "local-only"})
    browser.request(issue_path + "/resolve-in-next-release", 403, method="POST", form={})
    browser.request(issue_path + "/comments", 403, method="POST", form={"text": "Read-only fixture"})
    browser.request(issue_path + "/comments/1/edit", 403, method="POST", form={"text": "Read-only fixture"})
    browser.request(issue_path + "/comments/1/delete", 403, method="POST", form={})
    browser.request(project + "/releases", 403, method="POST", form={"version": "local-only"})
    browser.request(project + "/releases/metadata", 403, method="POST", form={
        "version": "local-only", "ref": "", "date_released": "",
    })
    browser.request(project + "/releases/deploys", 403, method="POST", form={"version": "local-only"})
    browser.request(project + "/releases/commits", 403, method="POST", form={"version": "local-only", "commits": "[]"})
    catalog = browser.request(project + "/repositories")[1]
    assert 'id="repository-name"' not in catalog
    browser.request(project + "/repositories", 403, method="POST", form={"name": "Local scope check"})
    browser.request(project + "/releases/repository", 403, method="POST", form={"version": "local-only"})
    assert authenticator_metadata(browser) == []
    assert browser.document(RECOVERY_CODES, 404) == {"status": 404}
    rejected = browser.document(RECOVERY_CODES, 400, method="POST", payload={})
    assert rejected["errors"][0]["code"] == "cannot_generate_recovery_codes"
    assert f'href="{MFA_PROFILE}"' in browser.request("/profile")[1]
    _, empty_profile = browser.request(MFA_PROFILE)
    assert "No security keys" in empty_profile and "backup-code-actions" not in empty_profile
    assert "Verify your primary email" in empty_profile and "Set up authenticator app" not in empty_profile
    assert browser.document(MFA_PROFILE + "/setup-preview", 409)["errors"][0]["code"] == "unverified_email"
    browser.request("/logout", method="POST", form={})
    browser.request("/", 401)
    assert not browser.document(AUTHENTICATORS, 401)["meta"]["is_authenticated"]
    assert not browser.document(AUTHENTICATORS + "/totp", 401)["meta"]["is_authenticated"]
    Browser(base).request("/", 401, headers={"Cookie": f"{session.name}={session.value}"})

    mfa = state["session_fixture"]["mfa"]
    candidate = Browser(base)
    credentials = {"identity": mfa["credentials"]["email"], "password": mfa["credentials"]["password"]}
    _, page = candidate.request("/login", method="POST", form=credentials)
    assert "Verification code" in page and "Use a backup code" not in page
    assert [cookie.name for cookie in candidate.cookies] == ["goodsentry_totp"]
    candidate.request("/api/0/users/me/", 401)
    candidate.request("/", 401)
    assert not candidate.document(AUTHENTICATORS, 401)["meta"]["is_authenticated"]
    candidate.request(MFA_PROFILE, 401)
    assert not candidate.document(MFA_PROFILE + "/setup-preview", 401)["meta"]["is_authenticated"]
    assert not candidate.document(ACCOUNT_API + "/webauthn/authenticate", 401)["meta"]["is_authenticated"]
    assert not candidate.document(AUTHENTICATORS + "/totp", 401, method="DELETE")["meta"]["is_authenticated"]
    candidate.request("/login/totp", method="POST", form={"cancel": "yes"})
    assert not list(candidate.cookies)
    candidate.request("/login", method="POST", form=credentials)
    candidate.request("/login/totp", method="POST", form={"code": next_totp(mfa)})
    assert candidate.document("/api/0/users/me/")["id"] == mfa["id"]
    rows = authenticator_metadata(candidate)
    assert len(rows) == 1 and set(rows[0]) == {"type", "created_at", "last_used_at"}
    assert rows[0]["type"] == "totp" and rows[0]["created_at"] == mfa["metadata"]["created_at"]
    assert candidate.document(AUTHENTICATORS + "/totp") == {"status": 200, "data": rows[0]}
    assert rows[0]["last_used_at"] >= mfa["metadata"]["last_used_at"]
    mfa["candidate_last_used_at"] = rows[0]["last_used_at"]
    _, mfa_profile = candidate.request(MFA_PROFILE)
    assert "Authenticator app" in mfa_profile and "Enabled" in mfa_profile and "No backup codes" in mfa_profile
    assert 'id="backup-code-actions"' in mfa_profile and 'src="/account-recovery-actions.js"' in mfa_profile
    assert 'Turn off authenticator app' in mfa_profile and 'aria-labelledby="mfa-removal-title"' in mfa_profile
    assert authenticator_metadata(candidate) == rows
    assert [cookie.name for cookie in candidate.cookies] == ["goodsentry_session"]
    candidate.request("/logout", method="POST", form={})
    candidate.request("/api/0/users/me/", 401)
    recovery = state["session_fixture"]["recovery"]
    backup = Browser(base)
    _, methods = backup.request("/login", method="POST",
                                form={"identity": recovery["email"], "password": recovery["password"]})
    assert "Use a backup code" in methods
    assert not backup.document(RECOVERY_CODES, 401)["meta"]["is_authenticated"]
    assert not backup.document(RECOVERY_CODES, 401, method="POST")["meta"]["is_authenticated"]
    _, prompt = backup.request("/login/totp?method=recovery")
    assert "Backup code" in prompt
    backup.request("/login/totp", 400, method="POST", form={"factor": "recovery", "code": recovery["codes"][0]})
    backup.request("/api/0/users/me/", 401)
    backup.request("/login/totp", method="POST", form={"factor": "recovery", "code": recovery["codes"][1]})
    assert backup.document("/api/0/users/me/")["id"] == recovery["id"]
    recorded = recovery_metadata(backup)
    assert recorded["total_code_count"] == recorded["unused_code_count"] == 1
    available = backup.document(RECOVERY_CODES)
    assert available == {"status": 200, "data": {**recorded, "unused_codes": recovery["codes"][2:]}}
    assert backup.document(RECOVERY_CODES) == available
    assert recorded["last_used_at"] >= recovery["last_used_at"]
    recovery["last_used_at"] = recorded["last_used_at"]
    backup.request("/logout", method="POST", form={})
    staged = state["session_fixture"]["staged"]
    staged_owner = Browser(base)
    staged_owner.request("/login", method="POST", form={
        "identity": staged["credentials"]["email"], "password": staged["credentials"]["password"],
    })
    assert staged_owner.document("/api/0/users/me/")["id"] == staged["id"]
    assert authenticator_metadata(staged_owner) == [staged["metadata"]]
    preview_path = "/api/0/generate-recovery-codes/"
    codes = staged_owner.document(preview_path)["codes"]
    assert len(set(codes)) == len(codes) == 10
    assert authenticator_metadata(staged_owner) == [staged["metadata"]]
    staged_owner.request(preview_path, 204, method="POST", payload={"code": codes[0]})
    assert staged_owner.document(RECOVERY_CODES)["data"]["unused_codes"] == codes
    staged_owner.request(preview_path, 400, method="POST", payload={"code": codes[0]})
    assert staged_owner.document(AUTHENTICATORS + "/totp", method="DELETE") == {"status": 200}
    assert staged_owner.document(RECOVERY_CODES)["data"]["unused_codes"] == codes
    staged_owner.request("/logout", method="POST", form={})
    verify_password_api(base, account["credentials"], mfa, "candidate")
    print(f"GoodSentry verified scoped sign-in and logout for existing event {event_id}.")


def verify_reference_return(base, fixture):
    new_account = fixture["candidate_signup"]
    recent_signup = Browser(base)
    recent_signup.request(SESSION_API, 401)
    recent_signup.request(ACCOUNT_API + "/login", method="POST", payload=new_account["credentials"])
    verify_signup_profile(recent_signup, new_account)
    assert recent_signup.document(ORGANIZATIONS) == []
    reference_logout(recent_signup)
    print("GlitchTip signed in the account created by GoodSentry and preserved its identity and primary email.")
    browser = Browser(base)
    browser.request(SESSION_API, 401)
    account = fixture["account"]
    browser.request(ACCOUNT_API + "/login", method="POST", payload=account["credentials"])
    assert {item["slug"] for item in browser.document(ORGANIZATIONS)} == {account["org"]}
    observe_reference_event(browser, account)
    reference_logout(browser)
    mfa = fixture["mfa"]
    actor, metadata = reference_totp_sign_in(base, mfa, mfa["credentials"]["email"])
    assert actor == mfa["id"] and metadata["created_at"] == mfa["metadata"]["created_at"]
    assert metadata["last_used_at"] >= mfa["candidate_last_used_at"]
    recovery = fixture["recovery"]
    actor, row = reference_recovery_sign_in(base, recovery, use=2, already_used=1)
    assert actor == recovery["id"]
    assert row["total_code_count"] == row["unused_code_count"] == 0
    assert row["last_used_at"] >= recovery["last_used_at"]
    print("GlitchTip accepted the same password and TOTP accounts and preserved used backup codes after returning.")

def verify_password_api(base, credentials, mfa, phase):
    browser = Browser(base)

    def inactive(reply, pending=False):
        assert reply["status"] == 401 and reply["meta"]["is_authenticated"] is False
        flows = {row["id"]: row for row in reply["data"]["flows"]}
        assert "login" in flows and ("mfa_authenticate" in flows) == pending
        if pending:
            assert flows["mfa_authenticate"]["is_pending"] and "totp" in flows["mfa_authenticate"]["types"]

    def active(reply, email, methods):
        assert reply["status"] == 200 and reply["meta"]["is_authenticated"] is True
        user = reply["data"]["user"]
        assert user["email"] == email and user["has_usable_password"] is True
        assert browser.document("/api/0/users/me/")["id"] == str(user["id"])
        assert [item["method"] for item in reply["data"]["methods"]] == methods
        assert reply["data"]["methods"][0]["email"] == email
        assert browser.document(SESSION_API) == reply

    inactive(browser.document(SESSION_API, 401))
    rejected = browser.document(ACCOUNT_API + "/login", 400, method="POST",
                                payload={**credentials, "password": credentials["password"] + "x"})
    assert rejected["errors"][0]["code"] == "email_password_mismatch"
    inactive(browser.document(SESSION_API, 401))
    active(browser.document(ACCOUNT_API + "/login", method="POST", payload=credentials),
           credentials["email"], ["password"])
    browser.request(ACCOUNT_API + "/login", 409, method="POST", payload=credentials)
    inactive(browser.document(SESSION_API, 401, method="DELETE"))
    inactive(browser.document(SESSION_API, 401))
    browser.request("/api/0/users/me/", (401, 403))
    inactive(browser.document(ACCOUNT_API + "/login", 401, method="POST", payload=mfa["credentials"]), True)
    inactive(browser.document(SESSION_API, 401), True)
    browser.request("/api/0/users/me/", (401, 403))
    verified = browser.document(ACCOUNT_API + "/2fa/authenticate", method="POST", payload={"code": next_totp(mfa)})
    active(verified, mfa["credentials"]["email"], ["password", "mfa"])
    assert verified["data"]["methods"][1]["type"] == "totp"
    reference_logout(browser)
    print("Password API", phase, "verified rejection, login, conflict, logout and TOTP")
