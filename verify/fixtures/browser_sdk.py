"""Capture two events in Chromium with a pinned official browser SDK."""
from hashlib import sha256
from html import unescape
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import re
import sys
from threading import Thread
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener, urlopen


from chromium import dump_dom


SDK_URL = "https://browser.sentry-cdn.com/11.7.0/bundle.min.js"
SDK_SHA256 = "a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee"
dsn = urlsplit(os.environ["SENTRY_DSN"])
assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and dsn.port
assert dsn.username and dsn.path[1:].isdecimal()
marker, = sys.argv[1:]
assert re.fullmatch(r"[a-z]+", marker)
with urlopen(SDK_URL, timeout=20) as response:
    sdk = response.read(512_000)
assert sha256(sdk).hexdigest() == SDK_SHA256, "Browser SDK bundle digest changed"

fixture = """
let exception;
const errorMessage = "goodsentry browser exception " + %s + " é@exemple.test";
Sentry.init({
  dsn: %s,
  autoSessionTracking: false,
  sendClientReports: false,
  normalizeDepth: 8,
  beforeSend(event) {
    event.contexts.culture = {locale: "es-MX", timezone: "America/Mexico_City", is_24_hour_format: true, test_field: "omit"};
    event.contexts.device = {model: "Example", memory_size: 8192, charging: false, battery_level: 38.5, test_field: "omit"};
    event.contexts.os = {name: "ExampleOS", kernel_version: "1.3", rooted: false, test_field: "omit"};
    event.contexts.runtime = {name: "ExampleRuntime", version: "3.2", raw_description: "sample", test_field: "omit"};
    event.contexts.trace = {
      trace_id: "51acbe209c9a4bf8a00f1c055711daae", span_id: "89f93b4c5031ad27",
      parent_span_id: "c930fd96514a769a", op: "ui.click", origin: "manual",
      exclusive_time: 12.5, client_sample_rate: 0.25,
      tags: event.message ? [["view", "details"]] : {view: "details"}, test_field: "omit"
    };
    event.contexts.secondary = {type: "device", model: "External", online: false, test_field: "omit"};
    event.contexts.upstream = {type: "response", status_code: 204, test_field: "omit"};
    event.contexts.checkout = {type: "flow", test_field: "keep", items: [3, false]};
    if (event.message) {
      event.contexts.replay = {type: "browser", name: "Embedded", version: "1", test_field: "omit"};
      event.contexts.browser.version = 14.2;
      Object.assign(event.contexts.app, {app_build: 702, app_memory: "4096", in_foreground: "false"});
      Object.assign(event.contexts.gpu, {memory_size: "512", max_texture_size: "8192", supports_ray_tracing: 0, supports_compute_shaders: "true"});
      event.contexts.response.status_code = "202";
    }
    if (!exception && event.exception?.values?.some(value => value.value === errorMessage)) {
      exception = event.event_id;
    }
    return event;
  }
});
Sentry.setContext("browser", {name: "Test Browser", version: "14.2", channel: "fixture"});
Sentry.setContext("app", {app_name: "Event Viewer", app_version: "1.3", app_build: "702", app_memory: 4096, in_foreground: false, marker: "local"});
Sentry.setContext("workflow", {name: "checkout", steps: [2, false, {label: "review"}]});
Sentry.setContext("gpu", {name: "Local Adapter", memory_size: 512, max_texture_size: 8192, supports_compute_shaders: true, supports_ray_tracing: false, test_field: "omit"});
Sentry.setContext("state", {state: {page: "summary", items: [3, 8]}, test_field: "omit"});
Sentry.setContext("cloud_resource", {cloud: {region: "local"}, host: {name: "fixture"}, test_field: "omit"});
Sentry.setContext("response", {status_code: 202, test_field: "omit"});
Sentry.setContext("replay", {replay_id: "431ad4e125ce41439958afd53fe17b30", test_field: "omit"});
Sentry.setContext("parity_fixture", {
  step: "browser capture",
  authToken: "fixture-context-marker",
  safe_token: "sample-visible",
  pipeline: [7, true, null, {password: "fixture-nested-marker", label: "é@exemple.test"}],
});
Sentry.addBreadcrumb({
  category: "parity",
  message: "before browser capture é@exemple.test",
  data: { step: 1, pairs: [["csrf", "fixture-pair-marker"], ["route", "sample-route"]] },
});
function captureBrowserFixtureException() {
  throw new Error(errorMessage);
}
const message = Sentry.captureMessage("goodsentry browser message " + %s + " é@exemple.test");
setTimeout(captureBrowserFixtureException, 0);
function finish() {
  if (!exception) {
    setTimeout(finish, 50);
    return;
  }
  Sentry.flush(5000).then(() => {
    document.querySelector("#result").textContent = JSON.stringify({ exception, message });
  });
}
finish();
""" % (json.dumps(marker), json.dumps(os.environ["SENTRY_DSN"]), json.dumps(marker))


class FixturePage(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_GET(self):
        if self.path == "/sdk.js":
            content, mime = sdk, "application/javascript"
        elif self.path == "/fixture.js":
            content, mime = fixture.encode("utf-8"), "application/javascript; charset=utf-8"
        elif self.path == "/":
            content = b'<!doctype html><meta charset="utf-8"><pre id="result"></pre><script src="/sdk.js"></script><script src="/fixture.js"></script>'
            mime = "text/html"
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        self.wfile.write(content)


with ThreadingHTTPServer(("127.0.0.1", 0), FixturePage) as server:
    worker = Thread(target=server.serve_forever, daemon=True)
    worker.start()
    origin = f"http://127.0.0.1:{server.server_port}"
    dom = dump_dom(origin + "/")
    server.shutdown()
    raw = re.search(r'<pre id="result">([^<]+)</pre>', dom)
    assert raw, "Browser fixture produced no SDK event IDs"
    ids = json.loads(unescape(raw.group(1)))
    assert set(ids) == {"exception", "message"}
    assert all(re.fullmatch(r"[0-9a-f]{32}", value) for value in ids.values())

    local = build_opener(ProxyHandler({}))
    envelope = f"http://127.0.0.1:{dsn.port}/api{dsn.path}/envelope/"
    preflight = Request(envelope, method="OPTIONS", headers={
        "Origin": origin,
        "Access-Control-Request-Method": "POST",
        "Access-Control-Request-Headers": "content-type, sentry-trace, baggage",
    })
    with local.open(preflight, timeout=5) as response:
        assert response.status in (200, 204)
        assert response.headers["Access-Control-Allow-Origin"] in ("*", origin)
        assert "POST" in response.headers["Access-Control-Allow-Methods"]
        assert {"content-type", "sentry-trace", "baggage"} <= {
            part.strip().lower() for part in response.headers["Access-Control-Allow-Headers"].split(",")
        }
print(json.dumps(ids))
