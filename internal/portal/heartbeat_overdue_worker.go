package portal

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dueHeartbeatMonitorsSQL = `
SELECT m.id
FROM uptime_monitor m
JOIN organizations_ext_organization o ON o.id = m.organization_id
WHERE m.monitor_type = 'Heartbeat' AND m.interval BETWEEN 1 AND 86400
	AND NOT o.is_deleted AND o.event_throttle_rate < 100
	AND m.created <= $2::timestamptz
	AND floor((m.id + extract(epoch FROM $2::timestamptz - m.created)) / NULLIF(m.interval, 0))
		> floor((m.id + extract(epoch FROM $1::timestamptz - m.created)) / NULLIF(m.interval, 0))
ORDER BY m.id
FOR UPDATE OF m SKIP LOCKED
`

const storeOverdueHeartbeatChecksSQL = `
WITH missed AS MATERIALIZED (
	SELECT m.id, m.organization_id, m.cached_is_up, m.cached_last_change,
		LEAST(m.cached_consecutive_down + 1, GREATEST(m.confirmation_threshold, 1)) AS consecutive,
		CASE WHEN m.cached_consecutive_down + 1 >= GREATEST(m.confirmation_threshold, 1)
			THEN false ELSE m.cached_is_up END AS current_state
	FROM uptime_monitor m
	WHERE m.id = ANY ($1::bigint[])
		AND NOT EXISTS (
			SELECT 1 FROM uptime_monitorcheck c
			WHERE c.monitor_id = m.id AND c.organization_id = m.organization_id
				AND c.id >= $3::uuid
				AND uuid_extract_timestamp(c.id) >= $2::timestamptz - make_interval(secs => m.interval)
		)
),
recorded AS (
	INSERT INTO uptime_monitorcheck (id, organization_id, monitor_id, is_up, reason, is_change)
	SELECT uuidv7(), organization_id, id, false, NULL,
		current_state IS NOT NULL AND (cached_is_up IS DISTINCT FROM current_state OR cached_last_change IS NULL)
	FROM missed
	RETURNING id, organization_id, monitor_id, is_change
),
hourly AS (
	INSERT INTO uptime_uptimecheckhourlystatistic (organization_id, date, count)
	SELECT organization_id, date_trunc('hour', uuid_extract_timestamp(id), 'UTC'), count(*)
	FROM recorded
	GROUP BY organization_id, date_trunc('hour', uuid_extract_timestamp(id), 'UTC')
	ORDER BY organization_id, date_trunc('hour', uuid_extract_timestamp(id), 'UTC')
	ON CONFLICT (organization_id, date) DO UPDATE
	SET count = uptime_uptimecheckhourlystatistic.count + EXCLUDED.count
)
UPDATE uptime_monitor m
SET cached_is_up = overdue.current_state,
	cached_last_change = CASE WHEN recorded.is_change THEN uuid_extract_timestamp(recorded.id) ELSE m.cached_last_change END,
	cached_consecutive_down = overdue.consecutive
FROM missed overdue JOIN recorded ON recorded.monitor_id = overdue.id
WHERE m.id = overdue.id AND m.organization_id = recorded.organization_id
RETURNING m.id, overdue.current_state IS FALSE AND overdue.cached_is_up IS DISTINCT FROM false,
 uuid_extract_timestamp(recorded.id)
`

// RecordOverdueHeartbeats staggers checks using the configured interval and the stored creation time.
func RecordOverdueHeartbeats(ctx context.Context, db *pgxpool.Pool, from, tick time.Time, mail *HeartbeatMail) error {
	tick = tick.UTC()
	var changes []heartbeatChange
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, dueHeartbeatMonitorsSQL, from.UTC(), tick)
		if err != nil {
			return err
		}
		monitorIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(monitorIDs) == 0 {
			return err
		}

		// Read the check history after locking the monitors so a check-in that already committed is visible.
		// The oldest supported interval is one day. Bound the UUID range to prune older weekly partitions.
		recent := organizationLogTimeBound(tick.Add(-24 * time.Hour)).String()
		results, err := tx.Query(ctx, storeOverdueHeartbeatChecksSQL, monitorIDs, tick, recent)
		if err != nil {
			return err
		}
		defer results.Close()
		for results.Next() {
			var change heartbeatChange
			var wentDown bool
			if err := results.Scan(&change.MonitorID, &wentDown, &change.Checked); err != nil {
				return err
			}
			if wentDown {
				changes = append(changes, change)
			}
		}
		return results.Err()
	})
	if err != nil {
		return err
	}
	for _, change := range changes {
		mail.enqueue(change)
	}
	return nil
}
