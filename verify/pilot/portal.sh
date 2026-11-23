#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd -- "$here/../.." && pwd)"

usage() {
  printf 'Usage: %s start [PRIVATE_SUBNET] | verify RUN_DIR DIET_MARKER DIET_FRAME GUIA_MARKER GUIA_FRAME | stop RUN_DIR\n' "$0" >&2
  exit 2
}

if [[ -n "${DOCKER_HOST:-}" || -n "${DOCKER_CONTEXT:-}" ]] ||
  [[ "$(docker context inspect --format '{{.Endpoints.docker.Host}}')" != unix:///var/run/docker.sock ]]; then
  printf 'Use the local Docker socket with no context overrides.\n' >&2
  exit 2
fi

case "${1:-}" in
  start)
    [[ $# -le 2 ]] || usage
    subnet=""
    if [[ $# == 2 ]]; then
      subnet="$(python3 - "$2" <<'PY'
import ipaddress
import sys

subnet = ipaddress.IPv4Network(sys.argv[1])
private = ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")
if not any(subnet.subnet_of(ipaddress.IPv4Network(block)) for block in private):
    sys.exit("Supply a free RFC 1918 IPv4 subnet")
print(subnet)
PY
)"
    fi
    run="$(mktemp -d /tmp/goodsentry-pilot.XXXXXXXXXXXX)"
    ;;
  verify)
    [[ $# == 6 ]] || usage
    run="$2"
    ;;
  stop)
    [[ $# == 2 ]] || usage
    run="$2"
    ;;
  *) usage ;;
esac

if [[ ! "$run" =~ ^/tmp/goodsentry-pilot\.[a-zA-Z0-9]{12}$ || ! -O "$run" || -L "$run" ]]; then
  printf 'Use a pilot run directory created by this script.\n' >&2
  exit 2
fi

project="goodsentry-pilot-${run##*.}"
project="${project,,}"
image="$project:local"
migration="$project-migrate"
files=(-f "$root/verify/candidate/compose.yaml")
if [[ "$1" == start ]]; then
  python3 - "$image" > "$run/compose.env" <<'PY'
import secrets
import socket
import sys

with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    print("SMOKE_PORT=" + str(sock.getsockname()[1]))
print("SMOKE_PASSWORD=" + secrets.token_hex(24))
print("SMOKE_IMAGE=" + sys.argv[1])
PY
  if [[ -n "$subnet" ]]; then
    printf 'networks:\n  default:\n    ipam:\n      config:\n        - subnet: "%s"\n' "$subnet" > "$run/network.yaml"
  fi
fi
[[ -f "$run/compose.env" && ! -L "$run/compose.env" ]] || usage
if [[ -f "$run/network.yaml" && ! -L "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi

compose() {
  env -u SMOKE_PORT -u SMOKE_PASSWORD -u SMOKE_IMAGE docker compose \
    --env-file "$run/compose.env" --project-name "$project" "${files[@]}" "$@" </dev/null
}

cleanup() {
  if docker container inspect "$migration" --format '{{.Id}}' >/dev/null 2>&1; then
    docker container rm "$migration" >/dev/null
  fi
  compose down --volumes
  if docker image inspect "$image" --format '{{.Id}}' >/dev/null 2>&1; then
    docker image rm "$image" >/dev/null
  fi
  rm -f -- "$run/compose.env" "$run/network.yaml" "$run/dietapp.dsn" "$run/guia.dsn" "$run/projects.json"
  rmdir -- "$run"
}

case "$1" in
  start)
    printf 'RUN_DIR=%s\n' "$run"
    trap 'status=$?; if (( status != 0 )); then cleanup; fi' EXIT
    docker build -t "$image" "$root" </dev/null
    expected="$(docker image inspect --format '{{.Id}}' "$image")"
    printf 'GoodSentry image: %s\n' "$expected"
    compose up -d --wait --wait-timeout 90 postgres
    compose run --no-deps -T --name "$migration" app migrate
    actual="$(docker container inspect --format '{{.Image}}' "$migration")"
    [[ "$actual" == "$expected" ]]
    docker container rm "$migration" >/dev/null
    compose up -d --no-deps app
    actual="$(docker container inspect --format '{{.Image}}' "$(compose ps -q app)")"
    [[ "$actual" == "$expected" ]]
    printf 'Migration and server used the same image: %s\n' "$actual"
    python3 "$here/portal.py" setup "$run"
    ;;
  verify) python3 "$here/portal.py" verify "$run" "${@:3}" ;;
  stop) cleanup ;;
esac
