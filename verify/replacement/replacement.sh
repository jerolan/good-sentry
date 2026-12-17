#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd -- "$here/../.." && pwd)"
reference="$root/verify/reference/reference.sh"
maintenance=false
if [[ "${1:-}" == --partition-maintenance ]]; then
  maintenance=true
  shift
fi
[[ $# -le 1 ]] || { echo "Usage: $0 [--partition-maintenance] [PRIVATE_SUBNET]" >&2; exit 2; }

python3 -B "$here/test_heartbeat_observation.py"
scratch="$(mktemp -d /tmp/goodsentry-replacement.XXXXXXXXXXXX)"
run=""
source "$here/direct-start.sh"
archive_json="$scratch/archived-error-json"
mkdir "$archive_json"
alert_catalog="$scratch/alert-catalog"
mkdir "$alert_catalog"
alert_create="$scratch/alert-create"
mkdir "$alert_create"
alert_edit="$scratch/alert-edit"
mkdir "$alert_edit"
alert_delete="$scratch/alert-delete"
mkdir "$alert_delete"
export REPLACEMENT_UPTIME_ACTOR_DIR="$scratch/uptime-actors"
mkdir "$REPLACEMENT_UPTIME_ACTOR_DIR"
responder="$here/active-http-get-responder.py"
target_state="$scratch/active-http-mode"
mkdir -p "$target_state"
printf 'healthy\n' >"$target_state/mode"
probe_target=""
export GOODSENTRY_ENABLE_HTTP_UPTIME=true
export GOODSENTRY_HTTP_UPTIME_LOOPBACK_ORIGIN=http://127.0.0.1:18082
export REFERENCE_ENABLE_SIGNUP=True
export GLITCHTIP_ENABLE_DUCKDB=true
export GLITCHTIP_UPTIME_ALLOW_PRIVATE_IPS=true
source "$here/monitor-checks-history-target.sh"
source "$here/active-http-get-target.sh"
export GLITCHTIP_COLD_STORAGE_DIR=/code/uploads/goodsentry-archive
export GLITCHTIP_PII_SCRUB_DEFAULT='{"enabled":true,"scrub_emails":true,"safe_keys":["safe_token"]}'
export CANDIDATE_IMAGE="goodsentry-replacement:${scratch##*.}"
export REPLACEMENT_SMTP_FIXTURE="$here/smtp_fixture.py"
compose() {
  local project="goodsentry-ref-${run##*.}"
  local files=(-f "$root/verify/reference/compose.yaml" -f "$here/compose.yaml")
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${project,,}" "${files[@]}" "$@"
}
verify_project_alert_delete_history() {
  local actual
  actual="$(python3 -B "$here/project-alert-delete-history.py" query     "$alert_delete/catalog.json" "$alert_delete/notifications.tsv" |
    compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 | paste -sd,)"
  [[ "$actual" == "$1" ]]
}
cleanup() {
  status=$?
  trap - EXIT
  rm -f -- "$REPLACEMENT_UPTIME_ACTOR_DIR/origin" "$REPLACEMENT_UPTIME_ACTOR_DIR/owner.cookies" \
    "$REPLACEMENT_UPTIME_ACTOR_DIR/outsider.cookies" || status=1
  rmdir -- "$REPLACEMENT_UPTIME_ACTOR_DIR" || status=1
  stop_active_http_target || status=1
  if [[ -n "$run" ]]; then
    if (( status != 0 )); then
      compose ps >&2 || true
      compose logs --no-color candidate >&2 || true
    fi
    compose rm --stop --force candidate smtp >/dev/null 2>&1 || true
    bash "$reference" stop "$run" || { (( status != 0 )) || status=1; }
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/transaction" "$scratch/otlp-logs" "$scratch/compress" "$scratch/start.log" "$scratch/fixture" "$scratch/state.json" "$scratch/heartbeat-detail.json" "$scratch/heartbeat-create.json" "$scratch/heartbeat-checkin.json" "$scratch/heartbeat-overdue.json" "$scratch/status-page-read.json" "$scratch/status-page-create.json" "$scratch/status-page-catalog.json" "$scratch/status-page-settings.json" "$scratch/monitor-checks-history.json" "$scratch/archived-log-detail.json" "$scratch/mfa-password" "$scratch/mfa-seed" "$scratch/deploy-member-password" "$scratch/recovery-fixture" "$scratch/linked-removal-fixture"
  rm -f -- "$scratch/active-http-get.json" "$scratch/http-get-create.json" "$scratch/monitor-catalog.json" "$scratch/monitor-text-sorts.json" "$scratch/monitor-bigint.json" "$scratch/monitor-update.json" "$scratch/ping-monitor.json" "$scratch/monitor-removal.json" "$target_state/mode" "$target_state/next" "$target_state/ping" "$target_state/ping-next" "$scratch/post-monitor.json" "$target_state/post" "$target_state/post-next" "$scratch/monitor-method-switch.json" "$scratch/monitor-recheck.json" "$scratch/ping-to-get.json" "$scratch/get-to-ping.json" "$target_state/get-to-ping" "$scratch/ping-post.json" "$target_state/ping-post-reference" "$target_state/ping-post-candidate" "$scratch/status-page-live.json" "$target_state/status-page-live" "$scratch/tcp-port.json"
  rm -f -- "$archive_json/state.json" "$archive_json/proof.json" "$archive_json/archived.json" "$archive_json/new.json" "$archive_json/archived-detail.json" "$archive_json/hot-contexts.json"
  rmdir -- "$archive_json"
  rm -f -- "$alert_catalog/catalog.json"
  rmdir -- "$alert_catalog"
  rm -f -- "$alert_create/catalog.json"
  rmdir -- "$alert_create"
  rm -f -- "$alert_edit/catalog.json"
  rmdir -- "$alert_edit"
  rm -f -- "$alert_delete/catalog.json" "$alert_delete/notifications.tsv"
  rmdir -- "$alert_delete"
  rmdir -- "$target_state" "$scratch"
  exit "$status"
}
trap cleanup EXIT

if bash "$reference" start "$@" >"$scratch/start.log" 2>&1; then
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
else
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
  tail -n 20 "$scratch/start.log" >&2
  exit 1
fi
url="$(bash "$reference" info "$run")"
docker build -t "$CANDIDATE_IMAGE" "$root"
docker image inspect "$CANDIDATE_IMAGE" --format 'GoodSentry candidate {{.Id}}'
(cd "$root/verify/reference/fixture" && GOWORK=off go build -mod=readonly -trimpath -o "$scratch/fixture" .)
export GOODSENTRY_COMPRESSION_FIXTURE="$scratch/compress"
(cd "$root" && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_COMPRESSION_FIXTURE" ./verify/fixtures/compress)
export GOODSENTRY_OTLP_LOG_FIXTURE="$scratch/otlp-logs"
(cd "$root" && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_OTLP_LOG_FIXTURE" ./verify/fixtures/otlp-logs)
db_container="$(compose ps -q postgres)"
[[ -n "$db_container" ]]

check() {
  python3 -B "$here/check.py" "$1" "$url" "$run" "$scratch"
}

source "$here/schema-check.sh"
source "$here/heartbeat-checkin-storage.sh"
if "$maintenance"; then
  source "$here/project-partitions.sh"
  (cd "$root/verify/reference/fixture" && GOWORK=off go build -mod=readonly -trimpath -o "$scratch/transaction" ./transaction)
  check maintenance-seed
  compose stop -t 30 web
  record_cutover_schema
  start_candidate
  check maintenance-ready
  verify_cutover_schema
  verify_project_partitions '8|0|8'
  echo "Waiting for the first hourly partition maintenance cycle."
  sleep 3600
  for attempt in {1..60}; do
    if (verify_heartbeat_partitions) >/dev/null; then break; fi
    sleep 2
  done
  verify_heartbeat_partitions
  previous_week_attached="$(compose exec -T postgres psql -X -qAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQLLOGWEEK'
SELECT EXISTS (
    SELECT 1
    FROM pg_inherits
    WHERE inhparent = 'projects_logprojecthourlystatistic'::regclass
      AND inhrelid = to_regclass('projects_logprojecthourlystatistic_' ||
          to_char(date_trunc('week', CURRENT_TIMESTAMP AT TIME ZONE 'UTC') - interval '7 days', 'YYYYMMDD'))
);
SQLLOGWEEK
)"
  [[ "$previous_week_attached" == t ]]
  echo "GoodSentry attached the previous weekly log statistics range before the return."
  for attempt in {1..30}; do
    if verify_project_partitions '8|2|10'; then break; fi
    sleep 1
  done
  verify_project_partitions '8|2|10'
  check maintenance-write
  stop_candidate
  [[ "$(compose ps -q postgres)" == "$db_container" ]]
  compose up -d --no-deps web
  check maintenance-return
  exit 0
fi

openssl rand -hex 24 > "$scratch/mfa-password"
openssl rand -hex 24 > "$scratch/deploy-member-password"
python3 - "$scratch/mfa-password" "$scratch/mfa-seed" "$scratch/deploy-member-password" "$scratch/recovery-fixture" "$scratch/linked-removal-fixture" <<'PYSETUP' | compose exec -T web ./manage.py shell >/dev/null
import json
from base64 import b32encode
from pathlib import Path
from secrets import token_bytes, token_hex
import sys

password = Path(sys.argv[1]).read_text().strip()
print("from django.contrib.auth import get_user_model")
print("from allauth.mfa.models import Authenticator")
print("from allauth.account.models import EmailAddress")
seed = b32encode(token_bytes(20)).decode()
Path(sys.argv[2]).write_text(seed)
print("user = get_user_model().objects.create_user('scoped-mfa@example.com', " + repr(password) + ")")
print("Authenticator.objects.create(user=user, type='totp', data={'secret': " + repr(seed) + "})")
print("EmailAddress.objects.create(user=user, email='scoped-mfa-alias@example.com', verified=True)")
recovery = {"email": "scoped-recovery@example.com", "password": token_hex(24),
            "codes": [token_hex(8) for _ in range(3)]}
Path(sys.argv[4]).write_text(json.dumps(recovery))
print(f"recovery_user = get_user_model().objects.create_user({recovery['email']!r}, {recovery['password']!r})")
print("Authenticator.objects.create(user=recovery_user, type='totp', data={'secret': "
      + repr(b32encode(token_bytes(20)).decode()) + "})")
print("Authenticator.objects.create(user=recovery_user, type='recovery_codes', data={'migrated_codes': "
      + repr(recovery["codes"]) + "})")
linked_removal = {
    label: {"email": f"linked-removal-{label}@example.com", "password": token_hex(24)}
    for label in ("reference", "candidate")
}
Path(sys.argv[5]).write_text(json.dumps(linked_removal))
for credentials in linked_removal.values():
    print(f"get_user_model().objects.create_user({credentials['email']!r}, {credentials['password']!r})")
member_password = Path(sys.argv[3]).read_text().strip()
print("release_member = get_user_model().objects.create_user('deployment-member@example.com', " + repr(member_password) + ")")
print("""
from datetime import datetime, timezone
from apps.organizations_ext.models import Organization, OrganizationUser
from apps.releases.models import Release
from apps.files.models import File
from apps.sourcecode.models import DebugSymbolBundle
from apps.projects.models import Project
from apps.teams.models import Team

# Historical fixture rows with an equal creation timestamp, only on the disposable reference.
operator = get_user_model().objects.get(email="reference@example.com")
catalog = Organization.objects.create(name="Tied Catalog", slug="tied-catalog")
OrganizationUser.objects.create(organization=catalog, user=operator, role=3)
OrganizationUser.objects.create(organization=catalog, user=release_member, role=0)
for slug, role in (("comment-member", 0), ("comment-manager", 2)):
    group = Organization.objects.create(name=slug, slug=slug)
    OrganizationUser.objects.create(organization=group, user=operator, role=role)
    OrganizationUser.objects.create(organization=group, user=release_member, role=3)

team_link_org = Organization.objects.create(name="Team Link Role", slug="team-link-role")
OrganizationUser.objects.create(organization=team_link_org, user=operator, role=3)
OrganizationUser.objects.create(organization=team_link_org, user=release_member, role=1)

# A deleted project whose background cleanup has not yet removed the team link.
waiting_team = Team.objects.create(organization=team_link_org, slug="catalog-awaits-cleanup")
waiting_team.members.add(OrganizationUser.objects.get(organization=team_link_org, user=operator))
waiting_project = Project.objects.create(
    organization=team_link_org, slug="catalog-awaits-cleanup", name="Catalog Awaits Cleanup", is_deleted=True,
)
waiting_team.projects.add(waiting_project)

portal_team_role = Organization.objects.create(name="Portal Team Role", slug="portal-team-role")
OrganizationUser.objects.create(organization=portal_team_role, user=operator, role=1)
portal_role_team = Team.objects.create(organization=portal_team_role, slug="portal-role-linked")
Team.objects.create(organization=portal_team_role, slug="portal-role-available")
portal_role_project = Project.objects.create(
    organization=portal_team_role, slug="portal-role-project", name="Portal Role Project",
)
portal_role_team.projects.add(portal_role_project)

portal_delete_role = Organization.objects.create(name="Portal Delete Role", slug="portal-delete-role")
OrganizationUser.objects.create(organization=portal_delete_role, user=operator, role=0)
portal_delete_team = Team.objects.create(organization=portal_delete_role, slug="portal-delete-role-team")
portal_delete_project = Project.objects.create(
    organization=portal_delete_role, slug="portal-delete-role-project", name="Portal Delete Role Project",
)
portal_delete_team.projects.add(portal_delete_project)

Release.objects.bulk_create([
    Release(organization=catalog, version=f"tied-catalog@{index:03d}") for index in range(205)
])
Release.objects.filter(organization=catalog).update(created=datetime(2026, 11, 30, 7, 0, tzinfo=timezone.utc))
Release.objects.filter(organization=catalog, version="tied-catalog@002").update(commit_count=3, data={
    "commits": [
        {"id": "legacy-absent"},
        {"id": "legacy-null", "message": None, "authorName": None, "authorEmail": None},
        {"id": "legacy-alias", "date_created": "2025-01-01T00:00:00Z",
         "author_name": "Legacy Author", "author_email": "legacy-author@example.test"},
    ],
})
protected_release = Release.objects.get(organization=catalog, version="tied-catalog@003")
artifact = File.objects.create(name="release-only-fixture.js", type="source_map")
DebugSymbolBundle.objects.create(organization=catalog, release=protected_release, file=artifact)

""")
PYSETUP

check reference
python3 -B "$here/heartbeat-detail.py" seed "$url" "$scratch/heartbeat-detail.json"
python3 -B "$here/heartbeat-create.py" reference "$url" "$scratch/heartbeat-create.json" "$scratch/fixture"
python3 -B "$here/heartbeat-checkin.py" reference "$url" "$scratch/heartbeat-checkin.json"
verify_heartbeat_storage 2 1
python3 -B "$here/heartbeat-overdue.py" reference "$url" "$scratch/heartbeat-overdue.json"
python3 -B "$here/status-page-read.py" reference "$url" "$scratch/status-page-read.json" "$run"
python3 -B "$here/status-page-create.py" reference "$url" "$scratch/status-page-create.json"
python3 -B "$here/status-page-catalog.py" reference "$url" "$scratch/status-page-catalog.json" "$run"
python3 -B "$here/status-page-settings.py" reference "$url" "$scratch/status-page-settings.json" "$run"
start_monitor_checks_target
python3 -B "$here/monitor-checks-history.py" reference "$url" "$scratch/monitor-checks-history.json"
start_active_http_target web
python3 -B "$here/active-http-get.py" reference "$url" "$scratch/active-http-get.json" "$target_state/mode"
python3 -B "$here/http-get-create.py" reference "$url" "$scratch/http-get-create.json"
python3 -B "$here/monitor-catalog.py" reference "$url" "$scratch/monitor-catalog.json" "$db_container"
python3 -B "$here/monitor-text-sorts.py" reference "$url" "$scratch/monitor-text-sorts.json"
python3 -B "$here/monitor-bigint.py" reference "$url" "$scratch/monitor-bigint.json" "$run" "$db_container"
python3 -B "$here/monitor-update.py" reference "$url" "$scratch/monitor-update.json"
python3 -B "$here/ping-monitor.py" reference "$url" "$scratch/ping-monitor.json" "$target_state/ping"
python3 -B "$here/post-monitor.py" reference "$url" "$scratch/post-monitor.json" "$target_state/post"
python3 -B "$here/switch-monitor-method.py" reference "$url" "$scratch/monitor-method-switch.json"
python3 -B "$here/monitor-recheck.py" reference "$url" "$scratch/monitor-recheck.json"
python3 -B "$here/ping-to-get.py" reference "$url" "$scratch/ping-to-get.json"
python3 -B "$here/get-to-ping.py" reference "$url" "$scratch/get-to-ping.json" "$target_state/get-to-ping" "$scratch/ping-to-get.json"
python3 -B "$here/ping-post-conversion.py" reference "$url" "$scratch/ping-post.json" "$target_state" "$scratch/ping-to-get.json"
python3 -B "$here/monitor-removal.py" reference "$url" "$scratch/monitor-removal.json" "$run" "$db_container"
python3 -B "$here/status-page-live.py" reference "$url" "$scratch/status-page-live.json" "$run" "$target_state/status-page-live" "$scratch/status-page-create.json"
verify_active_http_statistics "$scratch/active-http-get.json"

archive_command="$(python3 -B "$here/archive-log-detail.py" prepare "$url" "$scratch" "")"
archived_log="$(compose exec -T web ./manage.py shell -c "$archive_command" | sed -n 's/^ARCHIVE_LOG_FIXTURE_ID //p')"
[[ "$archived_log" =~ ^[0-9a-f-]{36}$ ]]
python3 -B "$here/archive-log-detail.py" reference "$url" "$scratch" "$archived_log"
read -r archived_event_id older_archived_event_id < <(python3 -B "$here/archived-error-json.py" prepare "$url" "$archive_json" "$scratch/fixture")
[[ "$archived_event_id" =~ ^[0-9a-f]{32}$ && "$older_archived_event_id" =~ ^[0-9a-f]{32}$ ]]
python3 -B "$here/issue-archive-fixture.py" "$archived_event_id" "$older_archived_event_id" |
  compose exec -T web ./manage.py shell | sed -n 's/^ARCHIVE_PROOF //p' >"$archive_json/proof.json"
python3 -B "$here/archived-error-json.py" reference "$url" "$archive_json" "$scratch/fixture"
python3 -B "$here/alert-rule-catalog.py" reference "$url" "$alert_catalog"
python3 -B "$here/alert-rule-create.py" reference "$url" "$alert_create"
python3 -B "$here/alert-rule-edit.py" reference "$url" "$alert_edit"
python3 -B "$here/project-alert-delete.py" seed "$url" "$alert_delete" "$scratch/fixture"
python3 -B "$here/project-alert-delete-history.py" seed "$alert_delete/catalog.json" "$alert_delete/notifications.tsv" |
  compose exec -T web ./manage.py shell | sed -n 's/^ALERT_FIXTURE_NOTIFICATION //p' >"$alert_delete/notifications.tsv"
verify_project_alert_delete_history '1|1|1|1|1,1|1|1|1|1,1|1|1|1|1,1|1|1|1|1'
python3 -B "$here/project-alert-delete.py" reference "$url" "$alert_delete"
verify_project_alert_delete_history '0|0|0|0|0,1|1|1|1|1,1|1|1|1|1,1|1|1|1|1'

verify_tcp_port_target reference web "$scratch/tcp-port.json" "$scratch/ping-to-get.json"
stop_active_http_target
compose stop -t 30 web
[[ -z "$(compose ps -q web)" ]]
compose up -d --wait --no-deps smtp
record_cutover_schema
start_candidate
start_active_http_target candidate
check candidate
python3 -B "$here/heartbeat-detail.py" candidate "$url" "$scratch/heartbeat-detail.json"
python3 -B "$here/heartbeat-create.py" candidate "$url" "$scratch/heartbeat-create.json" "$scratch/fixture"
python3 -B "$here/heartbeat-checkin.py" candidate "$url" "$scratch/heartbeat-checkin.json"
verify_heartbeat_storage 6 2
python3 -B "$here/heartbeat-overdue.py" candidate "$url" "$scratch/heartbeat-overdue.json"
python3 -B "$here/status-page-read.py" candidate "$url" "$scratch/status-page-read.json" "$run"
python3 -B "$here/status-page-create.py" candidate "$url" "$scratch/status-page-create.json"
python3 -B "$here/status-page-catalog.py" candidate "$url" "$scratch/status-page-catalog.json" "$run"
python3 -B "$here/status-page-settings.py" candidate "$url" "$scratch/status-page-settings.json" "$run" "$db_container"
python3 -B "$here/monitor-checks-history.py" candidate "$url" "$scratch/monitor-checks-history.json"
python3 -B "$here/active-http-get.py" candidate "$url" "$scratch/active-http-get.json" "$target_state/mode"
python3 -B "$here/http-get-create.py" candidate "$url" "$scratch/http-get-create.json"
python3 -B "$here/monitor-catalog.py" candidate "$url" "$scratch/monitor-catalog.json" "$db_container"
python3 -B "$here/monitor-text-sorts.py" candidate "$url" "$scratch/monitor-text-sorts.json"
python3 -B "$here/monitor-bigint.py" candidate "$url" "$scratch/monitor-bigint.json" "$run" "$db_container"
python3 -B "$here/monitor-update.py" candidate "$url" "$scratch/monitor-update.json"
python3 -B "$here/ping-monitor.py" candidate "$url" "$scratch/ping-monitor.json" "$target_state/ping"
python3 -B "$here/post-monitor.py" candidate "$url" "$scratch/post-monitor.json" "$target_state/post"
python3 -B "$here/switch-monitor-method.py" candidate "$url" "$scratch/monitor-method-switch.json"
python3 -B "$here/monitor-recheck.py" candidate "$url" "$scratch/monitor-recheck.json"
python3 -B "$here/ping-to-get.py" candidate "$url" "$scratch/ping-to-get.json"
python3 -B "$here/get-to-ping.py" candidate "$url" "$scratch/get-to-ping.json" "$target_state/get-to-ping" "$scratch/ping-to-get.json"
python3 -B "$here/ping-post-conversion.py" candidate "$url" "$scratch/ping-post.json" "$target_state" "$scratch/ping-to-get.json"
python3 -B "$here/monitor-removal.py" candidate "$url" "$scratch/monitor-removal.json" "$run" "$db_container"
python3 -B "$here/status-page-live.py" candidate "$url" "$scratch/status-page-live.json" "$run" "$target_state/status-page-live" "$scratch/status-page-create.json"
verify_active_http_statistics "$scratch/active-http-get.json"
python3 -B "$here/archive-log-detail.py" candidate "$url" "$scratch" "$archived_log"
python3 -B "$here/archived-error-json.py" candidate "$url" "$archive_json" "$scratch/fixture"
python3 -B "$here/alert-rule-catalog.py" candidate "$url" "$alert_catalog"
python3 -B "$here/alert-rule-create.py" candidate "$url" "$alert_create"
python3 -B "$here/alert-rule-edit.py" candidate "$url" "$alert_edit"
python3 -B "$here/project-alert-delete.py" candidate "$url" "$alert_delete"
verify_project_alert_delete_history '0|0|0|0|0,0|0|0|0|0,0|0|0|0|0,1|1|1|1|1'
verify_tcp_port_target candidate candidate "$scratch/tcp-port.json" "$scratch/ping-to-get.json"
stop_active_http_target
stop_candidate
verify_cutover_schema
compose up -d --no-deps web
start_monitor_checks_target
start_active_http_target web
check return
python3 -B "$here/heartbeat-detail.py" return "$url" "$scratch/heartbeat-detail.json"
python3 -B "$here/heartbeat-create.py" return "$url" "$scratch/heartbeat-create.json" "$scratch/fixture"
python3 -B "$here/heartbeat-checkin.py" return "$url" "$scratch/heartbeat-checkin.json"
verify_heartbeat_storage 8 2
python3 -B "$here/heartbeat-overdue.py" return "$url" "$scratch/heartbeat-overdue.json"
python3 -B "$here/status-page-read.py" return "$url" "$scratch/status-page-read.json" "$run"
python3 -B "$here/status-page-create.py" return "$url" "$scratch/status-page-create.json"
python3 -B "$here/status-page-catalog.py" return "$url" "$scratch/status-page-catalog.json" "$run"
python3 -B "$here/status-page-settings.py" return "$url" "$scratch/status-page-settings.json" "$run"
python3 -B "$here/monitor-checks-history.py" return "$url" "$scratch/monitor-checks-history.json"
python3 -B "$here/active-http-get.py" return "$url" "$scratch/active-http-get.json" "$target_state/mode"
python3 -B "$here/http-get-create.py" return "$url" "$scratch/http-get-create.json"
python3 -B "$here/monitor-catalog.py" return "$url" "$scratch/monitor-catalog.json" "$db_container"
python3 -B "$here/monitor-text-sorts.py" return "$url" "$scratch/monitor-text-sorts.json"
python3 -B "$here/monitor-bigint.py" return "$url" "$scratch/monitor-bigint.json" "$run" "$db_container"
python3 -B "$here/monitor-update.py" return "$url" "$scratch/monitor-update.json"
python3 -B "$here/ping-monitor.py" return "$url" "$scratch/ping-monitor.json" "$target_state/ping"
python3 -B "$here/post-monitor.py" return "$url" "$scratch/post-monitor.json" "$target_state/post"
python3 -B "$here/switch-monitor-method.py" return "$url" "$scratch/monitor-method-switch.json"
python3 -B "$here/monitor-recheck.py" return "$url" "$scratch/monitor-recheck.json"
python3 -B "$here/ping-to-get.py" return "$url" "$scratch/ping-to-get.json"
python3 -B "$here/get-to-ping.py" return "$url" "$scratch/get-to-ping.json" "$target_state/get-to-ping" "$scratch/ping-to-get.json"
python3 -B "$here/ping-post-conversion.py" return "$url" "$scratch/ping-post.json" "$target_state" "$scratch/ping-to-get.json"
python3 -B "$here/monitor-removal.py" return "$url" "$scratch/monitor-removal.json" "$run" "$db_container"
python3 -B "$here/status-page-live.py" return "$url" "$scratch/status-page-live.json" "$run" "$target_state/status-page-live" "$scratch/status-page-create.json"
verify_active_http_statistics "$scratch/active-http-get.json"
python3 -B "$here/archive-log-detail.py" return "$url" "$scratch" "$archived_log"
python3 -B "$here/archived-error-json.py" return "$url" "$archive_json" "$scratch/fixture"
python3 -B "$here/alert-rule-catalog.py" return "$url" "$alert_catalog"
python3 -B "$here/alert-rule-create.py" return "$url" "$alert_create"
python3 -B "$here/alert-rule-edit.py" return "$url" "$alert_edit"
python3 -B "$here/project-alert-delete.py" return "$url" "$alert_delete"
verify_project_alert_delete_history '0|0|0|0|0,0|0|0|0|0,0|0|0|0|0,1|1|1|1|1'
echo "Returning GlitchTip verified alert deletion cascades and retained the unrelated history."
python3 -B "$here/tcp-port-monitor.py" return read "$url" "$scratch/tcp-port.json" "$scratch/ping-to-get.json"
[[ "$db_container" == "$(compose ps -q postgres)" ]]
echo "Replacement passed with one unchanged PostgreSQL container, public URL and SDK DSN."
