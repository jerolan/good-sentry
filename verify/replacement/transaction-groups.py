import json
import math
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit
from urllib.request import Request

from session_check import Browser, reference_signup

phase, origin, work = sys.argv[1:]
assert phase in ("reference", "published", "candidate", "archived", "return")
assert urlsplit(origin).hostname == "127.0.0.1" and origin.startswith("http://127.0.0.1:")
work = Path(work)
catalog = work / "catalog.json"
client = Browser(origin)


def setup():
    owner, login = reference_signup(origin, "performance-check@example.com")
    org = owner.document("/api/0/organizations/", 201, method="POST", payload={"name": "Performance checks"})["slug"]
    owner.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug": "ingest"})
    owner.document(f"/api/0/teams/{org}/ingest/projects/", 201, method="POST",
                   payload={"name": "performance-check", "slug": "performance-check", "platform": "go"})
    root = f"/api/0/projects/{org}/performance-check/"
    keys = owner.document(root + "keys/")
    if not keys:
        keys = [owner.document(root + "keys/", 201, method="POST", payload={"name": "Local fixture"})]
    extra_names, extra_dsns = {}, []
    if os.getenv("VERIFY_PERFORMANCE_PROJECTS") == "1":
        for slug in ["warehouse", "shipping"]:
            owner.document(f"/api/0/teams/{org}/ingest/projects/", 201, method="POST",
                           payload={"name":slug, "slug":slug, "platform":"go"})
            key_path = f"/api/0/projects/{org}/{slug}/keys/"
            created = owner.document(key_path) or [owner.document(key_path, 201, method="POST", payload={"name":"Fixture"})]
            public = created[0]["dsn"]["public"]
            extra_names[urlsplit(public).path[1:]] = slug
            extra_dsns.append(public)
    token = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Read local events", "scopes": ["project:read", "event:read"]})["token"]
    restricted = owner.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Project only", "scopes": ["project:read"]})["token"]
    outsider, _ = reference_signup(origin, "unrelated-owner@example.com")
    outsider.document("/api/0/organizations/", 201, method="POST", payload={"name": "Other organization"})
    foreign = outsider.document("/api/0/api-tokens/", 201, method="POST", payload={
        "label": "Other owner", "scopes": ["event:read"]})["token"]
    org_id = owner.document("/api/0/organizations/")[0]["id"]
    stats = {}
    if os.getenv("VERIFY_TRANSACTION_VOLUME") == "1":
        for name, account in (("stats", owner), ("outsider", outsider)):
            grant = account.document("/api/0/api-tokens/", 201, method="POST", payload={
                "label": "Read hourly volume", "scopes": ["org:read"]})
            stats[name] = {"Authorization": "Bearer " + grant["token"]}
    return {**stats, "extra_names":extra_names, "extra_dsns":extra_dsns, "login": login, "org": org, "org_id": org_id, "foreign": {"Authorization": "Bearer " + foreign},
            "limited": {"Authorization": "Bearer " + restricted}, "root": root, "headers": {"Authorization": "Bearer " + token},
            "keys": keys[0]["dsn"]}


state = setup() if phase == "reference" else json.loads(catalog.read_text())
headers = state["headers"]
dsn = state["keys"]["public"]
assert client.document(state["root"] + "keys/", headers=headers)[0]["dsn"]["public"] == dsn
project = int(urlsplit(dsn).path[1:])
root = f"/api/0/organizations/{state['org']}/transaction-groups/"


