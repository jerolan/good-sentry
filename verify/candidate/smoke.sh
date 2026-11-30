#!/usr/bin/env bash
set -euo pipefail
umask 077
export GLITCHTIP_PII_SCRUB_DEFAULT='{"enabled":true,"scrub_emails":true,"safe_keys":["safe_token"]}'
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd -- "$here/../.." && pwd)"
fixture="${1:-}"
[[ $# -le 1 ]] || { echo "Usage: $0 [FIXTURE_BINARY]" >&2; exit 2; }
run="$(mktemp -d /tmp/goodsentry-smoke.XXXXXXXXXXXX)"
project="goodsentry-smoke-${run##*.}"
project="${project,,}"
image="$project:local"
files=(-f "$here/compose.yaml")
python3 - "$image" > "$run/env" <<'PY'
import secrets, socket, sys
with socket.socket() as sock, socket.socket() as receiver_sock:
    sock.bind(("127.0.0.1", 0))
    receiver_sock.bind(("127.0.0.1", 0))
    port = sock.getsockname()[1]
    receiver_port = receiver_sock.getsockname()[1]
print("SMOKE_PORT=" + str(port))
print("RECEIVER_PORT=" + str(receiver_port))
print("SMOKE_PASSWORD=" + secrets.token_hex(24))
print("SMOKE_IMAGE=" + sys.argv[1])
PY
compose() { env -u SMOKE_PORT -u SMOKE_PASSWORD -u SMOKE_IMAGE -u RECEIVER_PORT docker compose --env-file "$run/env" -p "$project" "${files[@]}" "$@"; }
cleanup() {
  status=$?
  trap - EXIT
  if (( status != 0 )); then compose logs --no-color >&2 || true; fi
  compose down --volumes --remove-orphans || true
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf -- "$run"
  exit "$status"
}
trap cleanup EXIT
if [[ -n "${SMOKE_SUBNET:-}" ]]; then
  subnet="$(python3 - "$SMOKE_SUBNET" <<'PY'
import ipaddress, sys
net = ipaddress.IPv4Network(sys.argv[1])
if not any(net.subnet_of(ipaddress.IPv4Network(block)) for block in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
    sys.exit("SMOKE_SUBNET must be an unused RFC 1918 IPv4 subnet")
print(net)
PY
)"
  printf 'networks:\n  default:\n    ipam:\n      config:\n        - subnet: "%s"\n' "$subnet" > "$run/network.yaml"
  files+=(-f "$run/network.yaml")
fi
if [[ -z "$fixture" ]]; then
  fixture="$run/fixture"
  (cd "$root/verify/reference/fixture" && GOWORK=off go build -mod=readonly -trimpath -o "$fixture" .)
fi
[[ -x "$fixture" ]] || { echo "Fixture must be an executable binary" >&2; exit 1; }
fixture="$(realpath "$fixture")"
export GOODSENTRY_COMPRESSION_FIXTURE="$run/compress"
(cd "$root" && GOWORK=off go build -mod=readonly -trimpath -o "$GOODSENTRY_COMPRESSION_FIXTURE" ./verify/fixtures/compress)
CGO_ENABLED=0 go build -trimpath -o "$run/receiver" "$root/verify/webhook/receiver.go"
chmod 755 "$run/receiver"
printf "services:\n  receiver:\n    image: %s\n    entrypoint: [/receiver]\n    volumes: [\"%s:/receiver:ro\"]\n    ports: [\"127.0.0.1:%s:8090\"]\n" "$image" "$run/receiver" "$(sed -n 's/^RECEIVER_PORT=//p' "$run/env")" > "$run/receiver.yaml"
files+=(-f "$run/receiver.yaml")
docker build -t "$image" "$root"
image_id="$(docker image inspect --format '{{.Id}}' "$image")"
echo "Candidate image: $image_id"
check_image() {
  actual="$(docker inspect --format '{{.Image}}' "$(compose ps -q app)")"
  [[ "$actual" == "$image_id" ]] || { echo "Application image differs from candidate" >&2; exit 1; }
  echo "Application container image: $actual"
}
compose up -d --wait --wait-timeout 90 postgres
compose run --rm --no-deps app migrate
compose run --rm --no-deps app migrate
compose exec -T postgres psql -U postgres -d postgres -v ON_ERROR_STOP=1 -q <<'SQL'
INSERT INTO teams (organization_id, slug)
SELECT id, 'portal-attach' FROM organizations WHERE slug = 'workspace';
INSERT INTO organizations (name, slug) VALUES ('Other Workspace', 'other-workspace');
INSERT INTO teams (organization_id, slug)
SELECT id, 'portal-foreign' FROM organizations WHERE slug = 'other-workspace';
SQL
compose up -d --no-deps app receiver
check_image
python3 -B "$here/check.py" create "$run/env" "$fixture" "$run/state.json"
compose restart app
check_image
python3 -B "$here/check.py" verify "$run/env" "$fixture" "$run/state.json"
echo "Candidate public functional smoke passed."
