"""Capture two events in Chromium with a pinned official browser SDK."""
from hashlib import sha256
from html import unescape
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory
from threading import Thread
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener, urlopen


SDK_URL = "https://browser.sentry-cdn.com/11.7.0/bundle.min.js"
SDK_SHA256 = "a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee"
dsn = urlsplit(os.environ["SENTRY_DSN"])
assert dsn.scheme == "http" and dsn.hostname == "127.0.0.1" and dsn.port
assert dsn.username and dsn.path[1:].isdecimal()
marker, = sys.argv[1:]
assert re.fullmatch(r"[a-z]+", marker)
configured = os.environ.get("GOODSENTRY_TEST_CHROMIUM")
cached = sorted((Path.home() / ".cache/ms-playwright").glob(
    "chromium_headless_shell-*/chrome-headless-shell-linux64/chrome-headless-shell"
))
browser = configured or shutil.which("google-chrome") or shutil.which("chromium") or (cached[-1] if cached else None)
assert browser, "Set GOODSENTRY_TEST_CHROMIUM to a Chromium executable"

with urlopen(SDK_URL, timeout=20) as response:
    sdk = response.read(512_000)
assert sha256(sdk).hexdigest() == SDK_SHA256, "Browser SDK bundle digest changed"

fixture = """
let exception;
const errorMessage = "goodsentry browser exception " + %s;
Sentry.init({
  dsn: %s,
  autoSessionTracking: false,
  sendClientReports: false,
  beforeSend(event) {
    if (!exception && event.exception?.values?.some(value => value.value === errorMessage)) {
      exception = event.event_id;
    }
    return event;
  }
});
Sentry.setContext("parity_fixture", { step: "browser capture" });
Sentry.addBreadcrumb({ category: "parity", message: "before browser capture", data: { step: 1 } });
function captureBrowserFixtureException() {
  throw new Error(errorMessage);
}
const message = Sentry.captureMessage("goodsentry browser message " + %s);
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
            content, mime = fixture.encode(), "application/javascript"
        elif self.path == "/":
            content = b'<!doctype html><pre id="result"></pre><script src="/sdk.js"></script><script src="/fixture.js"></script>'
            mime = "text/html"
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        self.wfile.write(content)


with ThreadingHTTPServer(("127.0.0.1", 0), FixturePage) as server, TemporaryDirectory() as profile:
    worker = Thread(target=server.serve_forever, daemon=True)
    worker.start()
    origin = f"http://127.0.0.1:{server.server_port}"
    result = subprocess.run([
        browser, "--headless", "--no-sandbox", "--disable-gpu", "--disable-background-networking",
        "--no-first-run", f"--user-data-dir={profile}", "--dump-dom", "--virtual-time-budget=8000",
        origin + "/",
    ], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, check=True, timeout=30)
    server.shutdown()
    raw = re.search(r'<pre id="result">([^<]+)</pre>', result.stdout)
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