def check_volume(expected):
    from datetime import datetime, timedelta, timezone
    from urllib.parse import urlencode

    now = datetime.now(timezone.utc)
    lower = now.replace(minute=0, second=0, microsecond=0) - timedelta(hours=3)
    query = dict(category="transaction", field="sum(quantity)", project=project,
                 start=lower.isoformat(), end=now.isoformat())
    path = f"/api/0/organizations/{state['org']}/stats_v2/?"

    def series(**changes):
        parameters = query | changes
        document = client.document(path + urlencode(parameters), headers=state["stats"])
        assert len(document["groups"]) == 1
        values = document["groups"][0]["series"][parameters["field"]]
        assert len(values) == len(document["intervals"])
        return values

    hourly = series()
    assert len(hourly) == 5 and hourly[0] is None and hourly[-1] is None
    assert sum(value or 0 for value in hourly) == expected
    assert series(field="sum(times_seen)") == hourly
    assert series(category="error") == [None] * 5
    assert series(interval="1d") == [None]
    minute = series(interval="1m")
    assert len(minute) == 241
    assert sum(value or 0 for value in minute) == expected * 60
    client.request(path + urlencode(query), 401)
    client.request(path + urlencode(query), 403, headers=state["limited"])
    client.request(path + urlencode(query), 404, headers=state["outsider"])
    client.request(path + urlencode(query | {"project": 999999}), 404, headers=state["stats"])
    print("Volume", phase, "hourly", expected, "scopes and series verified", flush=True)

    for interval, days in (("1h", 42), ("1m", 1), ("1d", 1001)):
        boundary = now - timedelta(days=days)
        allowed = series(interval=interval, start=(boundary + timedelta(seconds=1)).isoformat())
        denied = query | {"interval": interval, "start": boundary.isoformat()}
        client.request(path + urlencode(denied), 422, headers=state["stats"])
        print("Volume", phase, interval, len(allowed), "boundary verified", flush=True)


def read(path):
    return client.document(path, headers=headers)


def emit_unix(total):
    from http.client import HTTPConnection
    from uuid import uuid4

    key = urlsplit(dsn).username
    assert key
    for index, method in enumerate(["GET", "POST", "GET" if total == 3 else "PUT"]):
        event_id = uuid4().hex
        start = int(time.time()) - 5 + index + 0.125
        trace = uuid4().hex
        event = {
            "event_id": event_id, "transaction": "/items/{id}", "type": "transaction",
            "request": {"method": method, "url": "http://127.0.0.1/items/42"},
            "start_timestamp": start, "timestamp": start + (120 - 40 * index) / 1000,
            "contexts": {"trace": {"op": "http.server", "trace_id": trace, "span_id": uuid4().hex[:16],
                                   "status": "internal_error" if index == 1 else "ok"}},
            "spans": [{"op": op, "description": "fixture " + op, "trace_id": trace, "span_id": uuid4().hex[:16],
                       "start_timestamp": start + n / 100, "timestamp": start + n / 100 + 0.008}
                      for n, op in enumerate(("cache.get", "app.render"))],
        }
        data = b"\n".join(json.dumps(part).encode() for part in ({"event_id": event_id}, {"type": "transaction"}, event))
        connection = HTTPConnection("127.0.0.1", urlsplit(origin).port, timeout=10)
        try:
            connection.request("POST", f"/api/{project}/envelope/", data, {
                "Content-Type": "application/x-sentry-envelope", "X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={key}"})
            response = connection.getresponse()
            print(phase, "Unix transaction", method, event_id, response.status, flush=True)
            assert response.status in (200, 202)
        finally:
            connection.close()


def emit(total):
    if os.getenv("VERIFY_UNIX_TRANSACTIONS") == "1":
        emit_unix(total)
    else:
        output = subprocess.check_output([os.environ["GOODSENTRY_TRANSACTION_SDK"]], text=True, timeout=25,
                                         env={**os.environ, "SENTRY_DSN": dsn,
                                              "GOODSENTRY_TRANSACTION_VARIANT": "initial" if total == 3 or (total == 9 and os.getenv("VERIFY_PERFORMANCE_PROJECTS") == "1") else "continue"})
        print(phase, "SDK transactions", output.splitlines(), flush=True)
        expected_counts = [9, 8, 7] if total == 3 and os.getenv("VERIFY_REPEATED_SPANS") == "1" else [2, 2, 2]
        if total == 3 and os.getenv("VERIFY_OTHER_OPERATIONS") == "1":
            expected_counts = [7, 2, 2]
        assert [int(line.split()[-1]) for line in output.splitlines()] == expected_counts
    for _ in range(60):
        records = read(root)
        if sum(row["count"] for row in records) == total and all(
                row["p50"] is not None and row["p95"] is not None for row in records):
            break
        time.sleep(0.5)
    assert sum(r["count"] for r in records) == total, (phase, records)
    return records


def catalog_pages(url):
    pages = []
    for _ in range(8):
        assert url.startswith(origin + root)
        with client.opener.open(Request(url, headers=headers), timeout=5) as reply:
            batch = [row["id"] for row in json.load(reply)]
            link = reply.headers["Link"]
        urls = dict((rel, target) for target, rel in re.findall(r'<([^>]+)>; rel="(next|previous)"; results="true"', link))
        pages.append((batch, urls))
        if "next" not in urls:
            return pages
        url = urls["next"]
    raise AssertionError("cursor did not terminate")


