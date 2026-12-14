"""Compare valid HTTP requests around the configured or default ingestion limits."""
import json
import os
from pathlib import Path
import random
import string
import subprocess
import sys
import time
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener
from uuid import NAMESPACE_URL, uuid5
import zlib

from session_check import Browser, reference_signup

phase, origin, work = sys.argv[1:]
assert phase in ("reference", "candidate", "return")
assert urlsplit(origin).hostname == "127.0.0.1" and origin.startswith("http://127.0.0.1:")
work = Path(work)
catalog = work / "catalog.json"
client = Browser(origin)
defaults = "GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE" not in os.environ
if defaults:
    assert "DATA_UPLOAD_MAX_MEMORY_SIZE" not in os.environ
    wire_limit, decoded_limit = 15 * 1024 * 1024, 5 * 1024 * 1024
    fields = ("decoded",)
else:
    wire_limit = int(os.environ["DATA_UPLOAD_MAX_MEMORY_SIZE"])
    decoded_limit = int(os.environ["GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE"])
    assert (wire_limit, decoded_limit) == (3500, 8192)
    fields = ("wire", "decoded")


def setup():
    owner, _ = reference_signup(origin, "codec-check@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Codec checks"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "ingest"})
    owner.document(f"/api/0/teams/{org}/ingest/projects/", 201, method="POST",
                   payload={"name": "codec-check", "slug": "codec-check", "platform": "go"})
    root = f"/api/0/projects/{org}/codec-check/"
    keys = owner.document(root + "keys/")
    if not keys:
        keys = [owner.document(root + "keys/", 201, method="POST", payload={"name": "Local fixture"})]
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Read local events", "scopes": ["project:read", "event:read"]})["token"]
    return {"org": org, "root": root, "headers": {"Authorization": "Bearer " + token},
            "keys": keys[0]["dsn"], "accepted": {}}


def encode(codec, data):
    if codec in ("br", "zstd"):
        return subprocess.check_output([work / "compress", codec], input=data, timeout=5)
    compressor = zlib.compressobj(wbits=-15 if codec == "raw" else 15)
    return compressor.compress(data) + compressor.flush()


def fixture(route, codec, field, offset, label, event_id):
    if route == "security":
        document = {"csp-report": {"blocked-uri": f"https://{label}.example.test/site.css",
                    "document-uri": "https://app.example.test/", "effective-directive": "style-src",
                    "violated-directive": "style-src", "original-policy": "style-src 'self'",
                    "disposition": "enforce", "status-code": 200}}
    else:
        document = {"event_id": event_id, "platform": "python", "level": "error",
                    "message": label, "fingerprint": [label]}
    document["extra"] = {"fixture": "PADDING"}
    prefix = b""
    if route == "envelope":
        prefix = json.dumps({"event_id": event_id}).encode() + b'\n{"type":"event"}\n'
    template = prefix + json.dumps(document).encode() + b"\n"
    size = len(template) - len(b"PADDING")
    if defaults:
        # Whitespace inside the JSON object counts toward the decoded body
        # without storing a multi-megabyte string in each accepted event.
        data = template[:-2] + b" " * (decoded_limit + offset - len(template)) + template[-2:]
        body = encode(codec, data)
        assert len(data) == decoded_limit + offset and len(body) < wire_limit
        return body
    for seed in range(12):
        rng = random.Random(label + str(seed))
        text = "".join(rng.choices(string.ascii_letters + string.digits, k=7000)).encode()
        if field == "decoded":
            pad = text[:2500] + b" " * (decoded_limit + offset - size - 2500)
            data = template.replace(b"PADDING", pad)
            body = encode(codec, data)
            assert len(data) == decoded_limit + offset and len(body) < wire_limit
            return body
        low, high = 0, len(text)
        while low <= high:
            n = (low + high) // 2
            data = template.replace(b"PADDING", text[:n])
            body = encode(codec, data)
            if len(body) == wire_limit + offset:
                assert len(data) < decoded_limit
                return body
            if len(body) < wire_limit + offset:
                low = n + 1
            else:
                high = n - 1
    raise AssertionError(("cannot size fixture", label))


