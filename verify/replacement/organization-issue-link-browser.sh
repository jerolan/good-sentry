#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
[[ $# -le 1 ]] || { echo "Usage: $0 [PRIVATE_SUBNET]" >&2; exit 2; }
: "${PLAYWRIGHT_CORE_PATH:?Set the path to the local playwright-core package}"
: "${GOODSENTRY_TEST_CHROMIUM:?Set the path to the local Chromium executable}"
run=""
scratch="$(mktemp -d /tmp/goodsentry-notification-issue-link.XXXXXXXX)"
export GOODSENTRY_ISSUE_LINK_SDK="$scratch/fixture"
export PYTHONPATH="$PWD/verify/replacement"
export REFERENCE_ENABLE_SIGNUP=True
export REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export CANDIDATE_IMAGE="goodsentry-notification-issue-link:${scratch##*.}"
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
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_ISSUE_LINK_SDK" .)
docker build -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate organization-issue-link image {{.Id}}"
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if (( status != 0 )); then tail -6 "$scratch/start.log"; exit "$status"; fi
base="$(bash "$reference" info "$run")"
db="$(compose ps -q postgres)"
test -n "$db"
check() { python3 -B "$here/organization-issue-link-browser.py" "$1" "$base" "$scratch"; }
if [[ "${GOODSENTRY_TEST_ISSUE_HISTORY:-}" == 1 ]]; then
    check prepare
    org=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["org"])' "$scratch/catalog.json")
    # Use the pinned service's own demo data generator before the first cutover.
    compose exec -T web ./manage.py make_sample_issues --org "$org" --project notification-link-project \
        --issue-quantity 1 --events-quantity-per 120 --over-days 15
fi
check reference
compose stop -t 30 web
test -z "$(compose ps -q web)"
source "$here/schema-check.sh"
db_container="$db"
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
check candidate
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
check return
test "$db" = "$(compose ps -q postgres)"
printf 'Original organization issue links opened on both applications using one PostgreSQL container, public URL and SDK DSN.\n'