def compare_catalog(resume):
    for order in ("-created", "created"):
        expected = [row["id"] for row in read(root + "?sort=" + order)]
        pages = catalog_pages(origin + root + "?sort=" + order + "&limit=2")
        actual = [item for batch, _ in pages for item in batch]
        print(phase, order, "complete", expected, "paged", actual, flush=True)
        if phase == "candidate":
            assert actual == expected and len(set(actual)) == len(expected)
            for index in range(1, len(pages)):
                prior = pages[index][1]["previous"]
                assert prior.startswith(origin + root)
                assert [r["id"] for r in read(prior.removeprefix(origin))] == pages[index-1][0]
        if resume:
            seen, cursor = state["cursors"][order]
            combined = seen + [item for batch, _ in catalog_pages(cursor) for item in batch]
            print(phase, order, "continued", combined, flush=True)
            if phase == "candidate":
                assert sorted(combined) == sorted(expected), (combined, expected)
        else:
            state.setdefault("cursors", {})[order] = [pages[0][0], pages[0][1]["next"]]
    if not resume:
        catalog.write_text(json.dumps(state))
    print(phase, "checked creation cursors", flush=True)


if os.getenv("VERIFY_PERFORMANCE_PROJECTS") == "1":
    if phase == "reference":
        state["projects"] = {str(project): "performance-check", **state["extra_names"]}
        for extra in state["extra_dsns"]:
            subprocess.run([os.environ["GOODSENTRY_TRANSACTION_SDK"]], timeout=25, check=True,
                           env={**os.environ, "SENTRY_DSN": extra, "GOODSENTRY_TRANSACTION_VARIANT": "initial"})
    else:
        if os.getenv("VERIFY_PERFORMANCE_TIES") == "1":
            compare_catalog(True)
        received = read(root + "?sort=-created")
        print(phase, "catalog IDs before and after", [row["id"] for row in state["records"]],
              [row["id"] for row in received], flush=True)
        previous = {row["id"]: row for row in state["records"]}
        assert len(received) == len(previous) == len(state["records"])
        for row in received:
            assert row == previous[row["id"]], (row, previous[row["id"]])
    groups = emit({"reference":9, "candidate":12, "return":15}[phase])
    assert {str(row["project"]) for row in groups} == set(state["projects"])
    state["records"] = read(root + "?sort=-created")
    catalog.write_text(json.dumps(state))
    if os.getenv("VERIFY_PERFORMANCE_TIES") == "1":
        compare_catalog(False)
    print(phase, "verified three project catalog", flush=True)
    sys.exit(0)

if os.getenv("VERIFY_CUSTOM_OP") == "1":
    prior = state.get("custom", {})
    assert {row["op"]: row for row in read(root)} == prior
    step = {"reference": 1, "candidate": 2, "return": 3}[phase]
    records = emit(3 * step)
    by_op = {row["op"]: row for row in records}
    expected = {"queue.process": (step, 120, 0), "catalog.refresh": (step, 80, step), "db": (1, 40, 0)}
    if step > 1:
        expected["worker.compact"] = (step - 1, 40, 0)
    assert len(records) == len(expected) and expected.keys() == by_op.keys(), records
    for op, metrics in expected.items():
        row = by_op[op]
        assert row["transaction"] == "catalog" and row["project"] == project and row["method"] == ""
        assert (row["count"], row["avgDuration"], row["errorCount"]) == metrics
        assert read(root + str(row["id"]) + "/") == row
        if op in prior:
            assert row["id"] == prior[op]["id"]
    state["custom"] = by_op
    catalog.write_text(json.dumps(state))
    print(phase, "verified custom operations", {op: r["id"] for op, r in by_op.items()}, flush=True)
    sys.exit(0)

