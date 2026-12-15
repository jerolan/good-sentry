"""Send one legacy SDK-shaped JSON exception to a disposable loopback DSN."""
import gzip
import json
import os
import sys
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


dsn = urlsplit(os.environ["SENTRY_DSN"])
assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and dsn.port and dsn.username
assert dsn.path[1:].isdecimal()
event_id = uuid4().hex
body = {
    "event_id": event_id,
    "platform": "python",
    "level": "error",
    "exception": {
        "values": [{
            "type": "RuntimeError",
            "value": "goodsentry reference: synthetic backend exception",
            "stacktrace": {
                "frames": [{"filename": "store_fixture.py", "function": "captureSyntheticException", "lineno": 1}],
            },
        }],
    },
}
if value := os.environ.get("GOODSENTRY_LEGACY_VALUE"):
    body["exception"]["values"][0]["value"] = value
for key in ("culprit", "transaction", "level", "environment"):
    if (value := os.environ.get(f"GOODSENTRY_LEGACY_{key.upper()}")) is not None:
        body[key] = value
if vector := os.environ.get("GOODSENTRY_LEGACY_FINGERPRINT"):
    body["fingerprint"] = json.loads(vector)
elif fingerprint := os.environ.get("GOODSENTRY_LEGACY_DEFAULT_FINGERPRINT"):
    assert fingerprint == "1"
    body["fingerprint"] = ["{{ default }}"]
if request_url := os.environ.get("GOODSENTRY_LEGACY_REQUEST_URL"):
    body["request"] = {"url": request_url}
    stack = os.environ.get("GOODSENTRY_LEGACY_REQUEST_STACK", "")
    exception = body["exception"]["values"][0]
    if stack == "blank":
        exception["stacktrace"] = {"frames": [{"lineno": 1}]}
    elif stack == "":
        del exception["stacktrace"]
    else:
        assert stack == "framed"
if variables := os.environ.get("GOODSENTRY_LEGACY_FRAME_VARS"):
    body["exception"]["values"][0]["stacktrace"]["frames"][0]["vars"] = json.loads(variables)
if tags := os.environ.get("GOODSENTRY_LEGACY_TAGS"):
    body["tags"] = json.loads(tags)
origin = f"http://127.0.0.1:{dsn.port}"
headers = {
    "Content-Type": "application/json",
    "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}, sentry_client=goodsentry-legacy-fixture/1",
}
encoded = json.dumps(body).encode()
if sys.argv[1:] == ["--gzip"]:
    headers["Content-Encoding"] = "gzip"
    encoded = gzip.compress(encoded)
elif sys.argv[1:]:
    raise SystemExit("Usage: legacy_store.py [--gzip]")
request = Request(f"{origin}/api{dsn.path}/store/", data=encoded, headers=headers)
opener = build_opener(ProxyHandler({}), NoRedirect())
try:
    with opener.open(request, timeout=6) as response:
        assert response.status == 200, f"Unexpected store response HTTP {response.status}"
        assert json.load(response).get("event_id") == event_id, "Store response did not return the fixture event ID"
except HTTPError as error:
    raise SystemExit(f"Legacy store returned HTTP {error.code}")
try:
    with opener.open(request, timeout=6) as response:
        raise AssertionError(f"Legacy store accepted a duplicate with HTTP {response.status}")
except HTTPError as error:
    assert error.code == 422, f"Legacy store duplicate returned HTTP {error.code}"
print(event_id)
