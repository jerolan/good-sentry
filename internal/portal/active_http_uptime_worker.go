package portal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	activeHTTPWorkerConcurrency = 2
	activeHTTPRoundLimit        = 16
	activeHTTPWorkerLock        = 1869105008
)

const eligibleActiveHTTPMonitorSQL = `
	(m.monitor_type IN ('Ping', 'TCP Port') OR (m.monitor_type IN ('GET', 'POST') AND m.expected_status BETWEEN 100 AND 599)) AND m.url <> ''
	AND m.interval BETWEEN 1 AND 86400
	AND (m.timeout IS NULL OR m.timeout BETWEEN 1 AND 60)
	AND m.confirmation_threshold BETWEEN 1 AND 100
	AND NOT o.is_deleted AND o.event_throttle_rate < 100
`

const dueActiveHTTPMonitorsSQL = `
SELECT m.id
FROM uptime_monitor m
JOIN organizations_ext_organization o ON o.id = m.organization_id
LEFT JOIN LATERAL (
	SELECT c.id FROM uptime_monitorcheck c
	WHERE c.organization_id = m.organization_id AND c.monitor_id = m.id AND c.id >= $1
	ORDER BY c.id DESC LIMIT 1
) last_check ON true
WHERE ` + eligibleActiveHTTPMonitorSQL + `
	AND NOT (m.id = ANY($4::bigint[]))
	AND (last_check.id IS NULL OR uuid_extract_timestamp(last_check.id) <= $2::timestamptz - make_interval(secs => m.interval))
ORDER BY last_check.id NULLS FIRST, m.id
LIMIT $3
`

const activeHTTPMonitorInputSQL = `
SELECT m.id, m.organization_id, m.monitor_type, m.url, m.expected_status, m.expected_body,
	m.interval, m.timeout, m.confirmation_threshold, uuidv7()
FROM uptime_monitor m
JOIN organizations_ext_organization o ON o.id = m.organization_id
WHERE m.id = $1 AND ` + eligibleActiveHTTPMonitorSQL + `
	AND ($4::boolean OR NOT EXISTS (
		SELECT 1 FROM uptime_monitorcheck c
		WHERE c.organization_id = m.organization_id AND c.monitor_id = m.id AND c.id >= $2
			AND uuid_extract_timestamp(c.id) > $3::timestamptz - make_interval(secs => m.interval)
	))
`

const storeActiveHTTPMonitorSQL = `
WITH probe_monitor AS MATERIALIZED (
	SELECT m.*
	FROM uptime_monitor m
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE m.id = $1 AND m.organization_id = $2 AND m.monitor_type = $13 AND m.url = $3 AND m.expected_status IS NOT DISTINCT FROM $4
		AND m.expected_body = $5 AND m.interval = $6 AND m.timeout IS NOT DISTINCT FROM $7
		AND m.confirmation_threshold = $8 AND ` + eligibleActiveHTTPMonitorSQL + `
	FOR UPDATE OF m
),
streak AS (
	SELECT probe_monitor.*,
		CASE WHEN $10::boolean THEN 0
			ELSE LEAST(cached_consecutive_down + 1, confirmation_threshold) END AS failure_streak
	FROM probe_monitor
),
next_state AS (
	SELECT streak.*,
		CASE WHEN $10::boolean THEN true
			WHEN failure_streak >= confirmation_threshold THEN false ELSE cached_is_up END AS state
	FROM streak
),
recorded AS (
	INSERT INTO uptime_monitorcheck (id, organization_id, monitor_id, is_up, reason, response_time, is_change)
	SELECT $9::uuid, organization_id, id, $10, $11, $12,
		state IS NOT NULL AND (cached_is_up IS DISTINCT FROM state OR cached_last_change IS NULL)
	FROM next_state
	RETURNING id, organization_id, monitor_id, is_change
),
hourly AS (
	INSERT INTO uptime_uptimecheckhourlystatistic (organization_id, date, count)
	SELECT organization_id, date_trunc('hour', uuid_extract_timestamp(id), 'UTC'), 1
	FROM recorded
	ON CONFLICT (organization_id, date) DO UPDATE
	SET count = uptime_uptimecheckhourlystatistic.count + 1
)
UPDATE uptime_monitor m
SET cached_is_up = state.state,
	cached_last_change = CASE WHEN recorded.is_change THEN uuid_extract_timestamp(recorded.id) ELSE m.cached_last_change END,
	cached_consecutive_down = state.failure_streak
FROM next_state state JOIN recorded ON recorded.monitor_id = state.id
WHERE m.id = state.id AND m.organization_id = recorded.organization_id
`

type activeHTTPMonitor struct {
	id             int64
	organizationID int32
	kind           string
	target         string
	expectedStatus *int32
	expectedBody   string
	interval       int32
	timeout        *int32
	threshold      int16
	checkID        pgtype.UUID
}

type ActiveHTTPWorker struct {
	db    *pgxpool.Pool
	probe activeHTTPProbe

	recheckMu sync.Mutex
	rechecks  map[int64]struct{}
}

var errActiveHTTPMonitorBusy = errors.New("active HTTP monitor is locked")

// NewActiveHTTPWorker runs Ping, GET, POST and TCP Port monitors using the PostgreSQL monitor tables.
func NewActiveHTTPWorker(db *pgxpool.Pool, loopbackOrigin string) (*ActiveHTTPWorker, error) {
	probe, err := newActiveHTTPProbe(loopbackOrigin)
	if err != nil {
		return nil, err
	}
	return &ActiveHTTPWorker{db: db, probe: probe, rechecks: make(map[int64]struct{})}, nil
}

