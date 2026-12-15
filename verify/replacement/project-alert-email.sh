#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
client=project-alert-email.py
if [[ "${1:-}" == --heartbeat ]]; then client=heartbeat-email.py; shift; fi
[[ $# -le 1 ]] || { echo "Usage: $0 [--heartbeat] [PRIVATE_SUBNET]" >&2; exit 2; }
scratch="$(mktemp -d /tmp/goodsentry-alert-email.XXXXXXXX)"
run=""
export SDK_FIXTURE="$scratch/fixture"
export REPLACEMENT_ACCOUNT_EMAIL_URL=smtp://smtp:1025
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-alert-email:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"
compose() {
  local tag="goodsentry-ref-${run##*.}"
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml -f "$here/project-alert-email.compose.yaml")
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${tag,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    compose rm --stop --force candidate smtp >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/catalog.json" "$SDK_FIXTURE"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT
docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate alert email image {{.Id}}"
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$SDK_FIXTURE" .)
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
db_container="$db"
source "$here/direct-start.sh"
source "$here/schema-check.sh"
check() { python3 -B "$here/$client" "$1" "$base" "$scratch" "$run" "$(compose ps -q smtp)"; }
compose stop -t 30 web
compose up -d --wait --no-deps smtp
compose up -d --no-deps web
wait_for _health/ 200
check reference
compose stop -t 30 web
record_cutover_schema
start_candidate
wait_for healthz 204
check candidate
stop_candidate
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$db" = "$(compose ps -q postgres)"
echo "MailAlert replacement passed"
