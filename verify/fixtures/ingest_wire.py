"""Send ordinary SDK-shaped requests to a disposable loopback project."""

import base64
import gzip
import json
import os
import random
import re
import subprocess
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4
import zlib


DECODED_LIMIT = int(os.environ.get("GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE") or (5 << 20))
REQUEST_LIMIT = int(os.environ.get("DATA_UPLOAD_MAX_MEMORY_SIZE") or max(15 << 20, DECODED_LIMIT + (1 << 20)))
PLAIN_WIRE_LIMITS = {"envelope": min(DECODED_LIMIT, REQUEST_LIMIT), "store": REQUEST_LIMIT, "security": REQUEST_LIMIT}
GZIP_DECODED_LIMITS = dict.fromkeys(PLAIN_WIRE_LIMITS, DECODED_LIMIT)
COMPRESSION_FORMATS = {"deflate": ("zlib", "raw"), "br": ("br",), "zstd": ("zstd",)}


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def item_header(length):
    return (json.dumps({"type": "event", "length": length}) + "\n").encode()


def size_json(payload, length, encoding):
    assert length >= len(payload)
    if not encoding:
        return payload.ljust(length)
    assert encoding == "gzip" and payload.endswith(b"}")
    prefix = payload[:-1] + b',"fixture_padding":"'
    suffix = b'"}'
    # Alphanumeric sample data keeps the number of wire bytes in the ordinary
    # range for this decoded size and distinguishes the previous input limit.
    available = length - len(prefix) - len(suffix)
    assert available >= 0
    random_bytes = random.Random(2317).randbytes(3 * (available // 4))
    return (prefix + base64.b64encode(random_bytes) + suffix).ljust(length)


def send_ingest(fixture, transport, marker, encoding="", *, body_size=None, extra=None, user=None, request_data=None, client_ip=None):
    dsn = urlsplit(fixture["dsn"])
    assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and dsn.port and dsn.username
    assert dsn.path[1:].isdigit() and re.fullmatch(r"[a-z0-9-]+", marker)
    event_id = uuid4().hex
    document = {"event_id": event_id, "platform": "go", "message": "local wire " + marker}
    if extra is not None:
        document["extra"] = extra
    if user is not None:
        document["user"] = user
    if request_data is not None:
        document["request"] = request_data
    event = json.dumps(document).encode()
    url = f"http://127.0.0.1:{dsn.port}/api{dsn.path}/{transport}/"
    headers = {"X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}"}
    if transport == "envelope":
        headers["Content-Type"] = "application/x-sentry-envelope"
        envelope = (json.dumps({"event_id": event_id}) + "\n").encode()
        if body_size is not None:
            item_bytes = body_size - len(envelope) - 1
            event_size = item_bytes - len(item_header(item_bytes))
            event = size_json(event, event_size, encoding)
        payload = envelope + item_header(len(event)) + event + b"\n"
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
    if client_ip:
        headers["X-Forwarded-For"] = client_ip
    if body_size is not None:
        if transport != "envelope":
            payload = size_json(payload, body_size, encoding)
        assert len(payload) == body_size
    if encoding == "gzip":
        headers["Content-Encoding"] = encoding
        payload = gzip.compress(payload, mtime=0)
        if body_size is not None:
            assert min(2 << 20, body_size // 2) < len(payload) < body_size
    elif encoding in ("zlib", "raw"):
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
        response = client.open(Request(url, data=payload, headers=headers), timeout=15 if body_size is not None else 5)
    except HTTPError as error:
        response = error
    with response:
        return event_id, response.code, response.headers, response.read().decode().strip()
