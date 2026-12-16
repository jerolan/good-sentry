#!/usr/bin/env bash
# Run from a Linux Docker host with Python 3 and OpenSSL.
set -euo pipefail
umask 077
[[ $# == 0 || ($# == 1 && ($1 == --webauthn || $1 == --organization-selection || $1 == --organization-policy)) ]] || exit 2
keys=
if [[ ${1:-} == --webauthn ]]; then keys=1; fi
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../.."
reference=$(awk '/image: glitchtip/{print $2}' verify/reference/compose.yaml)
postgres=postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
for image in "$reference" "$postgres"; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"
done
candidate="goodsentry-password:$(openssl rand -hex 8)"
cleanup() {
  if [[ -n "${client:-}" ]]; then kill "$client" 2>/dev/null || true; wait "$client" || true; fi
  if [[ -n "${syncdir:-}" ]]; then
    rm -f -- "$syncdir"/{phase,done,fixture,activity.json}
    rmdir "$syncdir"
  fi
  for id in "${app:-}" "${db:-}"; do
    if [[ -n "$id" ]]; then docker stop "$id" >/dev/null || true; fi
  done
  docker image rm "$candidate" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker build -t "$candidate" .
docker image inspect "$candidate" --format 'Password candidate {{.Id}}'

FIXTURE_PASSWORD=$(openssl rand -hex 24)
PORTAL_PASSWORD=$(openssl rand -hex 24)
POSTGRES_PASSWORD=$(openssl rand -hex 24)
SECRET_KEY=$(openssl rand -hex 40)
export FIXTURE_PASSWORD PORTAL_PASSWORD POSTGRES_PASSWORD SECRET_KEY
db=$(docker run --rm --pull never -d --tmpfs /var/lib/postgresql:rw,size=384m \
  -p 127.0.0.1::8000 -e POSTGRES_PASSWORD "$postgres")
PUBLIC_URL=http://$(docker port "$db" 8000/tcp)
if [[ -n "$keys" ]]; then PUBLIC_URL=${PUBLIC_URL/127.0.0.1/localhost}; fi
export PUBLIC_URL DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@127.0.0.1:5432/postgres?sslmode=disable"
common=(--rm --pull never --network "container:$db" --tmpfs /tmp --log-driver none)
sql() {
  docker exec -e PGOPTIONS=-cdefault_transaction_read_only=on "$db" \
    psql -XAtq -U postgres -v ON_ERROR_STOP=1 -c "$1"
}
schema() {
  docker exec "$db" pg_dump -U postgres --schema-only --restrict-key=localcheck postgres | sha256sum
}
stop_writer() {
  docker stop "$app" >/dev/null
  test -z "$(docker ps -q --filter id="$app")"
  app=
}
wait_http() {
  for i in {1..55}; do
    if curl -fs --noproxy '*' -o /dev/null "$PUBLIC_URL/$1"; then return; fi
    sleep 1
  done
  return 1
}
ref=("${common[@]}" -e DATABASE_URL -e SECRET_KEY -e EMAIL_URL=consolemail:// \
  -e GLITCHTIP_DOMAIN="$PUBLIC_URL" -e VALKEY_URL=)
start_reference() {
  app=$(docker run "${ref[@]}" -d \
    -e ENABLE_USER_REGISTRATION="$signup" -e ENABLE_SOCIAL_APPS_USER_REGISTRATION="$signup" \
    -e ENABLE_ORGANIZATION_CREATION="${creation:-true}" -e ALLOWED_HOSTS=127.0.0.1,localhost "$reference")
  wait_http ""
}
for i in {1..40}; do docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null && break; sleep 1; done
test "$(sql "SELECT count(*) FROM pg_tables WHERE schemaname='public'")" = 0
docker run "${ref[@]}" "$reference" ./bin/run-migrate.sh >/dev/null 2>&1
docker run "${ref[@]}" "$reference" ./manage.py migrate --check >/dev/null 2>&1
before=$(schema)
signup=true
gateway=$(docker inspect -f '{{.NetworkSettings.Networks.bridge.Gateway}}' "$db")
start_candidate() {
app=$(docker run "${common[@]}" -d --read-only \
  -e GOODSENTRY_SIGNIN_PROXY_CIDRS="$gateway/32" -e DATABASE_URL -e PUBLIC_URL \
  -e ENABLE_ORGANIZATION_CREATION="${creation:-true}" -e GOODSENTRY_ENABLE_USER_REGISTRATION=false -e PORT=8000 -e PORTAL_USER=local -e PORTAL_PASSWORD "$candidate" serve)
wait_http healthz
}
if [[ ${1:-} == --organization-selection ]]; then
  syncdir=$(mktemp -d)
  export PROJECT_FIXTURE="$syncdir/fixture" PROJECT_ACTIVITY="$syncdir/activity.json"
  (cd "$here/../reference/fixture" && GOWORK=off go build -mod=readonly -trimpath -ldflags="-s -w" -o "$PROJECT_FIXTURE" .)
  start_reference
  node "$here/organization-selection.cjs" reference
  stop_writer
  signup=false
  start_candidate
  node "$here/organization-selection.cjs" candidate
  stop_writer
  start_reference
  node "$here/organization-selection.cjs" return
  test "$before" = "$(schema)"
  echo "Schema unchanged $before"
  exit 0
fi
if [[ ${1:-} == --organization-policy ]]; then
  creation=false
  start_reference
  node "$here/organization-policy.cjs" reference
  stop_writer
  signup=false
  start_candidate
  node "$here/organization-policy.cjs" closed
  stop_writer
  creation=true
  start_candidate
  node "$here/organization-policy.cjs" open
  stop_writer
  start_reference
  node "$here/organization-policy.cjs" return
  test "$before" = "$(schema)"
  echo "Schema unchanged $before"
  exit 0
fi
RECOVERY_FIXTURE=$(openssl rand -hex 24)
export RECOVERY_FIXTURE
export MFA_SEED=$(python3 -c "import base64,secrets;print(base64.b32encode(secrets.token_bytes(20)).decode())")
docker run "${ref[@]}" -i -e RECOVERY_FIXTURE -e MFA_SEED -e FIXTURE_PASSWORD "$reference" ./manage.py shell >/dev/null 2>&1 <<'PY'
import os
from django.contrib.auth import get_user_model
from allauth.mfa.models import Authenticator
from allauth.account.models import EmailAddress
for name in ["plain","factor"]:
    u=get_user_model().objects.create_user(name+"@example.com",os.environ['FIXTURE_PASSWORD'])
    if name=="plain":
        EmailAddress.objects.create(user=u,email=u.email,verified=True,primary=True)
    if name=="factor":
        Authenticator.objects.create(user=u,type="totp",data={"secret":os.environ["MFA_SEED"]})
        Authenticator.objects.create(user=u,type="recovery_codes",data={"migrated_codes":[os.environ["RECOVERY_FIXTURE"][i:i+16] for i in (0,16,32)]})

PY
check_session() {
  if [[ -z "$keys" ]]; then
    python3 -B "$here/password-session.py" "$1"
    return
  fi
  printf '%s' "$1" > "$syncdir/phase"
  for i in {1..120}; do
    if [[ -f "$syncdir/done" && $(cat "$syncdir/done") == "$1" ]]; then return; fi
    kill -0 "$client" 2>/dev/null || return 1
    sleep 0.5
  done
  return 1
}
start_reference
if [[ -n "$keys" ]]; then
  syncdir=$(mktemp -d)
  node "$here/key-session.cjs" "$syncdir" &
  client=$!
fi
check_session reference
stop_writer
start_candidate
check_session candidate
stop_writer
start_reference
check_session return
if [[ -n "$keys" ]]; then wait "$client"; client=; fi
test "$before" = "$(schema)"
echo "Schema unchanged $before"
