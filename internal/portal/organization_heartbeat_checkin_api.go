package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const organizationHeartbeatCheckinPath = "/api/0/organizations/{organization}/heartbeat_check/{endpoint}/{$}"

var heartbeatCheckinSQL = fmt.Sprintf(`
WITH monitor AS MATERIALIZED (
	SELECT m.id, m.organization_id, m.cached_is_up, m.cached_last_change
	FROM uptime_monitor m
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE o.slug = $1 AND NOT o.is_deleted AND m.endpoint_id = $2::uuid AND m.monitor_type = 'Heartbeat'
	FOR UPDATE OF m
),
recorded AS (
	INSERT INTO uptime_monitorcheck (organization_id, monitor_id, id, is_up, reason, is_change)
	SELECT organization_id, id, uuidv7(), true, NULL, cached_is_up IS DISTINCT FROM true OR cached_last_change IS NULL
	FROM monitor
	RETURNING id, organization_id, monitor_id, is_change
),
hourly AS (
	INSERT INTO uptime_uptimecheckhourlystatistic (organization_id, date, count)
	SELECT organization_id, date_trunc('hour', uuid_extract_timestamp(id), 'UTC'), 1
	FROM recorded
	ON CONFLICT (organization_id, date) DO UPDATE
	SET count = uptime_uptimecheckhourlystatistic.count + EXCLUDED.count
),
updated AS (
	UPDATE uptime_monitor m SET cached_is_up = true,
		cached_last_change = CASE WHEN r.is_change THEN uuid_extract_timestamp(r.id) ELSE m.cached_last_change END,
		cached_consecutive_down = 0
	FROM recorded r JOIN monitor prior ON prior.id = r.monitor_id
	WHERE m.id = r.monitor_id AND m.organization_id = r.organization_id
	RETURNING r.id, m.id AS monitor_id, prior.cached_is_up IS FALSE AS recovered
)
SELECT jsonb_build_object('is_up', true, 'reason', NULL,
	'start_check', %s), monitor_id, recovered, uuid_extract_timestamp(id)
FROM updated
`, fmt.Sprintf(accountProfileDateSQL, "uuid_extract_timestamp(id)"))

func (p *portal) organizationHeartbeatCheckinAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	endpoint := r.PathValue("endpoint")
	id, valid := parseUUIDCatalogPosition(endpoint)
	if !valid || id != endpoint {
		writeAPIError(w, http.StatusNotFound, "Not Found")
		return
	}

	var document json.RawMessage
	var recovered bool
	change := heartbeatChange{Up: true}
	err := p.db.QueryRow(r.Context(), heartbeatCheckinSQL, r.PathValue("organization"), id).Scan(&document, &change.MonitorID, &recovered, &change.Checked)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeAPIError(w, http.StatusNotFound, "Not Found")
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
	default:
		if recovered {
			p.heartbeatMail.enqueue(change)
		}
		_, _ = w.Write(document)
	}
}
