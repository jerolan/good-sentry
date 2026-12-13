#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
[[ $# -le 1 ]] || exit 2
export GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD="${GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD:-1}"
[[ "$GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD" =~ ^[12]$ ]]
response="${GOODSENTRY_AUTOMATIC_ALERT_RESPONSE:-204}"
case "$response" in
  204) receiver_path=/accepted ;;
  503) receiver_path=/unavailable ;;
  *) exit 2 ;;
esac
export GOODSENTRY_AUTOMATIC_ALERT_RESPONSE="$response"
export GOODSENTRY_AUTOMATIC_ALERT_EXPIRY="${GOODSENTRY_AUTOMATIC_ALERT_EXPIRY:-disabled}"
case "$GOODSENTRY_AUTOMATIC_ALERT_EXPIRY" in
  enabled) export GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 ;;
  disabled) ;;
  *) exit 2 ;;
esac
scratch="$(mktemp -d /tmp/goodsentry-automatic-alert.XXXXXXXX)"
run=""
fixture_override=""
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$here/smtp_fixture.py"
export ALERT_RECEIVER_FIXTURE="$PWD/verify/fixtures/project_alert_webhook_receiver.py"
export GOODSENTRY_AUTOMATIC_ALERT_SDK="$scratch/fixture"
export CANDIDATE_IMAGE="goodsentry-automatic-alert:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"

compose() {
  local project="goodsentry-ref-${run##*.}"
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml -f verify/replacement/project-alert-webhook-test.compose.yaml)
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  if [[ -n "$fixture_override" ]]; then files+=(-f "$fixture_override"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${project,,}" "${files[@]}" "$@"
}

cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    compose rm --stop --force candidate alert-receiver >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/catalog.json" "$scratch/receipts.jsonl" "$scratch/fixture" "$scratch/notifications.tsv" "$scratch/observed.tsv" "$scratch/protected.tsv" "$scratch/observed.jsonl" "$scratch/fixture-tests" "$scratch/fixture.yaml"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT

docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format 'Candidate image {{.Id}}'
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_AUTOMATIC_ALERT_SDK" .)
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if (( status != 0 )); then tail -n 8 "$scratch/start.log"; exit "$status"; fi
base="$(bash "$reference" info "$run")"
db="$(compose ps -q postgres)"
test -n "$db"

wait_for() {
  for attempt in {1..60}; do
    if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$1")" == "$2" ]]; then return 0; fi
    sleep 1
  done
  return 1
}
check() { python3 -B "$here/project-alert-automatic.py" "$1" "$base" "$scratch"; }
receipts() {
  compose exec -T alert-receiver sh -c 'if test -f /tmp/goodsentry-alert-receipts.jsonl; then cat /tmp/goodsentry-alert-receipts.jsonl; fi'
}
history() {
  local rule
  rule="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["rule"]["id"])' "$scratch/catalog.json")"
  [[ "$rule" =~ ^[1-9][0-9]*$ ]]
  compose exec -T postgres psql -XqAt -F '|' -U postgres -d postgres -v ON_ERROR_STOP=1 -c "
    SELECT n.id, n.is_sent, i.issue_id
    FROM alerts_notification n JOIN alerts_notification_issues i ON i.notification_id=n.id
    WHERE n.project_alert_id=$rule ORDER BY n.id, i.issue_id"
}
validate_reference_receipt() {
  python3 - "$base" "$scratch" "$receiver_path" "$response" <<'PY'
import json
from pathlib import Path
import sys
base, path = sys.argv[1], Path(sys.argv[2])
receiver_path, status = sys.argv[3:]
state = json.loads((path / "catalog.json").read_text())
receipt, = [json.loads(line) for line in (path / "receipts.jsonl").read_text().splitlines()]
attachment, = receipt["payload"]["attachments"]
assert receipt["path"] == receiver_path and receipt["status"] == int(status)
assert attachment["title"] == state["old"]["title"]
assert attachment["title_link"] == f"{base}/{state['org']}/issues/{state['old']['id']}"
environment, = [field["value"] for field in attachment["fields"] if field["title"] == "Environment"]
expected = "other-environment" if "expired" in state else "local-alert-evaluation"
assert environment == expected
print(f"Reference attachment environment: {environment}.")
ident, sent, issue = (path / "notifications.tsv").read_text().strip().split("|")
assert int(ident) > 0 and sent == "t" and int(issue) == state["old"]["id"]
print(f"Pinned reference delivered and persisted notification {ident} for issue {issue}.")
PY
}

compose up -d --no-deps alert-receiver web
wait_for _health/ 200
check reference
if [[ "$GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD" == 2 ]]; then
  sleep 65
  test -z "$(receipts)"
  test -z "$(history)"
  echo 'Reference did not combine a different environment or issue into the two-event threshold.'
  check threshold-reference
fi
for attempt in {1..60}; do
  receipts >"$scratch/receipts.jsonl"
  history >"$scratch/notifications.tsv"
  if [[ -s "$scratch/receipts.jsonl" && "$(cat "$scratch/notifications.tsv")" =~ ^[0-9]+\|t\|[0-9]+$ ]]; then break; fi
  sleep 2
done
validate_reference_receipt
echo "Reference receiver selected HTTP $response."
check after-response
check duplicate
sleep 65
receipts | cmp "$scratch/receipts.jsonl" -
history | cmp "$scratch/notifications.tsv" -
echo 'Pinned reference emitted one automatic notification and did not repeat it for the same issue.'
compose stop -t 30 web
test -z "$(compose ps -q web)"
compose up -d --no-deps candidate
wait_for healthz 204
if [[ "${GOODSENTRY_AUTOMATIC_ALERT_BASELINE:-}" == enabled ]]; then
  check baseline
  sleep 65
  receipts | cmp "$scratch/receipts.jsonl" -
  history | cmp "$scratch/notifications.tsv" -
  test "$db" = "$(compose ps -q postgres)"
  echo 'Exact baseline ingested the new matching issue but did not persist or deliver an automatic notification.'
  exit 0
