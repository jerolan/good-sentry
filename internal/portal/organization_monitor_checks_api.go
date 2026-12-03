package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const organizationMonitorChecksPath = "/api/0/organizations/{organization}/monitors/{monitor}/checks/{$}"

func monitorChecksCatalogSQL(reverse bool) string {
	order, seek := "DESC", "<"
	if reverse {
		order, seek = "ASC", ">"
	}
	return organizationScopedViewerSQL + fmt.Sprintf(`,
visible_checks AS NOT MATERIALIZED (
	SELECT c.id, c.is_up, c.reason, c.response_time
	FROM organization_scope o
	JOIN uptime_monitorcheck c ON c.organization_id = o.id
	WHERE o.viewer_allowed AND c.monitor_id = $7
		AND ($9::boolean IS NULL OR c.is_change = $9)
),
page AS (
	SELECT * FROM visible_checks
	WHERE $10::uuid IS NULL OR id %[1]s $10
	ORDER BY id %[2]s
	OFFSET $11 LIMIT $12
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_checks LIMIT %[3]d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('position', id::text, 'document', jsonb_build_object(
			'isUp', is_up, 'reason', reason, 'responseTime', response_time, 'startCheck', %[4]s
		)) ORDER BY id %[2]s)
		FROM page
	), '[]'::jsonb)
`, seek, order, catalogMaxHits, fmt.Sprintf(accountProfileDateSQL, "uuid_extract_timestamp(id)"))
}

func (p *portal) organizationMonitorChecksAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	monitor := r.PathValue("monitor")
	if strings.Trim(monitor, "0123456789") != "" {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	// Out-of-range IDs still name no monitor in the organization-scoped list.
	monitorID, err := strconv.ParseUint(monitor, 10, 63)
	if err != nil {
		monitorID = 0
	}

	query := r.URL.Query()
	limit, cursor, validCursor := readCatalogQuery(query, parseUUIDCatalogPosition, parseUUIDCatalogPosition)
	cursor.Keyset = catalogKeyset[string]{}
	var position pgtype.UUID
	if cursor.Position != nil {
		_ = position.Scan(*cursor.Position)
	}
	var isChange *bool
	validChange := true
	if values := query["is_change"]; len(values) != 0 {
		var value bool
		value, validChange = monitorCheckChangeFilter(values[len(values)-1])
		isChange = &value
	}

	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	err = p.db.QueryRow(r.Context(), monitorChecksCatalogSQL(cursor.Reverse), pgx.QueryExecModeExec,
		session.accountID, session.passwordVersion[:], token, organizationDetailTokenReadScope,
		orgID, slug, int64(monitorID), organizationDetailScopeByRole[:], isChange, position, cursor.Offset, limit+1).
		Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !validCursor || !validChange:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid monitor check query.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			monitorDetailReadScopeNames+"; your token grants none of them.")
		return
	}

	page, previous, next := uuidCatalogPage(items, limit, cursor)
	documents := make([]json.RawMessage, 0, len(page))
	for _, check := range page {
		documents = append(documents, check.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(uuid string) string { return uuid })
	_ = json.NewEncoder(w).Encode(documents)
}

func monitorCheckChangeFilter(value string) (bool, bool) {
	switch strings.ToLower(value) {
	case "1", "on", "t", "true", "y", "yes":
		return true, true
	case "0", "f", "false", "n", "no", "off":
		return false, true
	default:
		return false, false
	}
}