if os.getenv("VERIFY_BROWSER_TIMING") == "1":
    from urllib.request import urlopen
    bundle = work / "tracing.js"
    if phase == "reference":
        with urlopen("https://browser.sentry-cdn.com/11.7.0/bundle.tracing.min.js", timeout=20) as response:
            bundle.write_bytes(response.read(512000))
    previous = state.get("operations", {})
    assert {r["op"]: r for r in read(root)} == previous
    script = Path(__file__).with_name("browser-timing.mjs")
    stream = json.loads(subprocess.check_output(["node", script, origin, bundle, "stream"], text=True, timeout=30,
                                                env={**os.environ, "SENTRY_DSN": dsn}))
    print(phase, "browser stream", stream, flush=True)
    assert len(set(stream)) == 3
    assert {r["op"]: r for r in read(root)} == previous
    sent = subprocess.check_output(["node", script, origin, bundle], text=True, timeout=30,
                                   env={**os.environ, "SENTRY_DSN": dsn})
    print(phase, "browser transactions", sent.strip(), flush=True)
    step = {"reference": 1, "candidate": 2, "return": 3}[phase]
    for _ in range(40):
        groups = read(root)
        if sum(r["count"] for r in groups) == step * 3:
            break
        time.sleep(0.5)
    print(phase, "browser timing", groups, flush=True)
    by_op = {r["op"]: r for r in groups}
    assert len(groups) == 2
    for op, count in (("pageload", step), ("navigation", step * 2)):
        row = by_op[op]
        assert row["project"] == project and row["transaction"] == "/catalog"
        assert row["count"] == count and row["errorCount"] == 0 and row["avgDuration"] > 0
        assert row["p50"] > 0 and row["p95"] >= row["p50"]
        if op in previous:
            assert previous[op]["id"] == row["id"]
        assert read(root + str(row["id"]) + "/") == row
    state["operations"] = by_op
    catalog.write_text(json.dumps(state))
    print(phase, "verified browser timing", flush=True)
    sys.exit(0)

if os.getenv("VERIFY_HTTP_TRANSACTIONS") == "1":
    previous = state.get("methods", {})
    assert {r["method"]: r for r in read(root)} == previous
    step = {"reference": 0, "candidate": 1, "return": 2}[phase]
    groups = emit(3 * (step + 1))
    print(phase, "HTTP groups", groups, flush=True)
    methods = {r["method"]: r for r in groups}
    expected = {"GET": (2 + step, (160 + step * 120) / (2 + step), 0), "POST": (1 + step, 80, 1 + step)}
    if step:
        expected["PUT"] = (step, 40, 0)
    assert len(groups) == len(expected) and methods.keys() == expected.keys()
    assert len(set(r["id"] for r in groups)) == len(groups)
    for method, (count, mean, failed) in expected.items():
        row = methods[method]
        assert row["project"] == project and row["transaction"] == "/items/{id}" and row["op"] == "http.server"
        assert row["count"] == count and row["errorCount"] == failed and math.isclose(row["avgDuration"], mean, abs_tol=0.01)
        if method in previous:
            assert row["id"] == previous[method]["id"]
        detail = root + str(row["id"]) + "/"
        assert read(detail) == row
        client.request(detail, 401)
        client.request(detail, 403, headers=state["limited"])
    assert client.document(root, headers=state["foreign"]) == []
    state["methods"] = methods
    catalog.write_text(json.dumps(state))
    print(phase, "verified HTTP methods", flush=True)
    sys.exit(0)

if phase == "reference":
    assert read(root) == []
    records = emit(3)
    print("Observed groups", records, flush=True)
    assert len(records) == 2
    assert [(r["transaction"], r["count"], r["avgDuration"], r["errorCount"], r["errorRate"]) for r in records] == [
        ("checkout", 2, 100, 1, 50), ("inventory", 1, 40, 0, 0)]
    assert all(r["project"] == project and r["op"] == "task" for r in records)
    state["records"] = records
    catalog.write_text(json.dumps(state))
else:
    received = read(root)
    assert received == state["records"], (phase, received, state["records"])
print(phase, "read transaction groups", flush=True)
if os.getenv("VERIFY_TRANSACTION_VOLUME") == "1":
    check_volume(6 if phase == "return" else 3)

records = state["records"]
numeric = root.replace(state["org"], str(state["org_id"]))
assert read(numeric) == records
for row in records:
    for prefix in (root, numeric):
        assert read(prefix + str(row["id"]) + "/") == row
