"""Send a scoped feedback test to a disposable loopback DSN."""
from html import escape
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import re
import sys
from threading import Thread
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4


from chromium import dump_dom


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


mode, event_id, marker = sys.argv[1:]
assert mode in {"legacy", "modern", "embed"}
assert re.fullmatch(r"[a-f0-9]{32}", event_id) and re.fullmatch(r"[a-z]+", marker)
dsn = os.environ["SENTRY_DSN"]
parsed = urlsplit(dsn)
assert parsed.scheme == "http" and parsed.hostname == "127.0.0.1" and parsed.port
assert parsed.username and parsed.path[1:].isdecimal()
origin = f"http://127.0.0.1:{parsed.port}"
http = build_opener(ProxyHandler({}), NoRedirect())
name = "Local Reporter"
email = "reporter@example.com"
comments = f"goodsentry feedback {marker} {mode}"
if mode == "embed":
    url = f"{origin}/api/embed/error-page/?" + urlencode({
        "dsn": dsn, "eventId": event_id, "title": "Test feedback widget",
    })
    with http.open(url, timeout=6) as reply:
        assert reply.headers.get_content_type() == "application/javascript"
        assert b"Test feedback widget" in reply.read()
    page = """<!doctype html><body><script src="%s"></script><script>
        function submitFeedback() {
          const form = document.querySelector("form");
          if (!form) {
            setTimeout(submitFeedback, 25);
            return;
          }
          for (const [key, value] of Object.entries(%s)) form.elements[key].value = value;
          form.querySelector('button[type="submit"]').click();
        }
        submitFeedback();
      </script></body>""" % (escape(url, quote=True), json.dumps(dict(name=name, email=email, comments=comments)))

    class WidgetPage(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            document = page.encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/html")
            self.send_header("Content-Length", str(len(document)))
            self.end_headers()
            self.wfile.write(document)

    with ThreadingHTTPServer(("127.0.0.1", 0), WidgetPage) as server:
        Thread(target=server.serve_forever, daemon=True).start()
        dom = dump_dom(f"http://127.0.0.1:{server.server_port}/")
        server.shutdown()
    assert "Your feedback was sent." in dom or "Your feedback has been sent." in dom, "Feedback widget did not confirm submission"
else:
    if mode == "modern":
        item_type = "feedback"
        item_id = uuid4().hex
        payload = {
            "event_id": item_id,
            "contexts": {"feedback": {
                "message": comments, "name": name, "contact_email": email,
                "associated_event_id": event_id,
            }},
        }
    else:
        item_type = "user_report"
        item_id = event_id
        payload = dict(event_id=event_id, name=name, email=email, comments=comments)
    envelope = "\n".join(json.dumps(part) for part in (
        {"event_id": item_id},
        {"type": item_type},
        payload,
    )).encode()
    with http.open(Request(f"{origin}/api{parsed.path}/envelope/", data=envelope, headers={
        "Content-Type": "application/x-sentry-envelope",
        "X-Sentry-Auth": f"Sentry sentry_key={parsed.username}, sentry_version=7",
    }), timeout=6) as reply:
        assert reply.status == 200, f"Report envelope returned {reply.status}"
