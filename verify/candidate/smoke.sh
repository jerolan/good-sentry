#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd -- "$here/../.." && pwd)"
cd "$root"
reference="$root/verify/reference/reference.sh"
fixture="${1:-}"
[[ $# -le 1 ]] || { echo "Usage: $0 [FIXTURE_BINARY]" >&2; exit 2; }
run=""
scratch="$(mktemp -d /tmp/goodsentry-smoke.XXXXXXXXXXXX)"
export CANDIDATE_IMAGE="goodsentry-smoke:${scratch##*.}"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$root/verify/replacement/smtp_fixture.py"
export PYTHONPATH="$root/verify/replacement"
compose() {
  local project="goodsentry-ref-${run##*.}"
  local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml)
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD     docker compose --env-file "$run/compose.env" --project-name "${project,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    if (( status != 0 )); then compose logs --no-color candidate >&2 || true; fi
    compose rm --stop --force candidate >/dev/null 2>&1 || true
    bash "$reference" stop "$run" >/dev/null 2>&1 || status=1
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/fixture" "$scratch/state.json"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT

if [[ -z "$fixture" ]]; then
  fixture="$scratch/fixture"
  (cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$fixture" .)
fi
[[ -x "$fixture" ]] || { echo "Fixture must be an executable binary" >&2; exit 1; }
fixture="$(realpath "$fixture")"
docker build -t "$CANDIDATE_IMAGE" "$root"
image_id="$(docker image inspect --format '{{.Id}}' "$CANDIDATE_IMAGE")"
printf 'Candidate image %s\n' "$image_id"

subnet=()
if [[ -n "${SMOKE_SUBNET:-}" ]]; then subnet+=("$SMOKE_SUBNET"); fi
if bash "$reference" start "${subnet[@]}" >"$scratch/start.log" 2>&1; then
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
else
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
  tail -n 10 "$scratch/start.log" >&2
  exit 1
fi
base="$(bash "$reference" info "$run")"
db="$(compose ps -q postgres)"
test -n "$db"
check() { python3 -B "$here/existing-schema.py" "$1" "$base" "$scratch" "$fixture"; }
wait_for() {
  for attempt in {1..60}; do
    if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$1")" == "$2" ]]; then return 0; fi
    sleep 1
  done
  return 1
}
check reference
compose stop -t 30 web
test -z "$(compose ps -q web)"

database_password="$(sed -n 's/^REFERENCE_DATABASE_PASSWORD=//p' "$run/compose.env")"
test -n "$database_password"
reject_schema() {
  local invalid
  if invalid="$(compose run --rm --no-deps \
    -e "DATABASE_URL=postgres://postgres:$database_password@postgres:5432/$1" candidate serve 2>&1)"; then
    printf 'Unexpected readiness for the %s database.\n' "$2" >&2
    exit 1
  fi
  if [[ "$invalid" != *"required PostgreSQL schema is unavailable"* ]]; then
    printf 'Expected the %s database to fail schema validation.\n' "$2" >&2
    exit 1
  fi
  printf 'Ordinary startup refused the %s database.\n' "$2"
}

# template1 is empty in this disposable PostgreSQL container.
reject_schema template1 empty
# Shadow only the alert table for one candidate connection. The verified
# project tables and records stay visible to the normal connection.
compose exec -T postgres psql -Xq -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL'
CREATE SCHEMA startup_probe;
CREATE TABLE startup_probe.alerts_projectalert (id bigint PRIMARY KEY);
SQL
reject_schema 'postgres?search_path=startup_probe%2Cpublic' incomplete
compose exec -T postgres psql -Xq -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL'
DROP TABLE startup_probe.alerts_projectalert;
DROP SCHEMA startup_probe;
SQL

compose up -d --no-deps candidate
wait_for healthz 204
test "$(docker inspect --format '{{.Image}}' "$(compose ps -q candidate)")" = "$image_id"
check candidate
compose restart candidate
wait_for healthz 204
test "$(docker inspect --format '{{.Image}}' "$(compose ps -q candidate)")" = "$image_id"
check restart
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$db" = "$(compose ps -q postgres)"
printf 'Candidate public functional smoke passed on one existing PostgreSQL with the original URL and SDK DSNs.\n'