if os.getenv("VERIFY_LATE_SPANS") == "1":
    for row in records:
        path = root + str(row["id"]) + "/spans/"
        count = {"checkout": 2, "inventory": 1, "fulfillment": 2}[row["transaction"]]
        expected = [{"op": op, "description": "fixture " + op, "count": count, "avgDuration": 8,
                     "p95Duration": 8, "totalTime": count * 8} for op in ("app.render", "cache.get")]
        if phase == "reference":
            assert read(path) == []
            continue
        for _ in range(30 if phase == "archived" else 1):
            actual = sorted(read(path), key=lambda span: span["op"])
            if actual == expected:
                break
            time.sleep(1)
        assert actual == expected, (phase, row["transaction"], actual, expected)
        print(phase, "visible", row["transaction"], count * 2, "spans", flush=True)
    if phase in ("published", "archived"):
        sys.exit(0)
elif os.getenv("VERIFY_SPAN_PUBLICATION") == "1":
    for row in records:
        path = root + str(row["id"]) + "/spans/"
        count = row["count"]
        expected = [{"op": op, "description": "fixture " + op, "count": count, "avgDuration": 8,
                     "p95Duration": 8, "totalTime": count * 8} for op in ("app.render", "cache.get")]
        if os.getenv("VERIFY_SPAN_SQL") == "1":
            expected[1].update(op="db.sql.query", description="SELECT label FROM catalog WHERE price > %s AND category = %s AND id IN (%s)")
        if os.getenv("VERIFY_SPAN_PATHS") == "1":
            expected[1].update(op="http.client", description="/catalog/%s/items")
        if phase in ("reference", "candidate"):
            assert read(path) == []
            continue
        for _ in range(45 if phase == "archived" else 1):
            actual = sorted(read(path), key=lambda span: span["op"])
            if actual == expected:
                break
            time.sleep(1)
        assert actual == expected, (phase, row["transaction"], actual, expected)
        print(phase, "published", row["transaction"], count * 2, "spans", flush=True)
    if phase == "archived":
        sys.exit(0)
elif os.getenv("VERIFY_REPEATED_SPANS") == "1":
    path = root.replace("transaction-groups/", "n-plus-one/")
    patterns = read(path)
    print(phase, "repeated spans", patterns, flush=True)
    if phase == "reference":
        assert patterns == []
    else:
        checkout = {"transactionName": "checkout", "op": "db.query", "description": "product lookup",
                    "totalSpans": 13, "transactionCount": 2, "spansPerTxn": 6.5, "avgDuration": 2, "totalTime": 26}
        inventory = {**checkout, "transactionName": "inventory", "totalSpans": 5, "transactionCount": 1,
                     "spansPerTxn": 5, "totalTime": 10}
        assert patterns == [checkout]
        for suffix, expected in [
            ("?op=db.q", patterns), ("?op=cache", []), ("?threshold=6.5", []),
            ("?threshold=6.49", patterns), ("?threshold=4.99", [checkout, inventory]),
            ("?threshold=4&limit=1", patterns), ("?limit=0", []),
            ("?project=0", []), (f"?project=0&project={project}", patterns),
            ("?end=2000-01-01T00:00:00Z", []), ("?start=now-1d", patterns),
        ]:
            assert read(path + suffix) == expected, (phase, suffix)
        assert read(path.replace(state["org"], str(state["org_id"]))) == patterns
        client.request(path, 401)
        client.request(path, 403, headers=state["limited"])
        assert client.document(path, headers=state["foreign"]) == []
        for suffix in ("?threshold=invalid", "?project=bad", "?limit=abc"):
            client.request(path + suffix, 422, headers=headers)
        print(phase, "verified repeated spans", flush=True)
        if phase == "published":
            sys.exit(0)
elif os.getenv("VERIFY_OTHER_OPERATIONS") == "1":
    checkout = next(row for row in records if row["transaction"] == "checkout")
    spans = read(root + str(checkout["id"]) + "/spans/")
    expected = {"app.render": 22, "cache.get": 16, "job.finish": 5, "job.write": 4,
                "job.map": 3, "job.read": 2, "job.prepare": 1}
    assert [(row["op"], row["totalTime"]) for row in spans] == (
        [] if phase == "reference" else list(expected.items()))
    print(phase, "verified operation totals", len(spans), flush=True)
    if phase == "published":
        sys.exit(0)
