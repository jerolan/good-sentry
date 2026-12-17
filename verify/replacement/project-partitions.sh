# The pinned blank reference creates four Monday ranges with two buckets each.
verify_project_partitions() {
  local actual
  actual=$(compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL'
BEGIN READ ONLY;
SET LOCAL TIME ZONE 'UTC';
WITH parents AS (
  SELECT unnest(ARRAY['projects_issueeventprojecthourlystatistic',
                      'projects_transactioneventprojecthourlystatistic']) AS name
), weeks AS (
  SELECT name, offset_week, date_trunc('week', CURRENT_TIMESTAMP) + interval '7 days' * offset_week AS monday
  FROM parents CROSS JOIN generate_series(-1,3) offset_week
), valid AS (
  SELECT name, offset_week
  FROM weeks
  JOIN pg_inherits w ON w.inhparent = name::regclass
  JOIN pg_class c ON c.oid = w.inhrelid AND c.relname = name || '_' || to_char(monday,'YYYYMMDD')
  WHERE pg_get_partkeydef(c.oid) = 'HASH (organization_id)'
    AND pg_get_expr(c.relpartbound,c.oid) = format('FOR VALUES FROM (%L) TO (%L)', monday, monday + interval '7 days')
    AND (SELECT array_agg(pg_get_expr(b.relpartbound,b.oid) ORDER BY pg_get_expr(b.relpartbound,b.oid))
         FROM pg_inherits h JOIN pg_class b ON b.oid=h.inhrelid WHERE h.inhparent=c.oid)
      = ARRAY['FOR VALUES WITH (modulus 2, remainder 0)', 'FOR VALUES WITH (modulus 2, remainder 1)']
)
SELECT count(*) FILTER (WHERE offset_week >= 0), count(*) FILTER (WHERE offset_week = -1),
       (SELECT count(*) FROM parents JOIN pg_inherits i ON i.inhparent = name::regclass)
FROM valid;
COMMIT;
SQL
)
  echo "ProjectPartitions current/future, previous, total: $actual"
  [[ "$actual" == "$1" ]]
}
