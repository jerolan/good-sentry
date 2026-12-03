start_monitor_checks_target() {
  compose exec -d -T web python3 -c '
from http.server import BaseHTTPRequestHandler, HTTPServer

class Fixture(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/README.txt":
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.end_headers()
        self.wfile.write(b"Monitor fixture is ready.")

    def log_message(self, *_args):
        return

HTTPServer(("127.0.0.1", 18081), Fixture).serve_forever()
'
  for attempt in $(seq 1 20); do
    if compose exec -T web python3 -c 'from urllib.request import urlopen; assert urlopen("http://127.0.0.1:18081/README.txt", timeout=1).status == 200' >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.2
  done
  echo "The disposable monitor responder did not become ready." >&2
  return 1
}
