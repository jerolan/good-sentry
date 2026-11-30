"""Send ordinary SDK-shaped requests to a disposable loopback project."""

import json
import os
import re
import subprocess
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4
import zlib


COMPRESSION_FORMATS = {"deflate": ("zlib", "raw"), "br": ("br",), "zstd": ("zstd",)}


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def send_ingest(fixture, transport, marker, encoding=""):
    dsn = urlsplit(fixture["dsn"])
    assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and dsn.port and dsn.username
    assert dsn.path[1:].isdigit() and re.fullmatch(r"[a-z0-9-]+", marker)
    event_id = uuid4().hex
    event = json.dumps({"event_id": event_id, "platform": "go", "message": "local wire " + marker}).encode()
    url = f"http://127.0.0.1:{dsn.port}/api{dsn.path}/{transport}/"
    headers = {"X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}"}
    if transport == "envelope":
        headers["Content-Type"] = "application/x-sentry-envelope"
        payload = (json.dumps({"event_id": event_id}) + "\n" +
                   json.dumps({"type": "event", "length": len(event)}) + "\n").encode() + event + b"\n"
    elif transport == "store":
        headers["Content-Type"] = "application/json"
        payload = event
    else:
        assert transport == "security"
        url = fixture["security_url"]
        target = urlsplit(url)
        assert target.scheme == "http" and target.hostname == "127.0.0.1" and target.port == dsn.port
        assert target.path == f"/api{dsn.path}/security/" and not target.fragment
        headers = {"Content-Type": "application/csp-report"}
        payload = json.dumps({"csp-report": {
            "blocked-uri": f"https://{marker}.assets.example.test/theme.css",
            "document-uri": f"https://app.example.test/csp/{marker}",
            "effective-directive": "style-src-elem", "disposition": "report", "status-code": 200,
            "original-policy": "style-src 'self'",
        }}).encode()
    if encoding in ("zlib", "raw"):
        headers["Content-Encoding"] = "deflate"
        payload = zlib.compress(payload, wbits=15 if encoding == "zlib" else -15)
    elif encoding in ("br", "zstd"):
        headers["Content-Encoding"] = encoding
        payload = subprocess.run([os.environ["GOODSENTRY_COMPRESSION_FIXTURE"], encoding],
                                 input=payload, stdout=subprocess.PIPE, check=True, timeout=5).stdout
    elif encoding:
        codec = encoding.removeprefix("invalid-")
        assert encoding != codec and codec in COMPRESSION_FORMATS
        headers["Content-Encoding"] = codec
        payload = b"incomplete compressed stream"
    client = build_opener(ProxyHandler({}), NoRedirect())
    try:
        response = client.open(Request(url, data=payload, headers=headers), timeout=5)
    except HTTPError as error:
        response = error
    with response:
        return event_id, response.code, response.headers, response.read().decode().strip()
