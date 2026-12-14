#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
mode=receive
case "${1:-}" in
  --send|--self) mode=$1; shift ;;
esac
[[ $# -le 1 ]] || { echo "Usage: $0 [--send|--self] [PRIVATE_SUBNET]" >&2; exit 2; }
run=""
scratch="$(mktemp -d /tmp/goodsentry-issue-status-continuation.XXXXXXXX)"
export GOODSENTRY_STATUS_SDK="$scratch/fixture"
export PYTHONPATH="$PWD/verify/replacement"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-issue-status-continuation:${scratch##*.}"
reference="$PWD/verify/reference/reference.sh"
compose() {
    local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml)
    if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
    if [[ -f "$scratch/producer.yaml" ]]; then files+=(-f "$scratch/producer.yaml"); fi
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
    rm -f -- "$scratch/producer.yaml" "$scratch/start.log" "$scratch/catalog.json" "$scratch/fixture"
    rmdir -- "$scratch"
    exit "$status"
}
trap cleanup EXIT
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_STATUS_SDK" .)
docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate issue-status-continuation image {{.Id}}"
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if (( status != 0 )); then tail -6 "$scratch/start.log"; exit "$status"; fi
base="$(bash "$reference" info "$run")"
db="$(compose ps -q postgres)"
test -n "$db"
wait_for() {
    for n in $(seq 1 40); do
        if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$1")" == "$2" ]]; then return 0; fi
        sleep 1
    done
    return 1
}
check() { python3 -B "$here/issue-status-continuation.py" "$1" "$base" "$scratch"; }
check reference
compose stop -t 30 web
if [[ "$mode" == receive ]]; then
cat >"$scratch/producer.yaml" <<'YAML'
services:
  web:
    command: ["./bin/start.sh", "--interface", "asginl"]
    environment:
      SKIP_INIT: "true"
YAML
compose up -d --no-deps web
wait_for _health/ 200
fi
pending_count() {
    compose exec -T postgres psql -XAt -U postgres -d postgres -c \
      "SELECT count(*) FROM db_queuedtask WHERE queue = 'default' AND status = 'QUEUED'
       AND position(convert_to('apps.issue_events.tasks.update_issues_task','UTF8') in data) > 0"
}
if [[ "$mode" == receive ]]; then
    check queue
    test "$(pending_count)" = 1
    rm -f -- "$scratch/producer.yaml"
    compose stop -t 30 web
fi
test -z "$(compose ps -q web)"
source "$here/schema-check.sh"
db_container="$db"
record_cutover_schema
compose up -d --no-deps candidate
wait_for healthz 204
if [[ "$mode" != receive ]]; then
    check produce
fi
if [[ "$mode" != --send ]]; then
    check candidate
    test "$(pending_count)" = 0
fi
compose stop -t 30 candidate
if [[ "$mode" == --send ]]; then
    test "$(pending_count)" = 1
fi
test -z "$(compose ps -q candidate)"
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$(pending_count)" = 0
test "$db" = "$(compose ps -q postgres)"
printf 'Queued status change completed and survived the return using one PostgreSQL container, public URL and SDK DSN.\n'
