"""Single-process, container-local HTTPS provider for the isolated replacement test."""
import base64
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
import secrets
import ssl
import time
from urllib.parse import parse_qsl, urlencode, urlsplit

from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric import padding, rsa

port = int(os.environ["ISSUER_PORT"])
issuer = f"https://idp.example.test:{port}"
origin = os.environ["PUBLIC_URL"]
assert origin.startswith("http://127.0.0.1:")
client = "isolated-client"
secret = os.environ["OIDC_FIXTURE_SECRET"]
key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
codes = {}
# The reference creates the link first. Six negative cases precede the
# candidate login, then the returning reference logs in again.
scenarios = iter(["linked", "issuer", "audience", "expiry", "nonce", "signature", "unlinked", "linked", "linked", "new", "new", "tenant", "new", "linked", "linked", "linked", "linked"])
if os.environ.get("OIDC_GLOBAL_TEST"):
    scenarios = iter(["linked", "new", "unlinked", "linked", "linked", "unlinked", "new", "new", "new", "linked"])
alternate_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
profile = dict(sub="linked-user", name="Casey Test", email="linked@example.com", email_verified=True)


def b64(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def encoded(obj):
    return b64(json.dumps(obj).encode())


def signed(claims, signing_key):
    data = encoded(dict(alg="RS256", kid="fixture")) + "." + encoded(claims)
    return data + "." + b64(signing_key.sign(data.encode(), padding.PKCS1v15(), hashes.SHA256()))


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def document(self, value):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(value).encode())

    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == "/.well-known/openid-configuration":
            return self.document(dict(issuer=issuer, authorization_endpoint=issuer + "/authorize",
                                      token_endpoint=issuer + "/token", jwks_uri=issuer + "/keys",
                                      userinfo_endpoint=issuer + "/userinfo", response_types_supported=["code"],
                                      id_token_signing_alg_values_supported=["RS256"],
                                      subject_types_supported=["public"], code_challenge_methods_supported=["S256"]))
        if url.path == "/keys":
            n = key.public_key().public_numbers().n
            return self.document({"keys": [dict(kty="RSA", kid="fixture", use="sig", alg="RS256",
                                               n=b64(n.to_bytes(256, "big")), e="AQAB")]})
        if url.path == "/userinfo":
            return self.document(self.server.current)
        if url.path != "/authorize":
            return self.send_error(404)
        q = dict(parse_qsl(url.query))
        if q.get("client_id") != client or not q.get("redirect_uri", "").startswith(origin + "/accounts/oidc/"):
            return self.send_error(400)
        code = secrets.token_urlsafe()
        codes[code] = q
        self.send_response(302)
        self.send_header("Location", q["redirect_uri"] + "?" + urlencode(dict(code=code, state=q["state"])))
        self.end_headers()

    def do_POST(self):
        if self.path != "/token":
            return self.send_error(404)
        form = dict(parse_qsl(self.rfile.read(int(self.headers["Content-Length"])).decode()))
        basic = "Basic " + base64.b64encode((client + ":" + secret).encode()).decode()
        if self.headers.get("Authorization") != basic and (form.get("client_id"), form.get("client_secret")) != (client, secret):
            return self.send_error(401)
        q = codes.pop(form.get("code"), None)
        if not q or form.get("redirect_uri") != q["redirect_uri"]:
            return self.send_error(400)
        if "code_challenge" in q and b64(hashlib.sha256(form["code_verifier"].encode()).digest()) != q["code_challenge"]:
            return self.send_error(400)
        now = int(time.time())
        claims = dict(profile, iat=now, exp=now+120, iss=issuer, aud=client)
        if "nonce" in q:
            claims["nonce"] = q["nonce"]
        scenario = next(scenarios)
        if scenario not in ("linked", "new") or "nonce" in q:
            assert q.get("code_challenge_method") == "S256" and q.get("nonce")
        if scenario == "new":
            claims.update(sub="new-member", email="member@example.com", name="Robin Green")
        if scenario == "tenant":
            claims.update(sub="tenant-member", email="tenant@example.com")
        self.server.current = {k: claims[k] for k in profile}
        changes = {
            "issuer": {"iss": "https://different.example.test"},
            "audience": {"aud": "another-client"},
            "expiry": {"exp": now - 120, "iat": now - 240},
            "nonce": {"nonce": "different"},
            "unlinked": {"sub": "other-user"},
        }
        claims.update(changes.get(scenario, {}))
        signing_key = alternate_key if scenario == "signature" else key
        self.document(dict(access_token=secrets.token_urlsafe(), token_type="Bearer",
                           id_token=signed(claims, signing_key)))


if __name__ == "__main__":
    server = HTTPServer(("0.0.0.0", port), Handler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain("/fixture/idp.crt", "/fixture/idp.key")
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
