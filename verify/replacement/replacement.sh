#!/usr/bin/env bash
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd -- "$here/../.." && pwd)"
reference="$root/verify/reference/reference.sh"
[[ $# -le 1 ]] || { echo "Usage: $0 [PRIVATE_SUBNET]" >&2; exit 2; }

scratch="$(mktemp -d /tmp/goodsentry-replacement.XXXXXXXXXXXX)"
run=""
export CANDIDATE_IMAGE="goodsentry-replacement:${scratch##*.}"
compose() {
  local project="goodsentry-ref-${run##*.}"
  local files=(-f "$root/verify/reference/compose.yaml" -f "$here/compose.yaml")
  if [[ -f "$run/network.yaml" ]]; then files+=(-f "$run/network.yaml"); fi
  env -u REFERENCE_PORT -u REFERENCE_SECRET_KEY -u REFERENCE_DATABASE_PASSWORD \
    docker compose --env-file "$run/compose.env" --project-name "${project,,}" "${files[@]}" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n "$run" ]]; then
    if (( status != 0 )); then
      compose ps >&2 || true
      compose logs --no-color candidate >&2 || true
    fi
    compose rm --stop --force candidate >/dev/null 2>&1 || true
    bash "$reference" stop "$run" || { (( status != 0 )) || status=1; }
  fi
  docker image rm "$CANDIDATE_IMAGE" >/dev/null 2>&1 || true
  rm -f -- "$scratch/start.log" "$scratch/fixture" "$scratch/state.json"
  rmdir -- "$scratch"
  exit "$status"
}
trap cleanup EXIT

if bash "$reference" start "$@" >"$scratch/start.log" 2>&1; then
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
else
  run="$(sed -n 's/^Run directory: //p' "$scratch/start.log" | head -n 1)"
  tail -n 20 "$scratch/start.log" >&2
  exit 1
fi
url="$(bash "$reference" info "$run")"
docker build -t "$CANDIDATE_IMAGE" "$root"
docker image inspect "$CANDIDATE_IMAGE" --format 'GoodSentry candidate {{.Id}}'
(cd "$root/verify/reference/fixture" && GOWORK=off go build -mod=readonly -trimpath -o "$scratch/fixture" .)
db_container="$(compose ps -q postgres)"
[[ -n "$db_container" ]]

check() {
  python3 "$here/check.py" "$1" "$url" "$run" "$scratch"
}

check reference
compose stop -t 30 web
[[ -z "$(compose ps -q web)" ]]
compose run --rm --no-deps candidate migrate
compose up -d --no-deps candidate
check candidate
compose stop -t 30 candidate
[[ -z "$(compose ps -q candidate)" ]]
compose up -d --no-deps web
check return
[[ "$db_container" == "$(compose ps -q postgres)" ]]
echo "Replacement passed with one unchanged PostgreSQL container, public URL and SDK DSN."
