from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys
import time


mode_path = Path(sys.argv[1])


class UptimeFixture(BaseHTTPRequestHandler):
    def do_HEAD(self):
        if self.check_ping_post():
            return
        if self.path in ("/ping-to-get", "/get-to-ping"):
            self.respond(503, b"")
            return
        if self.path != "/ping":
            self.respond(404, b"")
            return
        mode = mode_path.with_name("ping").read_text().strip()
        if mode == "slow":
            time.sleep(3)
        try:
            # An ordinary error response still shows an HTTP peer is reachable.
            self.respond(503, b"")
        except (BrokenPipeError, ConnectionResetError):
            return

    def do_POST(self):
        if self.headers.get("Content-Length", "0") != "0" or self.headers.get("Transfer-Encoding"):
            self.respond(400, b"Expected an empty request")
            return
        if self.check_ping_post():
            return
        if self.path == "/method-switch":
            self.respond(202, b"Ready from empty POST")
            return
        if self.path == "/post-redirect":
            self.send_response(307)
            self.send_header("Location", "/post-check")
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if self.path != "/post-check":
            self.respond(404, b"not found")
            return
        mode = mode_path.with_name("post").read_text().strip()
        if mode == "healthy":
            self.respond(202, b"Ready from empty POST")
        elif mode == "wrong-body":
            self.respond(202, b"Still warming up")
        else:
            self.respond(503, b"Disposable service unavailable")

    def do_GET(self):
        if self.check_ping_post():
            return
        if self.path == "/get-to-ping":
            if mode_path.with_name("get-to-ping").read_text().strip() == "head-only":
                # A GET after conversion must time out, even if a client ignores its result.
                time.sleep(3)
                return
            self.respond(200, b"Reference GET body")
            return
        if self.path == "/ping-to-get":
            self.respond(200, b"GET conversion ready")
            return
        if self.path in ("/method-switch", "/immediate-recheck"):
            self.respond(200, b"Ready from GET")
            return
        if self.path == "/ping":
            # The HEAD-specific fixture would time out if sent a GET instead.
            time.sleep(3)
            try:
                self.respond(503, b"")
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        if self.path == "/status-page-live":
            if mode_path.with_name("status-page-live").read_text().strip() == "healthy":
                self.respond(200, b"Published HTTP service ready")
            else:
                self.respond(503, b"Published HTTP service unavailable")
            return
        if self.path == "/_fixture/ready":
            self.respond(200, b"ready")
            return
        if self.path == "/redirect":
            self.send_response(302)
            self.send_header("Location", "/health")
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if self.path != "/health":
            self.respond(404, b"not found")
            return
        mode = mode_path.read_text().strip()
        if mode == "healthy":
            self.respond(200, b"Disposable service ready")
        elif mode == "down":
            self.respond(503, b"Disposable service unavailable")
        elif mode == "wrong-body":
            self.respond(200, b"Disposable service warming up")
        elif mode == "slow":
            time.sleep(3)
            try:
                self.respond(200, b"Disposable service ready")
            except (BrokenPipeError, ConnectionResetError):
                return
        else:
            self.respond(503, b"Unrecognized fixture state")

    def check_ping_post(self):
        parts = self.path.split("/")
        if len(parts) != 4 or parts[1] != "ping-post":
            return False
        _, _, side, direction = parts
        if side not in ("reference", "candidate") or direction not in ("to-post", "echoed", "cleared"):
            self.respond(404, b"")
            return True
        converted = mode_path.with_name("ping-post-" + side).read_text().strip() == "converted"
        expected = "POST" if converted == (direction == "to-post") else "HEAD"
        if self.command != expected:
            # Give an obsolete or wrong-method probe time to hit its configured timeout.
            time.sleep(3)
        elif expected == "POST":
            self.respond(202, b"Empty POST conversion ready")
        else:
            self.respond(503, b"")
        return True

    def respond(self, status, body):
        self.send_response(status)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_args):
        return


ThreadingHTTPServer(("127.0.0.1", 18082), UptimeFixture).serve_forever()
