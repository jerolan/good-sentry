BEGIN READ ONLY;
SELECT json_build_object(
  'id', e.id, 'event_id', e.event_id, 'timestamp', to_char(e.timestamp AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
  'issue_id', e.issue_id, 'organization_id', e.organization_id, 'release_id', e.release_id,
  'type', e.type, 'level', e.level, 'title', e.title, 'transaction', coalesce(e.transaction,''),
  'data', e.data::text, 'tags', coalesce(e.tags::text,'{}'), 'hashes', coalesce(array_to_json(e.hashes)::text,'[]')
)
FROM issue_events_issueevent e JOIN issue_events_issue i ON i.id=e.issue_id
JOIN projects_project project ON project.id=i.project_id
JOIN organizations_ext_organization o ON o.id=project.organization_id
WHERE o.slug='recheck-sdk' AND project.slug='synthetic-backend'
AND e.event_id=:'event'::uuid AND i.id=:'issue'::bigint
AND e.type=1 AND e.title LIKE '%goodsentry reference: synthetic backend exception%'
AND octet_length(e.data::text)+octet_length(coalesce(e.tags::text,'{}'))+
    octet_length(coalesce(array_to_json(e.hashes)::text,'[]')) <= 1048576;
COMMIT;
