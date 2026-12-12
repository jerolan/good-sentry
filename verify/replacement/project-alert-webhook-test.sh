#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
[[ $# -le 1 ]] || { echo "Usage: $0 [PRIVATE_SUBNET]" >&2; exit 2; }
scratch="$(mktemp -d /tmp/goodsentry-webhook-test.XXXXXXXX)"
run=""
export ALERT_RECEIVER_FIXTURE="$PWD/verify/fixtures/project_alert_webhook_receiver.py"
export PYTHONPATH="$PWD/verify/replacement"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-webhook-test:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"
compose() {
  local tag="goodsentry-ref-${run##*.}"
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml -f "$here/project-alert-webhook-test.compose.yaml")
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${tag,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    compose rm --stop --force candidate alert-receiver >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/catalog.json" "$scratch/reference-receipts.jsonl" "$scratch/final-receipts.jsonl" "$scratch/fixture-tests"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT
docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate webhook-test image {{.Id}}"
GOWORK=off CGO_ENABLED=0 go test -c -mod=readonly -o "$scratch/fixture-tests" ./internal/portal
chmod 755 "$scratch/fixture-tests"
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
check() { python3 -B "$here/project-alert-webhook-test.py" "$1" "$base" "$scratch"; }
receipts() { compose exec -T alert-receiver cat /tmp/goodsentry-alert-receipts.jsonl; }
compose up -d --no-deps alert-receiver web
wait_for _health/ 200
check reference
receipts >"$scratch/reference-receipts.jsonl"
python3 - "$scratch/reference-receipts.jsonl" <<'PY'
import json
from pathlib import Path
import sys
rows = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
assert [row["path"] for row in rows] == ["/accepted", "/unavailable"]
for row in rows:
    data = row["payload"]
    assert set(data) == {"attachments", "text"}
    attachment, = data["attachments"]
    assert set(attachment) == {"text", "title", "title_link"}
    assert attachment["title"] == data["text"] and attachment["title_link"] == ""
    assert "disposable-alert-receiver" in attachment["text"]
PY
compose stop -t 30 web
test -z "$(compose ps -q web)"
compose up -d --no-deps candidate
wait_for healthz 204
check protected
receipts >"$scratch/final-receipts.jsonl"
cmp "$scratch/reference-receipts.jsonl" "$scratch/final-receipts.jsonl"
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"

compose run --rm -T --no-deps --entrypoint /fixture-tests \
  -v "$scratch/fixture-tests:/fixture-tests:ro" \
  -e GOODSENTRY_LOCAL_ALERT_FIXTURE=enabled candidate \
  -test.run '^TestProjectAlertWebhookReplacementFixture$' -test.v <"$scratch/catalog.json"
receipts >"$scratch/final-receipts.jsonl"
python3 - "$scratch/final-receipts.jsonl" <<'PYRECEIPTS'
import json
from pathlib import Path
import sys
rows = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
assert [row["path"] for row in rows] == ["/accepted", "/unavailable", "/accepted", "/unavailable"]
for row in rows[2:]:
    data = row["payload"]
    assert set(data) == {"text", "attachments"}
    assert data["text"] == "GoodSentry Test Notification"
    attachment, = data["attachments"]
    assert set(attachment) == {"title", "title_link", "text"}
    assert attachment["title"] == data["text"] and attachment["title_link"] == ""
    assert "disposable-alert-receiver" in attachment["text"]
print("The local receiver recorded exactly one HTTP 204 and one HTTP 503 test with compatible payload fields.")
PYRECEIPTS
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$db" = "$(compose ps -q postgres)"
printf 'The manual test proof used one unchanged PostgreSQL container, public URL and SDK DSN.\n'
