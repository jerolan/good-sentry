#!/usr/bin/env bash
# Run from a Linux Docker host with Chromium, Playwright Core and OpenSSL.
set -euo pipefail
umask 077
[[ $# == 0 || ($# == 1 && $1 == --global) ]] || exit 2
export OIDC_GLOBAL_TEST=${1:-}
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../.."
reference=$(awk '/image: glitchtip/{print $2}' verify/reference/compose.yaml)
postgres=postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
for image in "$reference" "$postgres"; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"
done
tls=$(mktemp -d)
candidate="goodsentry-oidc:${tls##*.}"
cleanup() {
  for id in "${app:-}" "${issuer:-}" "${db:-}"; do
    if [[ -n "$id" ]]; then docker stop "$id" >/dev/null || true; fi
  done
  docker image rm "$candidate" >/dev/null 2>&1 || true
  rm -f -- "$tls/idp.key" "$tls/idp.crt"
  if [[ -n "${factor:-}" ]]; then rm -f -- "$factor"; fi
  rmdir "$tls"
}
trap cleanup EXIT
docker build -t "$candidate" .
docker image inspect "$candidate" --format 'OIDC candidate {{.Id}}'
ISSUER_PORT=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
OIDC_FIXTURE_SECRET=$(openssl rand -hex 24)
FIXTURE_PASSWORD=$(openssl rand -hex 24)
PORTAL_PASSWORD=$(openssl rand -hex 24)
POSTGRES_PASSWORD=$(openssl rand -hex 24)
SECRET_KEY=$(openssl rand -hex 40)
export ISSUER_PORT OIDC_FIXTURE_SECRET FIXTURE_PASSWORD PORTAL_PASSWORD POSTGRES_PASSWORD SECRET_KEY
openssl req -nodes -new -x509 -newkey rsa:2048 -keyout "$tls/idp.key" -out "$tls/idp.crt" \
  -subj /CN=idp.example.test -days 1 -addext 'subjectAltName=DNS:idp.example.test' 2>/dev/null
chmod 644 "$tls/idp.crt"
PIN=$(openssl x509 -in "$tls/idp.crt" -noout -pubkey | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | openssl base64 -A)
export PIN
db=$(docker run --rm --pull never -d --tmpfs /var/lib/postgresql:rw,size=384m \
  --add-host idp.example.test:127.0.0.1 -p "127.0.0.1:$ISSUER_PORT:$ISSUER_PORT" \
  -p 127.0.0.1::8000 -e POSTGRES_PASSWORD "$postgres")
PUBLIC_URL=http://$(docker port "$db" 8000/tcp)
export PUBLIC_URL DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@127.0.0.1:5432/postgres?sslmode=disable"
common=(--rm --pull never --network "container:$db" --tmpfs /tmp --log-driver none)
issuer=$(docker run "${common[@]}" -d --user "$(id -u):$(id -g)" --read-only \
  -e ISSUER_PORT -e OIDC_FIXTURE_SECRET -e OIDC_GLOBAL_TEST -e PUBLIC_URL -v "$tls:/fixture:ro" \
  -v "$here/oidc-issuer.py:/issuer.py:ro" --entrypoint python "$reference" -B /issuer.py)
curl --noproxy '*' --cacert "$tls/idp.crt" --resolve "idp.example.test:$ISSUER_PORT:127.0.0.1" \
  --retry 6 --retry-delay 1 --retry-all-errors -fsS "https://idp.example.test:$ISSUER_PORT/.well-known/openid-configuration" -o /dev/null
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
  app=$(docker run "${ref[@]}" -d -v "$tls/idp.crt:/idp.crt:ro" -e SSL_CERT_FILE=/idp.crt \
    -e SOCIAL_AUTH_BLOCK_PRIVATE_IPS=false -e ENABLE_USER_REGISTRATION="$signup" -e ENABLE_SOCIAL_APPS_USER_REGISTRATION="${social:-$signup}" \
    -e ENABLE_ORGANIZATION_CREATION=true -e ALLOWED_HOSTS=127.0.0.1 "$reference")
  wait_http ""
}
for i in {1..40}; do docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null && break; sleep 1; done
test "$(sql "SELECT count(*) FROM pg_tables WHERE schemaname='public'")" = 0
docker run "${ref[@]}" "$reference" ./bin/run-migrate.sh >/dev/null 2>&1
docker run "${ref[@]}" "$reference" ./manage.py migrate --check >/dev/null 2>&1
before=$(schema)
signup=true
start_reference
python3 -B "$here/oidc-seed.py"
stop_writer
gateway=$(docker inspect -f '{{.NetworkSettings.Networks.bridge.Gateway}}' "$db")
start_candidate() {
app=$(docker run "${common[@]}" -d --read-only -e GOODSENTRY_OIDC_TRUSTED_EMAIL_ISSUER="$1" -v "$tls/idp.crt:/idp.crt:ro" -e SSL_CERT_FILE=/idp.crt \
  -e GOODSENTRY_OIDC_PRIVATE_ORIGIN="https://idp.example.test:$ISSUER_PORT" \
  -e GOODSENTRY_SIGNIN_PROXY_CIDRS="$gateway/32" -e DATABASE_URL -e PUBLIC_URL \
  -e ENABLE_SOCIAL_APPS_USER_REGISTRATION="${2:-false}" -e GOODSENTRY_ENABLE_USER_REGISTRATION=false -e PORT=8000 -e PORTAL_USER=local -e PORTAL_PASSWORD "$candidate" serve)
wait_http healthz
}
if [[ -n "$OIDC_GLOBAL_TEST" ]]; then
  # Configure the global provider only in the disposable reference.
  docker run "${ref[@]}" -i -e OIDC_FIXTURE_SECRET -e ISSUER_PORT "$reference" ./manage.py shell <<'PY'
from django.apps import apps
import os
apps.get_model("socialaccount", "SocialApp").objects.create(
    name="Nimbus", provider="openid_connect", provider_id="nimbus",
    client_id="isolated-client", secret=os.environ["OIDC_FIXTURE_SECRET"],
    settings={"server_url": "https://idp.example.test:" + os.environ["ISSUER_PORT"]})
PY
  signup=false
  social=true
  start_reference
  unset LINKED_ID
  node "$here/oidc-linked.cjs" reference
  LINKED_ID=$(sql "SELECT id FROM users_user WHERE email='linked@example.com'")
  [[ "$LINKED_ID" =~ ^[0-9]+$ ]]
  export LINKED_ID
  stop_writer
  start_candidate ""
  node "$here/oidc-linked.cjs" candidate
  test "$(sql "SELECT count(*) FROM users_user")" = 2
  stop_writer
  start_candidate "https://idp.example.test:$ISSUER_PORT" true
  GLOBAL_SIGNUP=1 node "$here/oidc-linked.cjs" candidate
  NEW_ID=$(sql "SELECT id FROM users_user WHERE email='member@example.com'")
  [[ "$NEW_ID" =~ ^[0-9]+$ ]]
  export NEW_ID
  stop_writer
  social=false
  start_reference
  node "$here/oidc-linked.cjs" return
  test "$(sql "SELECT count(*) FROM socialaccount_socialaccount WHERE user_id=$LINKED_ID AND provider='nimbus'")" = 1
  test "$(sql "SELECT count(*) FROM organizations_ext_organizationuser WHERE user_id=$LINKED_ID")" = 0
  test "$before" = "$(schema)"
  test "$(sql "SELECT count(*) FROM users_user")" = 3
  test "$(sql "SELECT count(*) FROM organizations_ext_organizationuser WHERE user_id=$NEW_ID")" = 0
  test "$(sql "SELECT count(*) FROM users_user u JOIN account_emailaddress e ON e.user_id=u.id AND e.email=u.email
     JOIN socialaccount_socialaccount s ON s.user_id=u.id AND s.provider='nimbus'
     WHERE u.id IN ($LINKED_ID,$NEW_ID) AND e.primary AND e.verified AND left(u.password,1)='!'
     AND u.is_active AND NOT u.is_staff AND NOT u.is_superuser")" = 2
  echo "Global account retained without membership, Schema unchanged $before"
  exit 0
fi
signup=false
start_reference
unset LINKED_ID
node "$here/oidc-linked.cjs" reference
LINKED_ID=$(sql "SELECT id FROM users_user WHERE email='linked@example.com'")
[[ "$LINKED_ID" =~ ^[0-9]+$ ]]
export LINKED_ID
check_member() {
  [[ "$1" =~ ^[0-9]+$ ]]
  test "$(sql "SELECT count(*) FROM users_user u
    JOIN account_emailaddress e ON e.user_id=u.id AND e.email=u.email AND e.verified AND e.primary
    JOIN organizations_ext_organizationuser m ON m.user_id=u.id AND m.role=0
    JOIN organizations_ext_organization o ON o.id=m.organization_id AND o.slug='pilot-lab'
    JOIN socialaccount_socialaccount s ON s.user_id=u.id AND s.uid=s.extra_data->'id_token'->>'sub'
    WHERE u.id=$1 AND u.is_active AND NOT u.is_staff AND NOT u.is_superuser
    AND left(u.password,1)='!' AND u.name=''")" = 1
  echo "Verified ordinary member $1 with primary verified address and unusable password"
}
check_member "$LINKED_ID"
stop_writer
start_candidate "https://idp.example.test:$ISSUER_PORT"
OIDC_EMPTY_CHECK=candidate python3 -B "$here/oidc-seed.py"
node "$here/oidc-linked.cjs" candidate
NEW_ID=$(sql "SELECT id FROM users_user WHERE email='member@example.com'")
[[ "$NEW_ID" =~ ^[0-9]+$ ]]
export NEW_ID
check_member "$NEW_ID"
stop_writer
start_candidate ""
node "$here/oidc-linked.cjs" tenant
test "$(sql "SELECT count(*) FROM account_emailaddress WHERE email='tenant@example.com' AND NOT verified")" = 1
echo "Tenant issuer granted membership without verifying a global address"
stop_writer
start_reference
OIDC_EMPTY_CHECK=return python3 -B "$here/oidc-seed.py"
factor=$(mktemp)
export OIDC_FACTOR_FILE="$factor"
node "$here/oidc-linked.cjs" return
node "$here/oidc-linked.cjs" mfa-reference
stop_writer
start_candidate "https://idp.example.test:$ISSUER_PORT"
node "$here/oidc-linked.cjs" mfa-candidate
stop_writer
start_reference
node "$here/oidc-linked.cjs" mfa-return
test "$(sql "SELECT count(*) FROM socialaccount_socialaccount WHERE user_id=$LINKED_ID")" = 1
check_member "$NEW_ID"
test "$(sql "SELECT count(*) FROM socialaccount_socialaccount")" = 3
test "$(sql "SELECT count(*) FROM users_user")" = 4
test "$before" = "$(schema)"
echo "Three distinct linked identities on return, Schema unchanged $before"
