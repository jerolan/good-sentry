import json
from pathlib import Path
import sys


phase, path, metadata = sys.argv[1:]
state = json.loads(Path(path).read_text())
ids = [int(state[key]["id"]) for key in ("reference", "candidate", "candidate_session", "control")]
assert all(number > 0 for number in ids) and len(set(ids)) == 4
issue = int(state["issue"])
assert issue > 0
if phase == "seed":
    print(f"""from apps.alerts.models import Notification
for rule in {ids}:
    note = Notification.objects.create(project_alert_id=rule, is_sent=True)
    note.issues.add({issue})
    print("ALERT_FIXTURE_NOTIFICATION", rule, note.id)
""")
else:
    notes = {int(rule): int(note) for rule, note in (line.split() for line in Path(metadata).read_text().splitlines())}
    assert set(notes) == set(ids) and all(note > 0 for note in notes.values())
    rows = ",".join(f"({position},{rule},{notes[rule]})" for position, rule in enumerate(ids))
    print(f"""SELECT EXISTS(SELECT 1 FROM alerts_projectalert WHERE id=rule_id)::int,
      (SELECT count(*) FROM alerts_alertrecipient WHERE alert_id=rule_id),
      (SELECT count(*) FROM alerts_notification WHERE project_alert_id=rule_id),
      (SELECT count(*) FROM alerts_notification_issues l JOIN alerts_notification n ON n.id=l.notification_id
        WHERE l.issue_id={issue} AND n.id=note_id AND n.project_alert_id=rule_id),
      (SELECT count(*) FROM alerts_notification_issues WHERE notification_id=note_id)
      FROM (VALUES {rows}) fixture(sequence,rule_id,note_id)
      ORDER BY sequence;
""")