elif os.getenv("VERIFY_SPAN_GROUPS") == "1":
    groups_path = root.replace("transaction-groups/", "span-groups/")
    groups = read(groups_path)
    print(phase, "organization span groups", groups, flush=True)
    if phase == "reference":
        assert groups == []
    else:
        cache = {"op": "cache.get", "description": "fixture cache.get", "count": 4,
                 "avgDuration": 8, "p95Duration": 8, "totalTime": 32}
        render = {"op": "app.render", "description": "fixture app.render", "count": 2,
                  "avgDuration": 11, "p95Duration": 12, "totalTime": 22}
        assert groups == [cache, render]
        for suffix, expected in [
            ("?op=cache", [cache]), ("?op=app.", [render]), ("?op=missing", []),
            ("?project=0", []), (f"?project=0&project={project}", groups),
            ("?end=2000-01-01T00:00:00Z", []), ("?start=now-1d", groups),
            ("?limit=1", [cache]), ("?limit=0", []),
            ("?sort=total_time", groups[::-1]), ("?sort=-total_time", groups),
            ("?sort=avg_duration", groups), ("?sort=-avg_duration", groups[::-1]),
            ("?sort=count", groups[::-1]), ("?sort=-count", groups),
        ]:
            assert read(groups_path + suffix) == expected, (phase, suffix)
        assert read(groups_path.replace(state["org"], str(state["org_id"]))) == groups
        client.request(groups_path, 401)
        client.request(groups_path, 403, headers=state["limited"])
        assert client.document(groups_path, headers=state["foreign"]) == []
        for suffix in ("?sort=invalid", "?project=bad", "?limit=abc"):
            client.request(groups_path + suffix, 422, headers=headers)
        print(phase, "verified organization span groups", flush=True)
        if phase == "published":
            sys.exit(0)
elif os.getenv("VERIFY_ARCHIVED_SPANS") == "1":
    for row in records:
        large = os.getenv("VERIFY_LARGE_DAY") == "1" and row["transaction"] == "checkout"
        path = root + str(row["id"]) + "/spans/"
        if os.getenv("VERIFY_TRANSACTION_TREND") == "1":
            trend_path = path.removesuffix("spans/") + "trend/"
            trend = read(trend_path)
            print(phase, row["transaction"], "trend", trend, flush=True)
            rollup = os.getenv("VERIFY_SPAN_ROLLUP") == "1"
            if phase == "reference" or (rollup and phase == "published"):
                assert trend == []
            if phase == ("candidate" if rollup else "published"):
                if rollup:
                    for _ in range(75):
                        trend = read(trend_path)
                        if len(trend) == (2 if row["transaction"] == "checkout" and os.getenv("VERIFY_FLAT_SPANS") != "1" else 1):
                            break
                        time.sleep(1)
                    print(phase, row["transaction"], "consolidated", trend, flush=True)
                assert len(trend) == (2 if row["transaction"] == "checkout" and os.getenv("VERIFY_FLAT_SPANS") != "1" else 1)
                dates = [point["date"] for point in trend]
                assert dates == sorted(set(dates))
                for point in trend:
                    assert point["date"].endswith("T00:00:00")
                    hourly_only = os.getenv("VERIFY_MIXED_DAY") != "1"
                    samples = 100002 if large and hourly_only and point == trend[0] else 2
                    assert point == {"date": point["date"], "count": samples, "transactionCount": samples,
                                     "avgDuration": 8, "totalTime": 8 * samples}
                state.setdefault("trends", {})[row["transaction"]] = trend
                catalog.write_text(json.dumps(state))
            if phase in ("candidate","return"):
                assert trend == state["trends"].get(row["transaction"], [])
            assert read(trend_path + "?end=2000-01-01T00:00:00Z") == []
            assert read(trend_path + "?start=now-1d") == trend[-1:]
            assert read(trend_path + "?start=now-1h") == []
            assert read(trend_path.replace(root, numeric)) == trend
            client.request(trend_path, 401)
            client.request(trend_path, 403, headers=state["limited"])
            assert client.document(trend_path, headers=state["foreign"]) == []
        spans = read(path)
        print(phase, row["transaction"], "spans", spans, flush=True)
        count = {"checkout": 2, "inventory": 1}.get(row["transaction"], 0)
        expected = [{"op": op, "description": "fixture " + op, "count": count,
                     "avgDuration": 8, "p95Duration": 8, "totalTime": 8 * count}
                    for op in ("app.render", "cache.get")] if count and phase != "reference" else []
        if large and phase != "reference":
            expected[1].update(count=100002, totalTime=800016)
        assert sorted(spans, key=lambda item: item["op"]) == expected
        assert read(path + "?end=2000-01-01T00:00:00Z") == []
        assert sorted(read(path + "?start=now-3d"), key=lambda item: item["op"]) == expected
        client.request(path, 401)
        client.request(path, 403, headers=state["limited"])
        assert client.document(path, headers=state["foreign"]) == []
    assert read(root + "999999/spans/") == []
    if os.getenv("VERIFY_TRANSACTION_TREND") == "1":
        assert read(root + "999999/trend/") == []
        print(phase, "verified daily trends", flush=True)
    print(phase, "verified span breakdown", flush=True)
    if phase == "published":
        sys.exit(0)

