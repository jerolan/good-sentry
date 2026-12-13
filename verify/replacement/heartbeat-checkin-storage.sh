verify_heartbeat_storage() {
  local expected="$1" transitions="$2" actual
  actual="$(compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQLHEARTBEATS'
WITH fixture AS (SELECT id FROM organizations_ext_organization WHERE slug = 'heartbeat-checkin-fixture'),
checks AS (
    SELECT date_trunc('hour', uuid_extract_timestamp(c.id), 'UTC') AS hour, count(*) AS occurrences
    FROM uptime_monitorcheck c JOIN fixture f ON c.organization_id = f.id
    GROUP BY hour
),
hourly AS (
    SELECT s.date AS hour, s.count AS occurrences
    FROM uptime_uptimecheckhourlystatistic s JOIN fixture f ON s.organization_id = f.id
)
SELECT
    (SELECT count(*) FROM uptime_monitorcheck c JOIN fixture f ON c.organization_id = f.id),
    (SELECT count(*) FROM uptime_monitorcheck c JOIN fixture f ON c.organization_id = f.id WHERE c.is_change),
    (SELECT COALESCE(sum(occurrences), 0) FROM hourly),
    NOT EXISTS (
        SELECT 1 FROM checks c FULL JOIN hourly h USING (hour)
        WHERE c.occurrences IS DISTINCT FROM h.occurrences
    );
SQLHEARTBEATS
)"
  [[ "$actual" == "$expected|$transitions|$expected|t" ]]
  printf 'Heartbeat check rows and hourly count both equal %s; recorded state transitions equal %s.\n' "$expected" "$transitions"
}

verify_heartbeat_partitions() {
  local attached
  attached="$(compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQLUPTIMEPARTITIONS'
SELECT count(*) = 2
FROM pg_inherits
JOIN pg_class c ON c.oid = inhrelid
JOIN pg_class p ON p.oid = inhparent
WHERE p.relname IN ('uptime_monitorcheck', 'uptime_uptimecheckhourlystatistic')
    AND c.relname = p.relname || '_' || to_char(date_trunc('week', CURRENT_TIMESTAMP AT TIME ZONE 'UTC') - interval '7 days', 'YYYYMMDD');
SQLUPTIMEPARTITIONS
)"
  [[ "$attached" == t ]] || return 1
  echo "GoodSentry attached the previous weekly heartbeat check and statistics ranges."
}
