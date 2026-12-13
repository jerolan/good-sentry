# The caller supplies its disposable compose project and candidate image.
start_candidate() {
  local names
  [[ -z "$(compose ps -q web)" ]]
  [[ -z "$(compose ps -aq candidate)" ]]
  compose up -d --no-deps candidate
  candidate_id="$(compose ps -q candidate)"
  [[ "$candidate_id" =~ ^[a-f0-9]{64}$ ]]
  [[ "$(docker inspect --format '{{.Image}}' "$candidate_id")" == "$(docker image inspect --format '{{.Id}}' "$CANDIDATE_IMAGE")" ]]
  [[ "$(docker inspect --format '{{.Path}} {{join .Args " "}}' "$candidate_id")" == '/goodsentry serve' ]]
  names="$(docker inspect --format '{{range .Config.Env}}{{println (index (split . "=") 0)}}{{end}}' "$candidate_id")"
  if grep -Fxq GOODSENTRY_STORAGE <<<"$names"; then
    echo "Unexpected storage selector in the candidate." >&2
    return 1
  fi
}

stop_candidate() {
  [[ -z "$(compose ps -q web)" ]]
  [[ "$(compose ps -aq candidate)" == "$candidate_id" ]]
  [[ "$(docker inspect --format '{{.State.Running}} {{.RestartCount}}' "$candidate_id")" == 'true 0' ]]
  compose stop -t 30 candidate
  [[ -z "$(compose ps -q candidate)" ]]
  echo 'One candidate served the full interval using the default command without a storage selector or restart.'
}