func (worker *ActiveHTTPWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		worker.runRound(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// requestRecheck schedules a committed edit without waiting for the monitor's interval.
func (worker *ActiveHTTPWorker) requestRecheck(id int64) {
	worker.recheckMu.Lock()
	defer worker.recheckMu.Unlock()
	worker.rechecks[id] = struct{}{}
}

func (worker *ActiveHTTPWorker) takeRechecks() []int64 {
	worker.recheckMu.Lock()
	defer worker.recheckMu.Unlock()
	batch := make([]int64, 0, activeHTTPRoundLimit)
	for id := range worker.rechecks {
		batch = append(batch, id)
		delete(worker.rechecks, id)
		if len(batch) == activeHTTPRoundLimit {
			break
		}
	}
	return batch
}

func (worker *ActiveHTTPWorker) runRound(ctx context.Context) {
	rechecks := worker.takeRechecks()
	due, err := worker.dueMonitors(ctx, rechecks)
	logActiveHTTPFailure(ctx, err)
	monitors := append(rechecks, due...)

	var lanes sync.WaitGroup
	for lane := range min(activeHTTPWorkerConcurrency, len(monitors)) {
		lanes.Go(func() {
			for index := lane; index < len(monitors) && ctx.Err() == nil; index += activeHTTPWorkerConcurrency {
				id := monitors[index]
				recheck := index < len(rechecks)
				err := worker.checkMonitor(ctx, id, recheck)
				if recheck && err != nil && ctx.Err() == nil {
					worker.requestRecheck(id)
				}
				if !errors.Is(err, errActiveHTTPMonitorBusy) {
					logActiveHTTPFailure(ctx, err)
				}
			}
		})
	}
	lanes.Wait()
}

func (worker *ActiveHTTPWorker) dueMonitors(ctx context.Context, rechecks []int64) ([]int64, error) {
	now := time.Now().UTC()
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := worker.db.Query(query, dueActiveHTTPMonitorsSQL,
		organizationLogTimeBound(now.Add(-24*time.Hour)), now, activeHTTPRoundLimit-len(rechecks), rechecks)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func (worker *ActiveHTTPWorker) checkMonitor(ctx context.Context, id int64, recheck bool) error {
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := worker.db.Acquire(query)
	if err != nil {
		cancel()
		return err
	}

	locked, err := activeHTTPMonitorLock(query, conn, id, true)
	cancel()
	if err != nil {
		closeActiveHTTPConnection(ctx, conn)
		return err
	}
	if !locked {
		conn.Release()
		if recheck {
			return errActiveHTTPMonitorBusy
		}
		return nil
	}
	defer releaseActiveHTTPMonitor(ctx, conn, id)

	// Read the current settings under the session lock and recheck normal due time.
	// No transaction or row lock remains open while reaching the configured target.
	now := time.Now().UTC()
	query, cancel = context.WithTimeout(ctx, 5*time.Second)
	var monitor activeHTTPMonitor
	err = conn.QueryRow(query, activeHTTPMonitorInputSQL, id, organizationLogTimeBound(now.Add(-24*time.Hour)), now, recheck).
		Scan(&monitor.id, &monitor.organizationID, &monitor.kind, &monitor.target, &monitor.expectedStatus,
			&monitor.expectedBody, &monitor.interval, &monitor.timeout, &monitor.threshold, &monitor.checkID)
	cancel()
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result := worker.probe.fetch(ctx, monitor)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	query, cancel = context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = conn.Exec(query, storeActiveHTTPMonitorSQL, monitor.id, monitor.organizationID,
		monitor.target, monitor.expectedStatus, monitor.expectedBody, monitor.interval, monitor.timeout,
		monitor.threshold, monitor.checkID, result.up, result.reason, result.duration, monitor.kind)
	return err
}

func releaseActiveHTTPMonitor(ctx context.Context, conn *pgxpool.Conn, monitorID int64) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	unlocked, err := activeHTTPMonitorLock(cleanup, conn, monitorID, false)
	if err == nil && unlocked {
		conn.Release()
		return
	}
	closeActiveHTTPConnection(ctx, conn)
}

func activeHTTPMonitorLock(ctx context.Context, conn *pgxpool.Conn, monitorID int64, acquire bool) (bool, error) {
	statement := "SELECT pg_advisory_unlock"
	if acquire {
		statement = "SELECT pg_try_advisory_lock"
	}

	var affected bool
	var err error
	if monitorID <= 1<<31-1 {
		// Preserve the existing small-ID key across app versions.
		err = conn.QueryRow(ctx, statement+"($1::int, $2::int)", activeHTTPWorkerLock, int32(monitorID)).Scan(&affected)
	} else {
		// Single-bigint advisory locks have a separate namespace. Use
		// negative keys for the larger positive monitor IDs.
		err = conn.QueryRow(ctx, statement+"($1::bigint)", -monitorID).Scan(&affected)
	}
	return affected, err
}

func closeActiveHTTPConnection(ctx context.Context, conn *pgxpool.Conn) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_ = conn.Hijack().Close(cleanup)
}

func logActiveHTTPFailure(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		// The monitor URL may carry application-specific credentials in its path.
		slog.WarnContext(ctx, "active HTTP monitor operation failed", "type", fmt.Sprintf("%T", err))
	}
}