def submit(route, codec, field, offset):
    label = f"{phase}-{route}-{codec}-{field}-{offset+1}"
    event_id = uuid5(NAMESPACE_URL, "https://example.test/codec/" + label).hex
    body = fixture(route, codec, field, offset, label, event_id)
    url = origin + "/api" + dsn.path + "/" + route + "/"
    if route == "security":
        url = state["keys"]["security"]
        assert url.startswith(origin + "/")
    headers = {"Content-Type": {"security": "application/csp-report", "store": "application/json",
               "envelope": "application/x-sentry-envelope"}[route],
               "Content-Encoding": "deflate" if codec == "raw" else codec,
               "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={dsn.username}, sentry_client=codec-fixture/1"}
    try:
        with client.opener.open(Request(url, data=body, headers=headers), timeout=10) as response:
            status = response.status
    except HTTPError as error:
        status = error.code
    success = 201 if route == "security" else 200
    excess = 413 if field == "wire" or route == "envelope" else 400
    assert status == (success if offset <= 0 else excess), (label, status)
    if offset <= 0:
        state["accepted"][label] = None if route == "security" else event_id
    return status


def read(path):
    return client.document(path, headers=state["headers"])


def verify():
    accepted = state["accepted"]
    for _ in range(50):
        issues = read(state["root"] + "issues/?limit=100")
        if len(issues) >= len(accepted):
            break
        time.sleep(0.2)
    assert len(issues) == len(accepted), (len(issues), len(accepted))
    assert all(int(row["count"]) == 1 for row in issues)
    for marker, event_id in accepted.items():
        matches = [row for row in issues if marker in row["title"]]
        assert len(matches) == 1, ("missing issue", marker)
        row = matches[0]
        detail = read(f"/api/0/organizations/{state['org']}/issues/{row['id']}/events/latest/")
        if event_id is None:
            event_id = accepted[marker] = detail["eventID"]
        assert detail["eventID"] == event_id and marker in detail["title"], marker
    assert len(set(accepted.values())) == len(accepted)
    print(phase, "verified exact issues and event IDs", len(accepted), flush=True)


state = setup() if phase == "reference" else json.loads(catalog.read_text())
dsn = urlsplit(state["keys"]["public"])
assert dsn.hostname == "127.0.0.1" and dsn.port == urlsplit(origin).port
assert read(state["root"] + "keys/")[0]["dsn"]["public"] == state["keys"]["public"]
if phase != "reference":
    verify()
if phase != "return":
    marker = "ordinary-" + phase
    sdk_id = subprocess.check_output([os.environ["GOODSENTRY_BOUNDARY_SDK"]], text=True, timeout=15, env={
        **os.environ, "SENTRY_DSN": state["keys"]["public"], "GOODSENTRY_FIXTURE_TEXT_PROBE": marker,
        "GOODSENTRY_FIXTURE_VERIFY_RECEIPT": "1"}).strip()
    state["accepted"][marker] = sdk_id
    print(phase, "SDK event", sdk_id, flush=True)
    outcomes = {}
    for route in ("envelope", "store", "security"):
        for codec in ("deflate", "raw", "br", "zstd"):
            for field in fields:
                codes = [submit(route, codec, field, offset) for offset in (-1, 0, 1)]
                print(phase, route, codec, field, codes, flush=True)
                outcomes[route + "-" + codec + "-" + field] = codes
    verify()
    for route in ("envelope", "store", "security"):
        print(phase, "at-limit event", route, state["accepted"][f"{phase}-{route}-zstd-{fields[0]}-1"], flush=True)
    if phase == "reference":
        state["outcomes"] = outcomes
    else:
        assert outcomes == state["outcomes"]
    catalog.write_text(json.dumps(state))
