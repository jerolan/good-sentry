start_active_http_target() {
  local peer="$1" target
  target="$(compose ps -q "$peer")"
  [[ "$target" =~ ^[a-f0-9]{64}$ && -z "$probe_target" ]]
  probe_target="$(docker run --detach --read-only --network "container:$target" \
    --user "$(id -u):$(id -g)" --cap-drop ALL --security-opt no-new-privileges \
    --mount "type=bind,src=$responder,dst=/fixture.py,readonly" \
    --mount "type=bind,src=$target_state,dst=/fixture-state,readonly" \
    --entrypoint python3 \
    glitchtip/glitchtip:7.0.0@sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01 \
    /fixture.py /fixture-state/mode)"
  [[ "$probe_target" =~ ^[a-f0-9]{64}$ ]]
  for attempt in $(seq 1 20); do
    if docker exec "$probe_target" python3 -c 'from urllib.request import urlopen; assert urlopen("http://127.0.0.1:18082/_fixture/ready", timeout=1).status == 200' >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.2
  done
  echo "The explicitly local HTTP uptime target did not become ready." >&2
  return 1
}
stop_active_http_target() {
  if [[ -n "$probe_target" ]]; then
    [[ "$probe_target" =~ ^[a-f0-9]{64}$ ]]
    docker rm --force "$probe_target" >/dev/null
    probe_target=""
  fi
}
verify_active_http_statistics() {
  local organization values checks total
  organization="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["organization"]["id"])' "$1")"
  [[ "$organization" =~ ^[1-9][0-9]*$ ]]
  for attempt in $(seq 1 10); do
    values="$(compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 \
      -c "SELECT (SELECT count(*) FROM uptime_monitorcheck WHERE organization_id=$organization),
        (SELECT COALESCE(sum(count),0) FROM uptime_uptimecheckhourlystatistic WHERE organization_id=$organization)")"
    IFS='|' read -r checks total <<<"$values"
    if [[ "$checks" =~ ^[1-9][0-9]*$ && "$checks" == "$total" ]]; then
      echo "Active HTTP check history and stored hourly counts agree."
      return 0
    fi
    sleep 0.2
  done
  echo "Active HTTP hourly counts did not match the disposable organization history." >&2
  return 1
}

verify_tcp_port_target() {
  local side="$1" peer="$2" state="$3" accounts="$4"
  python3 -B "$here/tcp-port-monitor.py" "$side" initial "$url" "$state" "$accounts"
  stop_active_http_target
  python3 -B "$here/tcp-port-monitor.py" "$side" down "$url" "$state" "$accounts"
  start_active_http_target "$peer"
  python3 -B "$here/tcp-port-monitor.py" "$side" recovered "$url" "$state" "$accounts"
  python3 -B "$here/tcp-port-monitor.py" "$side" edit "$url" "$state" "$accounts"
}
