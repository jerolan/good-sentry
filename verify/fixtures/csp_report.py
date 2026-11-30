"""Send one browser-shaped CSP report to a disposable loopback reporting URL."""
import json
import os
import re
import sys
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


url = os.environ["CSP_REPORT_URL"]
target = urlsplit(url)
assert target.scheme == "http" and target.hostname == "127.0.0.1" and target.port
assert target.username is None and target.password is None and not target.fragment
assert re.fullmatch(r"/api/[1-9][0-9]*/security/", target.path)
assert re.fullmatch(r"[a-f0-9]{32}", parse_qs(target.query)["glitchtip_key"][0])
marker, = sys.argv[1:]
assert re.fullmatch(r"[a-z]+", marker)
report = {
    "blocked-uri": f"https://{marker}.assets.example.test/theme.css",
    "disposition": "report",
    "document-uri": f"https://app.example.test/csp/{marker}",
    "effective-directive": "style-src-elem",
    "original-policy": "style-src 'self'",
    "status-code": 200,
}
if os.environ.get("GOODSENTRY_CSP_POLICY_FIXTURE") == "1":
    email = "fixturecsp@example.test"
    report["blocked-uri"] += f"?contact={email}"
    report["document-uri"] += f"?contact={email}"
    report["script-sample"] = f"fixture sample {email}"
    report["effective-directive"] = os.environ.get("GOODSENTRY_CSP_POLICY_DIRECTIVE", "style-src-elem")
request = Request(url, data=json.dumps({"csp-report": report}).encode(),
                  headers={"Content-Type": "application/csp-report"})
opener = build_opener(ProxyHandler({}), NoRedirect())
try:
    with opener.open(request, timeout=6) as response:
        assert response.status == 201, f"Unexpected CSP response HTTP {response.status}"
except HTTPError as error:
    raise SystemExit(f"CSP report returned HTTP {error.code}")
