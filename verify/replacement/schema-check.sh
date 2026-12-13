# Disposable PostgreSQL only. Hash definitions and migration history in one
# consistent snapshot. Exclude changing table statistics and sequence values.
schema_digest() {
  compose exec -T postgres psql -XqAt -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL' | sha256sum | cut -d' ' -f1
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog;
WITH namespaces AS (
  SELECT oid FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema'
), relations AS (
  SELECT * FROM pg_class WHERE relnamespace IN (SELECT oid FROM namespaces)
), objects AS (
  SELECT 'namespace' AS kind, to_jsonb(n) AS definition FROM pg_namespace n WHERE oid IN (SELECT oid FROM namespaces)
  UNION ALL SELECT 'relation', to_jsonb(r) - ARRAY['relpages','reltuples','relallvisible','relallfrozen','relfrozenxid','relminmxid','relfilenode'] FROM relations r
  UNION ALL SELECT 'column', to_jsonb(a) FROM pg_attribute a WHERE attrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'default', to_jsonb(d) FROM pg_attrdef d WHERE adrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'constraint', to_jsonb(c) FROM pg_constraint c WHERE connamespace IN (SELECT oid FROM namespaces)
  UNION ALL SELECT 'index', to_jsonb(i) FROM pg_index i WHERE indrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'partition', to_jsonb(p) FROM pg_partitioned_table p WHERE partrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'inheritance', to_jsonb(i) FROM pg_inherits i WHERE inhparent IN (SELECT oid FROM relations)
  UNION ALL SELECT 'sequence', to_jsonb(s) FROM pg_sequence s WHERE seqrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'function', to_jsonb(p) FROM pg_proc p WHERE pronamespace IN (SELECT oid FROM namespaces)
  UNION ALL SELECT 'trigger', to_jsonb(t) FROM pg_trigger t WHERE tgrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'rule', to_jsonb(r) FROM pg_rewrite r WHERE ev_class IN (SELECT oid FROM relations)
  UNION ALL SELECT 'policy', to_jsonb(p) FROM pg_policy p WHERE polrelid IN (SELECT oid FROM relations)
  UNION ALL SELECT 'type', to_jsonb(t) FROM pg_type t WHERE typnamespace IN (SELECT oid FROM namespaces)
  UNION ALL SELECT 'enum', to_jsonb(e) FROM pg_enum e
  UNION ALL SELECT 'extension', to_jsonb(e) FROM pg_extension e
  UNION ALL SELECT 'migration', to_jsonb(m) FROM public.django_migrations m
)
SELECT kind, definition FROM objects ORDER BY kind COLLATE "C", definition::text COLLATE "C";
COMMIT;
SQL
}

# Count only the server's statement headers. Keep the SQL out of test output.
ddl_count() {
  docker logs "$db_container" 2>&1 | awk '/LOG:  (statement:|execute [^:]+:)/ {n++} END {print n+0}'
}

record_cutover_schema() {
  [[ "$(compose exec -T postgres psql -XqAt -U postgres -d postgres -c 'SHOW log_statement')" == ddl ]]
  before_ddl="$(ddl_count)"
  (( before_ddl > 0 ))
  before_schema="$(schema_digest)"
  [[ "$before_schema" =~ ^[a-f0-9]{64}$ ]]
}

verify_cutover_schema() {
  local after_schema after_ddl
  after_schema="$(schema_digest)"
  after_ddl="$(ddl_count)"
  if [[ "$before_schema" != "$after_schema" || "$before_ddl" != "$after_ddl" ]]; then
    printf 'Cutover changed schema or executed DDL. Digest %s -> %s, DDL count %s -> %s.\n' \
      "$before_schema" "$after_schema" "$before_ddl" "$after_ddl" >&2
    return 1
  fi
  echo "Unchanged PostgreSQL schema and migration history ($after_schema), no additional DDL."
}
