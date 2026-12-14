#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$here/../.."
cli="${SENTRY_CLI:?Set SENTRY_CLI to the absolute path of Sentry CLI 2.58.2}"
esbuild="${ESBUILD:?Set ESBUILD to the absolute path of esbuild 0.25.11}"
test "$("$esbuild" --version)" = 0.25.11
test "$("$cli" --version)" = 'sentry-cli 2.58.2'
export PYTHONPATH="$PWD/verify/replacement:$PWD/verify/fixtures"
export REFERENCE_ENABLE_SIGNUP=True REPLACEMENT_ACCOUNT_EMAIL_URL=
export REPLACEMENT_SMTP_FIXTURE="$PWD/verify/replacement/smtp_fixture.py"
export GOODSENTRY_TEST_LARGE_BUNDLE=1
export GOODSENTRY_TEST_ARTIFACT_DETAIL=1
scratch=$(mktemp -d)
export CANDIDATE_IMAGE="goodsentry-large-map:${scratch##*.}"
run=""
reference="$PWD/verify/reference/reference.sh"
compose() {
    local files=(-f verify/reference/compose.yaml -f verify/replacement/compose.yaml -f "$scratch/maps.yaml")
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
    rm -rf -- "$scratch"
    exit "$status"
}
trap cleanup EXIT
cat > "$scratch/maps.yaml" <<'YAML'
services:
  candidate:
    environment:
      GOODSENTRY_ENABLE_SOURCE_MAP_UPLOADS: "true"
      GOODSENTRY_SOURCE_MAP_BLOBS_DIR: /reference-uploads/file_blobs
    volumes:
      - uploads:/reference-uploads:rw
YAML
docker build -q -t "$CANDIDATE_IMAGE" .
docker image inspect "$CANDIDATE_IMAGE" --format "Candidate source-map image {{.Id}}"
for side in reference candidate; do
    python3 -B "$here/source-map-multichunk-fixture.py" "$scratch/$side" "$side" "$esbuild" "$cli"
    if [[ -n "${BROWSER_SDK_JS:-}" ]]; then ln -s "$BROWSER_SDK_JS" "$scratch/$side/browser-sdk.js"; fi
done
status=0
bash "$reference" start "$@" >"$scratch/start.log" 2>&1 || status=$?
run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
if ((status)); then tail -5 "$scratch/start.log"; exit "$status"; fi
base="$(bash "$reference" info "$run")"
db_container="$(compose ps -q postgres)"
test -n "$db_container"
python3 -B - "$base" "$scratch" <<'PY'
import json,sys
from pathlib import Path
from session_check import reference_signup
base, folder = sys.argv[1:]
client, login = reference_signup(base, "web-map@example.com")
org = client.document("/api/0/organizations/", 201, method="POST", payload={"name":"Map test"})["slug"]
client.document(f"/api/0/organizations/{org}/teams/", 201, method="POST", payload={"slug":"web"})
for name in ("synthetic-backend", "control"):
    client.document(f"/api/0/teams/{org}/web/projects/", 201, method="POST", payload={"name":name,"slug":name,"platform":"javascript"})
client.document(f"/api/0/projects/{org}/synthetic-backend/releases/", 201, method="POST", payload={"version":"large-reference"})
dsn = client.document(f"/api/0/projects/{org}/synthetic-backend/keys/")[0]["dsn"]["public"]
token = client.document("/api/0/api-tokens/", 201, method="POST", payload={
    "label":"Release fixture", "scopes":["event:read","project:read","project:releases","team:read","org:read"]})["token"]
reader = client.document("/api/0/api-tokens/", 201, method="POST", payload={
    "label":"Read only", "scopes":["project:read"]})["token"]
state = Path(folder) / "sdk.json"
state.write_text(json.dumps(dict(org=org, dsn=dsn, token=token, login=login, reader=reader)))
for side in ("reference","candidate"):
    (Path(folder)/side/"sdk.json").symlink_to(state)
PY
catalog() {
    local asset=asset assets=()
    if [[ $1 == candidate ]]; then asset=companion; fi
    for ((i=${3:-0}; i<6; i++)); do assets+=(--asset "$asset-$i.js"); done
    python3 -B "$here/source-map-bundle-upload.py" "$2" "$scratch/$1" "$base" "$cli" --release "large-$1" "${assets[@]}" > "$scratch/artifacts.json"
    python3 -c 'import json,sys; result=json.load(sys.stdin); print(result["phase"], len(result["artifacts"]), "artifact pairs")' < "$scratch/artifacts.json"
}
event() {
    local message="local browser source map"
    if [[ $1 == candidate ]]; then message="fresh browser source map"; fi
    python3 -B "$here/source-map-event.py" "$scratch/$1" "$base" "$2" --release "large-$1" --message "$message" | tee "$scratch/$1/browser-$2.log"
}
wait_for() {
    for n in {1..45}; do
        if [[ "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$base/$1")" == "$2" ]]; then return 0; fi
        sleep 1
    done
    return 1
}
remove_pair() {
    python3 -B "$here/source-map-remove.py" "$scratch/$1" "$base" "large-$1"
}
catalog reference upload
# A repeated upload can still be assembling after the first catalog is visible.
for _ in {1..60}; do
    pending=$(compose exec -T postgres psql -XAt -U postgres -d postgres -c "
        SELECT count(*) FROM db_queuedtask
        WHERE position(convert_to('apps.files.tasks.assemble_artifacts_task','UTF8') in data) > 0")
    echo "Pending reference assemblies $pending"
    [[ $pending == 0 ]] && break
    sleep 1
done
test "$pending" = 0
remove_pair reference
event reference reference
node "$here/source-map-view.mjs" reference "$base" "$scratch"
compose exec -T -u root web chgrp 65532 /code/uploads/file_blobs
compose exec -T -u root web chmod g+rwx /code/uploads/file_blobs
compose stop -t 30 web
test -z "$(compose ps -q web)"
source "$here/schema-check.sh"
record_cutover_schema
compose up -d --no-deps candidate
wait_for healthz 204
catalog reference readback 2
event reference candidate
catalog candidate upload
remove_pair candidate
event candidate candidate
node "$here/source-map-view.mjs" candidate "$base" "$scratch"
compose logs --no-log-prefix candidate | grep -F 'artifact bundle assembled'
compose stop -t 30 candidate
test -z "$(compose ps -q candidate)"
verify_cutover_schema
compose up -d --no-deps web
wait_for _health/ 200
catalog reference readback 2
catalog candidate readback 2
event candidate reference
event candidate return
event reference return
node "$here/source-map-view.mjs" return "$base" "$scratch"
test "$db_container" = "$(compose ps -q postgres)"
echo "Large source-map bundles verified on the same database, file volume, URL and DSN."
