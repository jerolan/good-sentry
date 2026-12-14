#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
[[ $# -le 1 ]] || { echo "Usage: $0 [PRIVATE_SUBNET]" >&2; exit 2; }
if [[ "${VERIFY_SPAN_ROLLUP:-}" == 1 ]]; then
    export VERIFY_ARCHIVED_SPANS=1 VERIFY_TRANSACTION_TREND=1
fi
if [[ "${VERIFY_LATE_SPANS:-}" == 1 ]]; then
    export VERIFY_ARCHIVED_SPANS=1
    export VERIFY_SEALED_HOUR="$(date -u -d '2 hours ago' +%Y-%m-%dT%H:00:00Z)"
fi
if [[ "${VERIFY_ARCHIVED_SPANS:-}" == 1 || "${VERIFY_SPAN_PUBLICATION:-}" == 1 ]]; then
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
    if [[ "${VERIFY_SPAN_PUBLICATION:-}" == 1 || "${VERIFY_LATE_SPANS:-}" == 1 || "${VERIFY_SPAN_ROLLUP:-}" == 1 ]]; then files+=(-f verify/replacement/span-publication.yaml); fi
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
    rm -f -- "$scratch/tracing.js" "$scratch/start.log" "$scratch/catalog.json" "$scratch/fixture"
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
    if [[ "${VERIFY_PERFORMANCE_PROJECTS:-}" == 1 ]]; then set -- "$(($1 + 6))"; fi
    if [[ "${VERIFY_PERFORMANCE_TIES:-}" == 1 ]]; then
        compose exec -T postgres psql -XqAt -U postgres -d postgres -c 'SELECT created, array_agg(id ORDER BY id) FROM performance_transactiongroup GROUP BY created ORDER BY created'
    fi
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
    if [[ "${VERIFY_SPAN_SQL:-}" == 1 ]]; then
        test "$result" = "$1|$((2*expected))|$expected|$expected"
        local normalized
        normalized=$(compose exec -T postgres psql -XqAt -U postgres -d postgres -c "SELECT count(*) FROM performance_spanstaging WHERE op='db.sql.query' AND duration=8 AND description='SELECT label FROM catalog WHERE price > %s AND category = %s AND id IN (%s)'")
        echo "Normalized SQL descriptions $normalized of $expected"
        test "$normalized" = "$expected"
        return
    fi
    if [[ "${VERIFY_SPAN_PATHS:-}" == 1 ]]; then
        test "$result" = "$1|$((2*expected))|$expected|$expected"
        local normalized
        normalized=$(compose exec -T postgres psql -XqAt -U postgres -d postgres -c "SELECT count(*) FROM performance_spanstaging WHERE op='http.client' AND duration=8 AND description='/catalog/%s/items'")
        echo "Normalized HTTP paths $normalized of $expected"
        test "$normalized" = "$expected"
        return
    fi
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
    if [[ "${VERIFY_SPAN_ROLLUP:-}" != 1 && ( "${VERIFY_TRANSACTION_TREND:-}" == 1 || "${VERIFY_LATE_SPANS:-}" == 1 ) ]]; then
        compose exec -T web ./manage.py shell -c 'from apps.performance.promotion import compact_span_chunks
print("Compacted chunks", compact_span_chunks())'
    fi
    if [[ "${VERIFY_LARGE_DAY:-}" == 1 ]]; then
        layout=separate
        if [[ "${VERIFY_MIXED_DAY:-}" == 1 ]]; then layout=mixed; fi
        if [[ "${VERIFY_LARGE_HOUR:-}" == 1 ]]; then layout=one-hour; fi
        compose exec -T web python - "$layout" < "$here/large-span-day.py"
    fi
    if [[ "${VERIFY_FLAT_SPANS:-}" == 1 ]]; then
        # Prepare historical layout in the disposable fixture before either
        # service reads the archive. The handover uses the unchanged volume.
        compose exec -T --user 0 web python - <<'PYFIX'
from pathlib import Path
archive = Path("/code/uploads/goodsentry-archive/cold_storage/performance_spans")
first, second = sorted(archive.glob("org_*/????????"))
chunks = list(first.glob("??/chunk_*.parquet"))
assert chunks and list(second.glob("??/chunk_*.parquet"))
for chunk in chunks:
    target = first / chunk.name
    assert not target.exists()
    chunk.rename(target)
for hour in first.glob("??"):
    hour.rmdir()
print("Historical fragments", len(chunks), first.name)
PYFIX
    fi
    compose exec -T web find /code/uploads/goodsentry-archive -name '*.parquet'
    check published
    browser published
fi
if [[ "${VERIFY_SPAN_PUBLICATION:-}" == 1 ]]; then
    # Start with a non-writable directory on this disposable volume.
    compose exec -T --user 0 web sh -c 'mkdir -p /code/uploads/goodsentry-archive && chmod 0555 /code/uploads/goodsentry-archive'
fi
sealed_files() {
    compose exec -T web sh -c 'find /code/uploads/goodsentry-archive/cold_storage/performance_spans -name "*.parquet" ! -name "chunk_*" -exec sha256sum {} + | sort'
}
if [[ "${VERIFY_LATE_SPANS:-}" == 1 ]]; then
    before="$(sealed_files)"
    test -n "$before"
    compose exec -T --user 0 web sh -c 'find /code/uploads/goodsentry-archive/cold_storage/performance_spans -type d -exec chown 65532:65532 {} +'
fi
if [[ "${VERIFY_SPAN_ROLLUP:-}" == 1 ]]; then
    test -z "$(sealed_files)"
    compose exec -T --user 0 web sh -c 'find /code/uploads/goodsentry-archive/cold_storage -type d -exec chown 65532:65532 {} +'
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
if [[ "${VERIFY_HTTP_TRANSACTIONS:-}" == 1 ]]; then browser candidate; fi
if [[ "${VERIFY_ARCHIVED_SPANS:-}" != 1 ]]; then storage 6; fi
if [[ "${VERIFY_SPAN_PUBLICATION:-}" == 1 ]]; then
    echo "Waiting for the candidate to publish twelve spans"
    sleep 320
    compose logs --no-color candidate | grep -F 'Span archive publication failed. Pending rows retained.' >/dev/null
    storage 6
    echo "Unwritable archive retained all twelve spans"
    # This one-off shell only adjusts the local fixture's directory. No app starts.
    compose run --rm -T --no-deps --user 0 --entrypoint sh web -c 'chown 65532:65532 /code/uploads/goodsentry-archive && chmod 0755 /code/uploads/goodsentry-archive'
    check archived
    storage_after=$(compose exec -T postgres psql -XqAt -U postgres -d postgres -c 'SELECT count(*) FROM performance_spanstaging')
    test "$storage_after" = 0
    echo "Candidate drained span staging"
fi
if [[ "${VERIFY_LATE_SPANS:-}" == 1 ]]; then
    echo "Waiting for late and current spans"
    sleep 315
    check archived
    test "$(compose exec -T postgres psql -XqAt -U postgres -d postgres -c 'SELECT count(*) FROM performance_spanstaging')" = 0
    echo "Both hours drained"
fi
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
if [[ "${VERIFY_LATE_SPANS:-}" == 1 ]]; then
    test "$(sealed_files)" = "$before"
    echo "Original compacted archive unchanged"
fi
if [[ "${VERIFY_SPAN_ROLLUP:-}" == 1 ]]; then
    if [[ "${VERIFY_FLAT_SPANS:-}" == 1 ]]; then
        sealed_files | grep -E '/org_[0-9]+/[0-9]{8}\.parquet$'
        echo "Candidate sealed historical spans"
    else
        expected_hours=2
        if [[ "${layout:-}" == separate ]]; then expected_hours=4; fi
        test "$(sealed_files | grep -Ec '/[0-9]{8}/[0-9]{2}\.parquet$')" = "$expected_hours"
        echo "Candidate sealed $expected_hours hours"
        for prefix in performance_spans performance_spans_rollup; do
            files=$(compose exec -T web find "/code/uploads/goodsentry-archive/cold_storage/$prefix" -type f -name '*.parquet')
            echo "$files" | grep -E '/org_[0-9]+/[0-9]{8}\.parquet$'
            echo "Candidate sealed a day for $prefix"
        done
    fi
fi
browser return
check return
if [[ "${VERIFY_ARCHIVED_SPANS:-}" != 1 && "${VERIFY_SPAN_PUBLICATION:-}" != 1 ]]; then storage 9; fi
test "$db" = "$(compose ps -q postgres)"
printf 'Transaction groups verified using one PostgreSQL container, public URL and SDK DSN.\n'
