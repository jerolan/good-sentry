"""Check exactly one webhook payload per configured destination for this notification."""
import json
import os
from pathlib import Path
import sys

phase, base, scratch, path, code = sys.argv[1:]
root = Path(scratch)
state = json.loads((root / "catalog.json").read_text())
batch = os.environ["GOODSENTRY_AUTOMATIC_ALERT_BATCH"] == "enabled"
expected = {path: int(code)}
if batch:
    expected = {"/unavailable": 503, "/accepted": 204}
assert len(state["rule"]["alertRecipients"]) == len(expected)


def receipts(name):
    return [json.loads(line) for line in (root / name).read_text().splitlines()]


def verify(rows, issue, app):
    assert len(rows) == len(expected)
    assert {row["path"]: row["status"] for row in rows} == expected
    environments = set()
    for row in rows:
        assert row["payload"]["text"] == f"{app} Alert"
        attachment, = row["payload"]["attachments"]
        assert attachment["title"] == issue["title"]
        assert attachment["title_link"] == f"{base}/{state['org']}/issues/{issue['id']}"
        fields = attachment["fields"]
        environment, = [field["value"] for field in fields if field["title"] == "Environment"]
        environments.add(environment)
        if batch:
            custom = [(field["title"], field["value"]) for field in fields
                      if field["title"] in ("Primary_tag", "Secondary_tag")]
            assert custom == ([("Primary_tag", "alpha")] if row["path"] == "/unavailable"
                              else [("Secondary_tag", "beta")])
    environment, = environments
    return environment


original = receipts("receipts.jsonl")
reference = verify(original, state["old"], "GlitchTip")
assert reference == ("other-environment" if "expired" in state else "local-alert-evaluation")
ident, sent, issue = (root / "notifications.tsv").read_text().strip().split("|")
assert int(ident) > 0 and sent == "t" and int(issue) == state["old"]["id"]
if phase == "reference":
    print(f"Reference attachment environment: {reference}.")
    print(f"Pinned reference delivered and persisted notification {ident} for issue {issue}.")
else:
    assert phase == "candidate"
    rows = receipts("observed.jsonl")
    assert rows[:len(original)] == original
    assert verify(rows[len(original):], state["new"], "GoodSentry") == reference
    print(f"Matching automatic attachment environment: {reference}.")
    print("The controlled receiver captured exactly one automatic candidate notification with the original issue URL.")
if batch:
    print(f"{phase} delivered once to each webhook with its own issue fields, HTTP 503 and 204.")
