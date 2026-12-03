"""Exercise an archive produced by the pinned reference in the same test stack."""

import json
from pathlib import Path
import sys
from urllib.parse import urlencode
from urllib.request import Request
from uuid import UUID

from session_check import Browser


def fixture_command(organization, project):
    print(f"""
from datetime import UTC, datetime, timedelta
from apps.logs.cold_storage import archive_and_swap_partition
from apps.logs.constants import LogLevel
from apps.logs.models import LogEvent
from django.conf import settings
from django.db import connection
from glitchtip.partition_manager import PartitionManager, UUID7Helper

assert settings.DATABASES["default"]["HOST"] == "postgres"
assert settings.GLITCHTIP_COLD_STORAGE_DIR == "/code/uploads/goodsentry-archive"
day = datetime.now(UTC).replace(hour=0, minute=0, second=0, microsecond=0) - timedelta(days=10)
partition = "logs_logevent_" + day.strftime("%Y%m%d")
manager = PartitionManager()
with connection.cursor() as cursor:
    cursor.execute("SELECT to_regclass(%s)", (partition,))
    assert cursor.fetchone() == (None,)
manager.create_partitions_for_date_range(
    parent_table="logs_logevent", start_date=day, end_date=day + timedelta(days=1),
    partition_interval="DAY", key_type="uuid7",
)
identifier = UUID7Helper.from_datetime(day + timedelta(hours=12, milliseconds=125))
LogEvent.objects.create(
    id=identifier, organization_id={organization}, project_id={project},
    span_id=int.from_bytes(bytes.fromhex("8020304050607080"), signed=True),
    level=LogLevel.WARN, body="Replacement archived detail",
    service="replacement archive", environment="local", host="fixture-host",
    data={{"fixture.completed": True}},
)
assert archive_and_swap_partition(partition)
with connection.cursor() as cursor:
    cursor.execute("SELECT to_regclass(%s)", (partition,))
    assert cursor.fetchone() == (None,)
print("ARCHIVE_LOG_FIXTURE_ID", identifier)
""")


if __name__ == "__main__":
    phase, base, scratch_dir, value = sys.argv[1:]
    scratch = Path(scratch_dir)
    context = json.loads((scratch / "state.json").read_text())["mixed_sdk_envelope"]
    if phase == "prepare":
        fixture_command(int(context["organization"]["id"]), int(context["project"]["id"]))
    else:
        assert phase in {"reference", "candidate", "return"}
        identifier = UUID(value)
        assert identifier.version == 7
        browser = Browser(base)
        route = f"/api/0/organizations/{context['organization']['slug']}/logs/{identifier}/"
        reader = context["scopes"]["event:read"]
        document = browser.document(route, headers=reader)
        params = urlencode({
            "start": "now-30d", "query": "Replacement archived detail",
            "level": "warn", "project": context["project"]["id"], "service": "replacement archive",
        })
        listed = route.rsplit("/", 2)[0] + "/?" + params
        with browser.opener.open(Request(base + listed, headers=reader), timeout=10) as response:
            assert json.load(response) == [document]
            assert response.headers["X-Hits"] == "1"
        browser.request(route, 401)
        browser.request(route, 403, headers=context["scopes"]["project:read"])
        browser.request(route, 404, headers=context["outsider"])
        expected = scratch / "archived-log-detail.json"
        if phase == "reference":
            assert document["body"] == "Replacement archived detail"
            assert document["spanID"] == "8020304050607080"
            assert document["traceID"] is None and document["severityNumber"] is None
            assert document["data"] == {"fixture.completed": True}
            expected.write_text(json.dumps(document))
        else:
            assert document == json.loads(expected.read_text())
        if phase == "candidate":
            print("GoodSentry read pinned Parquet log detail from the same archive volume.")
            print("GoodSentry listed the filtered archive record from the same volume.")
        elif phase == "return":
            print("Returning GlitchTip read the same archived log detail.")
