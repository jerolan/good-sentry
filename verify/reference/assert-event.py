#!/usr/bin/env python3
"""Check an SDK occurrence through GlitchTip's authenticated public event API."""
import argparse
import json
import os
import re
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url", help="Reference URL printed by reference.sh")
    parser.add_argument("organization")
    parser.add_argument("project")
    parser.add_argument("event_id")
    args = parser.parse_args()

    try:
        url = urlsplit(args.url)
        if (url.scheme != "http" or url.hostname != "127.0.0.1" or not url.port
                or url.username is not None or url.path not in ("", "/")
                or url.query or url.fragment):
            raise ValueError
    except ValueError:
        parser.error("url must be an explicit HTTP 127.0.0.1 address with a port")
    if any(not re.fullmatch(r"[a-zA-Z0-9_-]+", slug)
           for slug in (args.organization, args.project)):
        parser.error("organization and project must be slugs")
    if not re.fullmatch(r"[0-9a-f]{32}", args.event_id):
        parser.error("event_id must be the SDK event ID (32 lower-case hex characters)")
    token = os.environ.get("GLITCHTIP_AUTH_TOKEN")
    if not token:
        parser.error("set GLITCHTIP_AUTH_TOKEN to a disposable token with project:read")

    path = f"/api/0/projects/{args.organization}/{args.project}/events/{args.event_id}/"
    request = Request(
        f"http://{url.netloc}{path}", headers={"Authorization": f"Bearer {token}"}
    )
    opener = build_opener(ProxyHandler({}), NoRedirect())
    for attempt in range(30):
        try:
            with opener.open(request, timeout=2) as response:
                event = json.load(response)
            break
        except HTTPError as error:
            if error.code != 404:
                sys.exit(f"Authenticated event read returned HTTP {error.code}")
            if attempt == 29:
                sys.exit(f"Expected event not visible after 30 attempts: {path}")
            time.sleep(1)
        except URLError as error:
            sys.exit(f"Authenticated event read failed: {error.reason}")

    message = "goodsentry reference: synthetic backend exception"
    if event.get("eventID") != args.event_id:
        sys.exit("Retrieved occurrence does not match the SDK event ID")

    for entry in event.get("entries", []):
        if entry.get("type") != "exception":
            continue
        for exception in entry["data"]["values"]:
            if exception.get("value") != message:
                continue
            for frame in (exception.get("stacktrace") or {}).get("frames", []):
                if frame.get("function", "").split(".")[-1] != "captureSyntheticException":
                    continue
                print(json.dumps({
                    "endpoint": path,
                    "issue_id": event.get("groupID"),
                    "event_id": event["eventID"],
                    "message": message,
                    "frame": frame["function"],
                }, sort_keys=True))
                return

    sys.exit("Occurrence did not contain the expected exception message and named stack frame")


if __name__ == "__main__":
    main()
