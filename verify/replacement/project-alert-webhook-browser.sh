#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
: "${PLAYWRIGHT_CORE_PATH:?Set the path to the local playwright-core package}"
: "${GOODSENTRY_TEST_CHROMIUM:?Set the path to the local Chromium executable}"
run=""
fixture_override=""
scratch="$(mktemp -d /tmp/goodsentry-alert-webhook-browser.XXXXXXXX)"
export ALERT_RECEIVER_FIXTURE="$PWD/verify/fixtures/project_alert_webhook_receiver.py"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$here/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-alert-webhook-browser:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"
compose() {
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml -f verify/replacement/project-alert-webhook-test.compose.yaml)
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  if [[ -n "$fixture_override" ]]; then files+=(-f "$fixture_override"); fi
  local name="goodsentry-ref-${run##*.}"
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${name,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    compose rm --stop --force candidate alert-receiver >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/catalog.json" "$scratch/receipts.jsonl" "$scratch/replay-receipts.jsonl" "$scratch/fixture-tests" "$scratch/fixture.yaml"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT

docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate image {{.Id}}"
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if (( status != 0 )); then
  tail -6 "$scratch/start.log"
  exit "$status"
fi
base="$(bash "$reference" info "$run")"
export GOODSENTRY_TEST_REFERENCE_DIR="$run"
db="$(compose ps -q postgres)"
test -n "$db"
check() { python3 -B "$here/project-alert-webhook-browser.py" "$1" "$base" "$scratch"; }
wait_for() {
  local path="$1" status="$2"
  for attempt in {1..40}; do
    if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$path")" == "$status" ]]; then return 0; fi
    sleep 1
  done
  return 1
}
compose up -d --no-deps alert-receiver web
wait_for _health/ 200
check reference
receipts() { compose exec -T alert-receiver cat /tmp/goodsentry-alert-receipts.jsonl; }
receipts > "$scratch/receipts.jsonl"
python3 - "$scratch/receipts.jsonl" <<'RECEIPTS'
import json
from pathlib import Path
import sys
receipt, = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
assert receipt["path"] == "/accepted"
attachment, = receipt["payload"]["attachments"]
assert "browser-webhook-alert" in attachment["text"]
print("Reference browser action delivered exactly one test to the saved local receiver.")
RECEIPTS
compose stop -t 30 web
test -z "$(compose ps -q web)"
compose up -d --no-deps candidate
wait_for healthz 204
if docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$(compose ps -q candidate)" | cut -d= -f1 | grep -Fxq GOODSENTRY_STORAGE; then
  printf 'Unexpected storage-selection variable on the candidate container.\n' >&2
  exit 1
fi
printf 'Candidate reached readiness by its normal entrypoint on the existing schema.\n'
if [[ "${GOODSENTRY_TEST_WEBHOOK_BASELINE:-}" == enabled ]]; then
  check baseline
  receipts | cmp "$scratch/receipts.jsonl" -
  exit 0
fi
check candidate
receipts | cmp "$scratch/receipts.jsonl" -
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"

GOWORK=off CGO_ENABLED=0 go test -c -mod=readonly -o "$scratch/fixture-tests" ./internal/portal
chmod 755 "$scratch/fixture-tests"
fixture_override="$scratch/fixture.yaml"
export GOODSENTRY_BROWSER_FIXTURE_BINARY="$scratch/fixture-tests"
cat >"$fixture_override" <<'YAML'
services:
  candidate:
    entrypoint: ["/fixture-tests"]
    command: ["-test.run=^TestProjectAlertWebhookBrowserFixture$", "-test.v"]
    environment:
      GOODSENTRY_LOCAL_ALERT_BROWSER_FIXTURE: enabled
    volumes:
      - "${GOODSENTRY_BROWSER_FIXTURE_BINARY:?Use the browser webhook runner}:/fixture-tests:ro"
YAML
compose up -d --no-deps --force-recreate candidate
wait_for healthz 204
check receiver
receipts >"$scratch/replay-receipts.jsonl"
python3 - "$scratch/replay-receipts.jsonl" <<'REPLAY'
import json
from pathlib import Path
import sys
pinned, candidate = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
assert pinned["path"] == candidate["path"] == "/accepted"
attachment, = candidate["payload"]["attachments"]
assert candidate["payload"]["text"] == "GoodSentry Test Notification"
assert "browser-webhook-alert" in attachment["text"]
print("The controlled receiver captured one matching candidate request from the authenticated browser.")
REPLAY
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
fixture_override=""
compose up -d --no-deps web
wait_for _health/ 200
check return
receipts | cmp "$scratch/replay-receipts.jsonl" -
test "$db" = "$(compose ps -q postgres)"
printf 'Project alerts browser replacement passed with the original PostgreSQL, public URL and SDK DSN.\n'
