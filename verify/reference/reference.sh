#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"

usage() {
  printf 'Usage: %s start [PRIVATE_SUBNET] | info|logs|stop RUN_DIR\n' "$0" >&2
  exit 2
}

case "${1:-}" in
  start)
    [[ $# -le 2 ]] || usage
    if [[ $# == 2 ]]; then
      subnet="$(python3 -c '
import ipaddress, sys
net = ipaddress.IPv4Network(sys.argv[1]); private = ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")
if not any(net.subnet_of(ipaddress.IPv4Network(block)) for block in private):
    sys.exit("Supply an unused RFC 1918 IPv4 subnet")
print(net)' "$2")"
    fi
    run="$(mktemp -d /tmp/goodsentry-ref.XXXXXXXXXXXX)"
    python3 - > "$run/compose.env" <<'PY'
import secrets
import socket

with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    print("REFERENCE_PORT=" + str(sock.getsockname()[1]))
print("REFERENCE_SECRET_KEY=" + secrets.token_hex(32))
print("REFERENCE_DATABASE_PASSWORD=" + secrets.token_hex(24))
PY
    openssl rand -hex 24 > "$run/admin-password"
    if [[ -n "${subnet:-}" ]]; then
      cat > "$run/network.yaml" <<YAML
networks:
  default:
    ipam:
      config:
        - subnet: "$subnet"
YAML
    fi
    ;;
  info|logs|stop)
    [[ $# == 2 ]] || usage
    run="$2"
    ;;
  *) usage ;;
esac

if [[ ! "$run" =~ ^/tmp/goodsentry-ref\.[a-zA-Z0-9]{12}$ || ! -O "$run" || -L "$run" || ! -f "$run/compose.env" || -L "$run/compose.env" ]]; then
  printf 'Not a disposable reference directory created by this script: %s\n' "$run" >&2
  exit 2
fi
project="goodsentry-ref-${run##*.}"
project="${project,,}"
files=(-f "$here/compose.yaml")
if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
compose() {
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD docker compose --env-file "$run/compose.env" --project-name "$project" "${files[@]}" "$@"
}
port="$(sed -n 's/^REFERENCE_PORT=//p' "$run/compose.env")"
[[ "$port" =~ ^[0-9]+$ && "$port" != 8080 && "$port" != 5432 ]]
url="http://127.0.0.1:$port"

case "$1" in
  start)
    printf 'Run directory: %s\n' "$run" >&2
    trap 'printf "Reference startup failed. Inspect logs or run stop with %s.\n" "$run" >&2' ERR
    compose up -d
    for ((attempt=1; attempt<=90; attempt++)); do
      if curl --noproxy '*' --fail --silent --max-time 2 --output /dev/null "$url/"; then break; fi
      if ((attempt == 90)); then printf 'Reference web did not become ready.\n' >&2; exit 1; fi
      sleep 2
    done
    compose exec -T web ./manage.py migrate --check
    DJANGO_SUPERUSER_PASSWORD="$(cat "$run/admin-password")" compose exec -T -e DJANGO_SUPERUSER_PASSWORD web \
      ./manage.py createsuperuser --noinput --email reference@example.com
    printf 'Reference ready: %s\nRun directory: %s\nLogin: reference@example.com\nPassword file: %s/admin-password\n' "$url" "$run" "$run"
    ;;
  info) printf '%s\n' "$url" ;;
  logs) compose logs ;;
  stop)
    compose down --volumes
    rm -- "$run/compose.env" "$run/admin-password"
    if [[ -f "$run/network.yaml" ]]; then rm -- "$run/network.yaml"; fi
    rmdir -- "$run"
    ;;
esac
