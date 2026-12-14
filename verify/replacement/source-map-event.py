"""Capture or read back a local Debug-ID browser event on the original DSN."""
from argparse import ArgumentParser
from hashlib import sha256
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener, urlopen
import json
import re
import sys
import time

from chromium import dump_dom

parser = ArgumentParser(description=__doc__)
parser.add_argument("work", type=Path)
parser.add_argument("origin")
parser.add_argument("phase", choices=("reference", "candidate", "return"))
parser.add_argument("--release", default="source-map-bundle")
parser.add_argument("--message", default="local browser source map")
args = parser.parse_args()
work, origin, phase = args.work, args.origin, args.phase
assert urlsplit(origin).scheme == "http"
state = json.loads((work / "sdk.json").read_text())
dsn = urlsplit(state["dsn"])
assert dsn.hostname == urlsplit(origin).hostname == "127.0.0.1"
assert dsn.port == urlsplit(origin).port
sdk = work / "browser-sdk.js"
if not sdk.exists():
    with urlopen("https://browser.sentry-cdn.com/11.7.0/bundle.min.js", timeout=20) as response:
        sdk.write_bytes(response.read(512_000))
assert sha256(sdk.read_bytes()).hexdigest() == "a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee"
init = """
Sentry.init({dsn: %s, release: %s, autoSessionTracking: false, sendClientReports: false});
try {
  sourceMapFailure();
} catch (error) {
  const id = Sentry.captureException(error);
  Sentry.flush(5000).then(() => { document.querySelector("#result").textContent = id; });
}
""" % (json.dumps(state["dsn"]), json.dumps(args.release))
routes = {
    "/": (b'<!doctype html><pre id="result"></pre><script src="/sdk.js"></script><script src="/app.min.js"></script><script src="/init.js"></script>', "text/html"),
    "/sdk.js": (sdk.read_bytes(), "application/javascript"),
    "/app.min.js": ((work / "browser/dist/app.min.js").read_bytes(), "application/javascript"),
    "/init.js": (init.encode(), "application/javascript"),
}
class FixturePage(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path not in routes:
            self.send_error(404)
            return
        body, content_type = routes[self.path]
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

local = build_opener(ProxyHandler({}))
def get(path):
    request = Request(origin + path, headers={"Authorization": f"Bearer {state['token']}"})
    with local.open(request, timeout=5) as response:
        return json.load(response)

if phase == "return":
    ids = [json.loads((work / f"browser-{side}.log").read_text())["event"] for side in ("reference", "candidate")]
else:
    with ThreadingHTTPServer(("127.0.0.1", 0), FixturePage) as server:
        worker = Thread(target=server.serve_forever, daemon=True)
        worker.start()
        dom = dump_dom(f"http://127.0.0.1:{server.server_port}/")
        server.shutdown()
    ids = [re.search(r'<pre id="result">([0-9a-f]{32})</pre>', dom)[1]]
for event_id in ids:
    endpoint = "/api/0/projects/" + state["org"] + "/synthetic-backend/events/" + event_id + "/"
    for attempt in range(25):
        try:
            event = get(endpoint)
            break
        except HTTPError as error:
            if error.code != 404 or attempt == 24:
                raise
            time.sleep(1)
    assert event.get("platform") == "javascript", (phase, event_id, event.get("platform"))
    exception, = [entry["data"]["values"][0] for entry in event["entries"] if entry["type"] == "exception"]
    assert exception["value"] == args.message, exception["value"]
    frames = [{k: frame.get(k) for k in ("filename", "function", "lineNo", "colNo", "absPath")} for frame in exception["stacktrace"]["frames"]]
    frame, = [frame for frame in frames if (frame["filename"] or "").endswith(("app.min.js", "src/original.ts")) or (frame["absPath"] or "").endswith(("app.min.js", "src/original.ts"))]

    assert frame["filename"].endswith("src/original.ts") and frame["lineNo"] == 4 and frame["colNo"] == 9, frames
    mapped, = [row for row in exception["stacktrace"]["frames"] if row.get("filename") == frame["filename"]]
    lines = mapped.get("context")
    expected = (work / "browser/src/original.ts").read_text().splitlines()
    assert lines == [[i, text] for i, text in enumerate(expected, 1)], (phase, event_id, lines)
    print(phase, "verified source context", event_id, len(lines), file=sys.stderr)
    raw_frame, = [item for item in exception["raw_stacktrace"]["frames"] if item.get("abs_path", item.get("filename", "")).endswith("/app.min.js")]
    assert raw_frame["lineno"] == 3 and raw_frame["colno"] == 59, raw_frame
    assert frame["function"] == "sourceMapFailure", (phase, event_id, frame["function"])
    assert raw_frame["function"] == "e", (phase, event_id, raw_frame["function"])
    try:
        get(endpoint.replace("/synthetic-backend/", "/control/"))
    except HTTPError as error:
        assert error.code == 404
    else:
        raise AssertionError("event appeared in control project")
    print(json.dumps({"event": event_id, "location": frame}, sort_keys=True))