fi

wait_for_history() {
  local expected="$1"
  for attempt in {1..60}; do
    history >"$scratch/observed.tsv"
    if [[ "$(wc -l < "$scratch/observed.tsv")" -eq "$expected" ]] &&
       ! grep -q '|f|' "$scratch/observed.tsv"; then return 0; fi
    sleep 2
  done
  cat "$scratch/observed.tsv" >&2
  return 1
}
validate_history() {
  python3 - "$scratch" "$@" <<'PYHISTORY'
import json
from pathlib import Path
import sys
root = Path(sys.argv[1])
labels = sys.argv[2:]
state = json.loads((root / "catalog.json").read_text())
observed = [row.split("|") for row in (root / "observed.tsv").read_text().splitlines()]
assert len(observed) == len(labels)
assert (root / "notifications.tsv").read_text().strip() == "|".join(observed[0])
notifications = {label: row[0] for label, row in zip(labels, observed, strict=True)}
if "protected_peer" in notifications:
    assert notifications["protected_peer"] == notifications["protected"]
    assert len(set(notifications.values())) == len(observed) - 1
else:
    assert len(set(notifications.values())) == len(observed)
for (notification, sent, issue), label in zip(observed, labels, strict=True):
    assert sent == "t" and int(issue) == state[label]["id"]
    assert int(notification) > 0
print("Automatic notification identities: " + ", ".join(f"{label}={row[0]}" for label, row in zip(labels, observed, strict=True)))
PYHISTORY
}

check protected
if [[ "$GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD" == 2 ]]; then
  sleep 65
  history | cmp "$scratch/notifications.tsv" -
  receipts | cmp "$scratch/receipts.jsonl" -
  echo 'The ordinary candidate did not combine a different environment or issue into the two-event threshold.'
  check threshold-protected
  wait_for_history 2
  validate_history old protected
  echo 'The ordinary candidate recorded the threshold crossing without contacting the private receiver.'
else
  wait_for_history 3
  validate_history old protected protected_peer
  echo 'The ordinary candidate worker recorded both eligible issues without contacting the private receiver.'
fi
receipts | cmp "$scratch/receipts.jsonl" -
cp "$scratch/observed.tsv" "$scratch/protected.tsv"
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"

GOWORK=off CGO_ENABLED=0 go test -c -mod=readonly -o "$scratch/fixture-tests" ./internal/portal
chmod 755 "$scratch/fixture-tests"
fixture_override="$scratch/fixture.yaml"
export GOODSENTRY_AUTOMATIC_FIXTURE_BINARY="$scratch/fixture-tests"
cat > "$fixture_override" <<'YAML'
services:
  candidate:
    entrypoint: ["/fixture-tests"]
    command: ["-test.run=^TestProjectAlertWebhookBrowserFixture$", "-test.v"]
    environment:
      GOODSENTRY_LOCAL_ALERT_BROWSER_FIXTURE: enabled
      GOODSENTRY_LOCAL_ALERT_FIXTURE_MODE: automatic
    volumes:
      - "${GOODSENTRY_AUTOMATIC_FIXTURE_BINARY:?Use the automatic alert test runner}:/fixture-tests:ro"
YAML
compose up -d --no-deps --force-recreate candidate
wait_for healthz 204
check receiver
if [[ "$GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD" == 2 ]]; then
  sleep 65
  history | cmp "$scratch/protected.tsv" -
  receipts | cmp "$scratch/receipts.jsonl" -
  echo 'The controlled candidate receiver stayed empty for one matching and one off-environment occurrence.'
  check threshold-receiver
  wait_for_history 3
  validate_history old protected new
else
  wait_for_history 4
  validate_history old protected protected_peer new
fi
receipts >"$scratch/observed.jsonl"
python3 - "$base" "$scratch" "$receiver_path" "$response" <<'PYRECEIVER'
import json
from pathlib import Path
import sys
base, path = sys.argv[1], Path(sys.argv[2])
receiver_path, status = sys.argv[3:]
state = json.loads((path / "catalog.json").read_text())
previous, newest = [json.loads(line) for line in (path / "observed.jsonl").read_text().splitlines()]
assert previous == json.loads((path / "receipts.jsonl").read_text().strip())
assert newest["path"] == receiver_path and newest["status"] == int(status) and newest["payload"]["text"] == "GoodSentry Alert"
attachment, = newest["payload"]["attachments"]
assert attachment["title"] == state["new"]["title"]
assert attachment["title_link"] == f"{base}/{state['org']}/issues/{state['new']['id']}"
def environment_of(message):
    value, = [field["value"] for field in message["fields"] if field["title"] == "Environment"]
    return value
reference, = previous["payload"]["attachments"]
assert environment_of(attachment) == environment_of(reference)
print(f"Matching automatic attachment environment: {environment_of(attachment)}.")
print("The controlled receiver captured exactly one automatic candidate notification with the original issue URL.")
PYRECEIVER
echo "Candidate receiver selected HTTP $response."
check after-response
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
fixture_override=""
compose up -d --no-deps web
wait_for _health/ 200
check return
sleep 65
history | cmp "$scratch/observed.tsv" -
receipts | cmp "$scratch/observed.jsonl" -
test "$db" = "$(compose ps -q postgres)"
echo 'Returning GlitchTip retained all notification identities without duplicate receipts on the same PostgreSQL, URL and SDK DSN.'
