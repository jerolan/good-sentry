#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
[[ $# -le 1 ]] || { echo "Usage: $0 [PRIVATE_SUBNET]" >&2; exit 2; }
if [[ "${VERIFY_ARCHIVED_SPANS:-}" == 1 ]]; then
    export GLITCHTIP_ENABLE_DUCKDB=True
    export GLITCHTIP_COLD_STORAGE_DIR=/code/uploads/goodsentry-archive
fi
run=""
scratch="$(mktemp -d /tmp/goodsentry-transaction-groups.XXXXXXXX)"
export GOODSENTRY_TRANSACTION_SDK="$scratch/fixture"
export PYTHONPATH="$PWD/verify/replacement"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-transaction-groups:${scratch##*.}"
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
    rm -f -- "$scratch/start.log" "$scratch/catalog.json" "$scratch/fixture"
    rmdir -- "$scratch"
    exit "$status"
}
trap cleanup EXIT
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_TRANSACTION_SDK" ./transaction)
docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate transaction-groups image {{.Id}}"
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if (( status != 0 )); then tail -6 "$scratch/start.log"; exit "$status"; fi
base="$(bash "$reference" info "$run")"
db="$(compose ps -q postgres)"
test -n "$db"
check() { python3 -B "$here/transaction-groups.py" "$1" "$base" "$scratch"; }
storage() {
    local expected=0
    if [[ "${GLITCHTIP_ENABLE_DUCKDB:-False}" == True ]]; then expected=$1; fi
    local result
    result=$(compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL'
SELECT (SELECT sum(count) FROM projects_transactioneventprojecthourlystatistic),
       count(*), count(DISTINCT transaction_id), count(DISTINCT span_id) FILTER
       (WHERE duration=8 AND op IN ('app.render','cache.get') AND description='fixture ' || op)
FROM performance_spanstaging;
SQL
)
    echo "Hourly count and staged spans, transactions and valid spans $result"
    test "$result" = "$1|$((2*expected))|$expected|$((2*expected))"
}
source "$here/schema-check.sh"
db_container="$db"
check reference
browser() { if [[ "${VERIFY_TRANSACTION_BROWSER:-}" == 1 ]]; then node "$here/transaction-browser.mjs" "$1" "$base" "$scratch/catalog.json"; fi; }
browser reference
if [[ "${VERIFY_SPAN_GROUPS:-}" != 1 && "${VERIFY_REPEATED_SPANS:-}" != 1 ]]; then storage 3; fi
if [[ "${VERIFY_ARCHIVED_SPANS:-}" == 1 ]]; then
    # Publish only through the reference job, after the normal five-minute delay.
    echo "Waiting for span publication eligibility"
    sleep 305
    compose exec -T web ./manage.py shell -c 'from asgiref.sync import async_to_sync
from apps.performance.promotion import promote_spans
print("Published spans", async_to_sync(promote_spans)())'
    if [[ "${VERIFY_TRANSACTION_TREND:-}" == 1 ]]; then
        compose exec -T web ./manage.py shell -c 'from apps.performance.promotion import compact_span_chunks
print("Compacted chunks", compact_span_chunks())'
    fi
    compose exec -T web find /code/uploads/goodsentry-archive -name '*.parquet'
    check published
    browser published
fi
compose stop -t 30 web
test -z "$(compose ps -q web)"
record_cutover_schema
compose up -d --no-deps candidate
wait_for() {
    for n in $(seq 1 40); do
        if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$1")" == "$2" ]]; then return 0; fi
        sleep 1
    done
    return 1
}
wait_for healthz 204
browser candidate
check candidate
if [[ "${VERIFY_ARCHIVED_SPANS:-}" != 1 ]]; then storage 6; fi
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
browser return
check return
if [[ "${VERIFY_ARCHIVED_SPANS:-}" != 1 ]]; then storage 9; fi
test "$db" = "$(compose ps -q postgres)"
printf 'Transaction groups verified using one PostgreSQL container, public URL and SDK DSN.\n'
