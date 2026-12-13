#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
: "${PLAYWRIGHT_CORE_PATH:?Set the path to the local playwright-core package}"
: "${GOODSENTRY_TEST_CHROMIUM:?Set the path to the local Chromium executable}"
run=""
scratch="$(mktemp -d /tmp/goodsentry-create-webhook-browser.XXXXXXXX)"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$here/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-create-webhook-browser:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"
compose() {
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml)
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  local name="goodsentry-ref-${run##*.}"
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${name,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    compose rm --stop --force candidate >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/catalog.json"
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
db="$(compose ps -q postgres)"
test -n "$db"
check() { python3 -B "$here/project-alert-webhook-create-browser.py" "$1" "$base" "$scratch"; }
wait_for() {
  local path="$1" status="$2"
  for attempt in {1..40}; do
    if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$path")" == "$status" ]]; then return 0; fi
    sleep 1
  done
  return 1
}
check reference
compose stop -t 30 web
test -z "$(compose ps -q web)"
compose up -d --no-deps candidate
wait_for healthz 204
if [[ "${GOODSENTRY_TEST_WEBHOOK_CREATE_BASELINE:-}" == enabled ]]; then
  check baseline
  exit 0
fi
check candidate
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$db" = "$(compose ps -q postgres)"
printf 'Browser webhook creation replacement passed with the original PostgreSQL, public URL and SDK DSN.\n'
