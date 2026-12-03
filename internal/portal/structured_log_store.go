package portal

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const insertStructuredLogsSQL = `
WITH target AS (
	SELECT project.id AS project_id, project.organization_id
	FROM projects_project project
	JOIN organizations_ext_organization organization ON organization.id = project.organization_id
	WHERE project.id = $1 AND NOT project.is_deleted AND NOT organization.is_deleted
), input AS MATERIALIZED (
	SELECT *
	FROM jsonb_to_recordset($2::jsonb) AS batch(
		id uuid, hour timestamptz, level smallint, body text, service text, environment text,
		host text, trace_id uuid, span_id bigint, severity_number smallint, data jsonb
	)
), inserted AS (
	INSERT INTO logs_logevent (id, organization_id, project_id, level, body, service, environment,
		host, trace_id, span_id, severity_number, data)
	SELECT input.id, target.organization_id, target.project_id, input.level, input.body, input.service,
		input.environment, input.host, input.trace_id, input.span_id, input.severity_number, input.data
	FROM target CROSS JOIN input
	RETURNING id, organization_id, project_id, level, service, environment, host
), log_buckets AS (
	SELECT inserted.*, input.hour,
		CASE WHEN inserted.service = '' THEN 0 ELSE get_byte(decode(md5(inserted.service), 'hex'), 0) END AS service_bucket,
		CASE WHEN inserted.environment = '' THEN 0 ELSE get_byte(decode(md5(inserted.environment), 'hex'), 0) END AS environment_bucket
	FROM inserted JOIN input ON input.id = inserted.id
), hourly AS (
	INSERT INTO projects_logprojecthourlystatistic (
		date, project_id, organization_id, level, service_bucket, environment_bucket, count
	)
	SELECT hour, project_id, organization_id, level, service_bucket, environment_bucket, count(*)::integer
	FROM log_buckets
	GROUP BY hour, project_id, organization_id, level, service_bucket, environment_bucket
	ORDER BY hour, project_id, organization_id, level, service_bucket, environment_bucket
	ON CONFLICT (project_id, organization_id, date, level, service_bucket, environment_bucket)
	DO UPDATE SET count = projects_logprojecthourlystatistic.count + EXCLUDED.count
), resources AS (
	INSERT INTO logs_logresource (organization_id, name, type, first_seen, last_seen)
	SELECT DISTINCT inserted.organization_id, resource.name, resource.type, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
	FROM inserted
	CROSS JOIN LATERAL (VALUES (inserted.service, 'service'), (inserted.environment, 'environment'),
		(inserted.host, 'host')) AS resource(name, type)
	WHERE resource.name <> ''
	ORDER BY inserted.organization_id, resource.name, resource.type
	ON CONFLICT (organization_id, name, type) DO UPDATE SET last_seen = EXCLUDED.last_seen
)
SELECT count(*) FROM inserted
`

func (s *glitchTipV7Store) saveStructuredLogEnvelope(ctx context.Context, projectID int64, items []json.RawMessage) (bool, error) {
	return s.saveStructuredLogs(ctx, projectID, func(policy EventScrubPolicy, now time.Time) []structuredLogInsert {
		return policy.structuredEnvelopeLogs(items, now)
	})
}

func (s *glitchTipV7Store) saveStructuredLogs(ctx context.Context, projectID int64, normalize func(EventScrubPolicy, time.Time) []structuredLogInsert) (bool, error) {
	var saved bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var projectScrub json.RawMessage
		err := tx.QueryRow(ctx, `
			SELECT project.scrub_config
			FROM projects_project project
			JOIN organizations_ext_organization organization ON organization.id = project.organization_id
			WHERE project.id = $1 AND NOT project.is_deleted AND NOT organization.is_deleted
			FOR SHARE OF project`, projectID).Scan(&projectScrub)
		if err != nil {
			return err
		}
		policy := s.scrubPolicy
		if len(projectScrub) != 0 && string(projectScrub) != "null" {
			policy, err = ParseEventScrubPolicy(string(projectScrub))
			if err != nil {
				return errors.New("invalid project log scrubbing policy")
			}
		}
		logs := normalize(policy, time.Now())
		if len(logs) == 0 {
			return nil
		}
		payload, err := json.Marshal(logs)
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, insertStructuredLogsSQL, projectID, payload).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return pgx.ErrNoRows
		}
		saved = true
		return nil
	})
	return saved, err
}
