"""Generate the pinned fixture command for one already ingested SDK error."""

from uuid import UUID
import sys

event_id = UUID(sys.argv[1])
older_event_id = str(UUID(sys.argv[2])) if len(sys.argv) == 3 else None
print(f"""
import json
import os
from urllib.parse import urlsplit
from datetime import UTC, datetime, timedelta
from uuid import UUID
from apps.issue_events.cold_storage import archive_and_swap_partition
from apps.issue_events.models import Issue, IssueEvent, IssueIndex
from django.conf import settings
from django.db import connection
from glitchtip.partition_manager import PartitionManager, UUID7Helper

assert urlsplit(os.environ["GLITCHTIP_DOMAIN"]).hostname == "127.0.0.1"
assert settings.DATABASES["default"]["HOST"] == "postgres"
assert settings.GLITCHTIP_COLD_STORAGE_DIR == "/code/uploads/goodsentry-archive"
event = IssueEvent.objects.get(event_id=UUID("{event_id}"), issue__project__slug="synthetic-backend")
assert "synthetic backend exception" in event.title
older_event_id = {older_event_id!r}
expected_count = 2 if older_event_id else 1
assert IssueEvent.objects.filter(issue_id=event.issue_id, organization_id=event.organization_id).count() == expected_count
day = datetime.now(UTC).replace(hour=0, minute=0, second=0, microsecond=0) - timedelta(days=10)
partition = "issue_events_issueevent_" + day.strftime("%Y%m%d")
with connection.cursor() as cursor:
    cursor.execute("SELECT to_regclass(%s)", (partition,))
    assert cursor.fetchone() == (None,)
PartitionManager().create_partitions_for_date_range(
    parent_table="issue_events_issueevent", start_date=day, end_date=day + timedelta(days=1),
    partition_interval="DAY", key_type="uuid7",
)
older_server_id = None
if older_event_id:
    earlier = day + timedelta(hours=12, milliseconds=125)
    older_server_id = UUID7Helper.from_datetime(earlier)
    assert IssueEvent.objects.filter(event_id=UUID(older_event_id), issue_id=event.issue_id,
                                     organization_id=event.organization_id).update(
        id=older_server_id, timestamp=earlier,
    ) == 1
received = day + timedelta(hours=12, milliseconds=325 if older_event_id else 125)
identifier = UUID7Helper.from_datetime(received)
assert IssueEvent.objects.filter(id=event.id, organization_id=event.organization_id).update(
    id=identifier, timestamp=received,
) == 1
assert IssueIndex.objects.filter(issue_id=event.issue_id, organization_id=event.organization_id).update(
    last_seen=received,
) == 1
assert Issue.objects.filter(id=event.issue_id).update(first_seen=received) == 1
assert archive_and_swap_partition(partition)
assert not IssueEvent.objects.filter(id=identifier, organization_id=event.organization_id).exists()
print("ARCHIVE_PROOF " + json.dumps({{"issue": str(event.issue_id), "sdkEvent": event.event_id.hex,
                                   "serverEvent": identifier.hex, "day": day.strftime("%Y%m%d"),
                                   "olderServerEvent": older_server_id.hex if older_server_id else None,
                                   "olderSDKEvent": UUID(older_event_id).hex if older_event_id else None}}))
""")