if phase != "return":
    for suffix, expected in [
        ("?sort=avg_duration", records[::-1]), ("?sort=count", records[::-1]),
        ("?sort=-count", records), ("?sort=-avg_duration", records),
        ("?query=CHECK", records[:1]), ("?query=missing", []),
        ("?project=0", []), (f"?project=0&project={project}", records),
        ("?start=now-1d", records), ("?end=2000-01-01T00:00:00Z", []),
    ]:
        assert read(root + suffix) == expected, (phase, suffix)
    for order in ("created", "-created"):
        ordered = read(root + "?sort=" + order)
        assert sorted(ordered, key=lambda r: r["id"]) == sorted(records, key=lambda r: r["id"])
    for path in (root, root + str(records[0]["id"]) + "/"):
        client.request(path, 401)
        client.request(path, 403, headers=state["limited"])
        other = path.replace(state["org"], "other-organization")
        if path == root:
            assert read(other) == []
            assert client.document(path, headers=state["foreign"]) == []
        else:
            client.request(other, 404, headers=headers)
            client.request(path, 404, headers=state["foreign"])
    client.request(root + "999999/", 404, headers=headers)
    client.request(root + "?sort=bad", 422, headers=headers)
    client.request(root + "?project=bad", 422, headers=headers)


    def page(uri, relation):
        assert uri.startswith(origin + root)
        with client.opener.open(Request(uri, headers=headers), timeout=5) as response:
            assert response.headers["X-Hits"] == "2"
            link = response.headers["Link"]
            url = re.search(r'<([^>]+)>; rel="' + relation + r'"', link)
            assert url
            return json.load(response), url[1]


    for order in ("-avg_duration", "-count"):
        first, next_url = page(origin + root + "?limit=1&sort=" + order, "next")
        second, prior = page(next_url, "previous")
        assert first == records[:1] and second == records[1:]
        assert read(prior.removeprefix(origin)) == first
        if order in state:
            assert read(state[order].removeprefix(origin)) == second
        state[order] = next_url
    catalog.write_text(json.dumps(state))
    print(phase, "verified complete transaction documents, filters, permissions and pagination", flush=True)

if phase != "reference":
    returned = phase == "return"
    previous = {row["transaction"]: row for row in records}
    records = emit(9 if returned else 6)
    current = {row["transaction"]: row for row in records}
    assert len(records) == 3 and current["inventory"] == previous["inventory"]
    for name, old in previous.items():
        assert current[name]["id"] == old["id"] and current[name]["firstSeen"] == old["firstSeen"]
    low, medium, high = 37.96759705027372, 73.46867149807107, 114.08491857558582
    for name, count, errors, rate, avg, median, tail in [
        ("checkout", 4 if returned else 3, 1, 25 if returned else 33.33, 110 if returned else 320 / 3, high, high),
        ("fulfillment", 4 if returned else 2, 2 if returned else 1, 50, 60, low, medium),
    ]:
        row = current[name]
        print(phase, name, row, flush=True)
        assert row["project"] == project and row["op"] == "task" and row["method"] == ""
        assert (row["count"], row["errorCount"], row["errorRate"]) == (count, errors, rate)
        for field, value in [("avgDuration", avg), ("p50", median), ("p95", tail)]:
            assert math.isclose(row[field], value), (field, row[field], value)
        assert read(root + str(row["id"]) + "/") == row
    state["records"] = records
    catalog.write_text(json.dumps(state))
    print(phase, "verified continued transaction aggregates", flush=True)

    if os.getenv("VERIFY_TRANSACTION_VOLUME") == "1":
        check_volume(9 if returned else 6)
