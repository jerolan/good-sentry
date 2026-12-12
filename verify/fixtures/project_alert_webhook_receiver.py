from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path


receipts = Path("/tmp/goodsentry-alert-receipts.jsonl")


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path not in ("/accepted", "/unavailable"):
            self.send_error(404)
            return
        length = int(self.headers.get("Content-Length", "0"))
        if not 0 < length <= 16384:
            self.send_error(400)
            return
        payload = json.loads(self.rfile.read(length))
        with receipts.open("a", encoding="utf-8") as stream:
            stream.write(json.dumps({"path": self.path, "payload": payload}) + "\n")
        self.send_response(204 if self.path == "/accepted" else 503)
        self.end_headers()

    def log_message(self, *args):
        pass


HTTPServer(("0.0.0.0", 8090), Receiver).serve_forever()
