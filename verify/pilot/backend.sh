#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 5 ]]; then
  printf 'Usage: %s dietapp|guia RUN_DIR ISOLATED_CHECKOUT PORT ABSOLUTE_BUN_PATH\n' "$0" >&2
  exit 2
fi
backend="$1"
run="$2"
checkout="$3"
port="$4"
bun="$5"
[[ "$backend" == dietapp || "$backend" == guia ]]
[[ "$run" =~ ^/tmp/goodsentry-pilot\.[a-zA-Z0-9]{12}$ && -O "$run" && ! -L "$run" ]]
[[ "$port" =~ ^[1-9][0-9]{3,4}$ && "$port" -le 65535 ]]
[[ "$bun" == /* && -x "$bun" ]]
cd -- "$checkout"

for file in .env .env.local .env.development .env.development.local; do
  if [[ -e "$file" || -L "$file" ]]; then
    printf 'Refusing to start a pilot backend with an environment file.\n' >&2
    exit 2
  fi
done

# The DSN is passed through the deliberately empty server environment only.
# Its value is never placed in the launcher's argument list or displayed.
exec env -i HOME="$HOME" PATH="/usr/bin:/bin" NEXT_TELEMETRY_DISABLED=1 \
  GOODSENTRY_PILOT=1 bash -c '
    set -euo pipefail
    dsn_file="$1/$2.dsn"
    [[ -f "$dsn_file" && ! -L "$dsn_file" ]]
    SENTRY_DSN="$(python3 - "$1" "$2" <<\PY
import json
import sys
from pathlib import Path
from urllib.parse import urlsplit

run = Path(sys.argv[1])
backend = sys.argv[2]
port = next(line.split("=", 1)[1] for line in
            (run / "compose.env").read_text().splitlines() if line.startswith("SMOKE_PORT="))
project = json.loads((run / "projects.json").read_text())[backend]
dsn = (run / f"{backend}.dsn").read_text().strip()
try:
    parsed = urlsplit(dsn)
    local = (parsed.scheme == "http" and parsed.hostname == "127.0.0.1" and
             parsed.port == int(port) and parsed.username and not parsed.password and
             parsed.path == "/" + project.rsplit("/", 1)[1] and
             not parsed.query and not parsed.fragment)
except ValueError:
    local = False
if not local:
    sys.exit("Invalid local pilot DSN")
print(dsn)
PY
)"
    export SENTRY_DSN
    exec "$4" --bun node_modules/next/dist/bin/next dev --hostname 127.0.0.1 --port "$3"
  ' _ "$run" "$backend" "$port" "$bun"
