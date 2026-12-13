"""Check captured local webhook requests against public SDK and issue results."""
import json
from pathlib import Path
import sys

phase, origin, scratch, receipts = sys.argv[1:]
catalog = json.loads((Path(scratch) / "catalog.json").read_text())
rows = [json.loads(line) for line in Path(receipts).read_text().splitlines()]
selected = catalog["withIssue"]


def generic(row, app):
    attachment, = row["payload"]["attachments"]
    assert set(row["payload"]) == {"attachments", "text"}
    assert row["payload"]["text"] == f"{app} Test Notification"
    assert set(attachment) == {"text", "title", "title_link"}
    assert attachment["title"] == row["payload"]["text"] and attachment["title_link"] == ""
    assert "disposable-alert-receiver" in attachment["text"]


def with_issue(row, app, issue, fixture, *, independent=False):
    data = row["payload"]
    assert set(data) == {"attachments", "text"}
    assert data["text"] == f"{app} Alert"
    attachment, = data["attachments"]
    expected = {
        "title": issue["title"],
        "title_link": f"{origin}/{catalog['org']}/issues/{issue['id']}",
        "color": "#e52b50",
        "fields": [
            {"title": "Project", "value": selected["name"], "short": True},
            {"title": "Environment", "value": fixture, "short": True},
            {"title": "Server Name", "value": "synthetic-backend", "short": True},
            {"title": "Release", "value": f"alert-receiver@{fixture}", "short": False},
            {"title": "Fixture_tag", "value": fixture, "short": False},
        ],
        "mrkdown_in": ["text"],
    }
    if independent:
        expected["fields"][-1] = {"title": "Independent_tag", "value": "omitted", "short": False}
    if issue["culprit"]:
        expected["text"] = issue["culprit"]
    assert attachment == expected, attachment


batch_paths = ["/unavailable", "/accepted", "/accepted"]
requests = ["/accepted", "/unavailable", "/accepted"] + batch_paths
if phase in ("candidate", "return"):
    requests += ["/accepted", "/unavailable", "/accepted"] + batch_paths
if phase == "return":
    requests += ["/accepted"] + batch_paths
assert [row["path"] for row in rows] == requests
def check_batch(batch, app, issue, label):
    assert [entry["status"] for entry in batch] == [503, 204, 204]
    with_issue(batch[0], app, issue, label)
    with_issue(batch[1], app, issue, label, independent=True)
    assert batch[1] == batch[2]


check_batch(rows[3:6], "GlitchTip", selected["original"], "reference")
if phase in ("candidate", "return"):
    check_batch(rows[9:12], "GoodSentry", selected["replacement"], selected["observedLabel"])
if phase == "return":
    check_batch(rows[13:16], "GlitchTip", selected["replacement"], selected["observedLabel"])
    for before, after in zip(rows[9:12], rows[13:16], strict=True):
        assert before["payload"]["attachments"] == after["payload"]["attachments"]
    print("Matched per-recipient webhook attachments after HTTP 503, skipped email and HTTP 204.")
rows = rows[:3] + rows[6:9] + rows[12:13]
generic(rows[0], "GlitchTip")
generic(rows[1], "GlitchTip")
with_issue(rows[2], "GlitchTip", selected["original"], "reference")
if phase in ("candidate", "return"):
    generic(rows[3], "GoodSentry")
    generic(rows[4], "GoodSentry")
    with_issue(rows[5], "GoodSentry", selected["replacement"], selected["observedLabel"])
    if phase == "candidate":
        print("The local receiver recorded exactly one HTTP 204 and one HTTP 503 test with compatible payload fields.")
if phase == "return":
    with_issue(rows[6], "GlitchTip", selected["replacement"], selected["observedLabel"])
    assert rows[5]["payload"]["attachments"] == rows[6]["payload"]["attachments"]
    print(f"Identical webhook attachments for {len(selected['extra']) + 1} SDK events, label {selected['observedLabel']}.")
print(f"Local receiver verified {phase} manual webhooks, with the latest issue in the selected project and requested fields.")
observed = selected["original" if phase == "reference" else "replacement"]
print(f"Scoped manual webhook SDK occurrence in {phase}: {observed['event']}, issue {observed['id']}.")
