package portal

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const scopedMonitorUpdateSQL = organizationScopedViewerSQL + `,
editable_monitor AS (
	SELECT m.id, m.organization_id, m.monitor_type
	FROM organization_scope o
	JOIN uptime_monitor m ON m.organization_id = o.id
	WHERE o.viewer_allowed AND m.id = $7
)
`

const monitorUpdateAccessFieldsSQL = `
	EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT monitor_type FROM editable_monitor)
`

const readMonitorUpdateAccessSQL = scopedMonitorUpdateSQL + "SELECT " + monitorUpdateAccessFieldsSQL

var updateMonitorConfigurationSQL = scopedMonitorUpdateSQL + `,
selected_fields AS (
	SELECT target.id, target.organization_id, p.id AS project_id, e.id AS environment_id
	FROM editable_monitor target
	LEFT JOIN projects_project p ON p.id = $9::bigint AND p.organization_id = target.organization_id AND NOT p.is_deleted
	LEFT JOIN environments_environment e ON e.id = $10::bigint AND e.organization_id = target.organization_id
),
updated AS (
	UPDATE uptime_monitor m
	SET project_id = selected.project_id, environment_id = selected.environment_id,
		interval = $11, timeout = $12, expected_status = $13, confirmation_threshold = $14,
		name = $15, url = $16, expected_body = $17, monitor_type = $18
	FROM selected_fields selected
	WHERE m.id = selected.id AND m.organization_id = selected.organization_id
		AND (
			m.monitor_type = $18::text
			OR (m.monitor_type IN ('Ping', 'GET', 'POST') AND $18::text IN ('Ping', 'GET', 'POST'))
		)
	RETURNING m.*
),
updated_detail AS (
	SELECT u.*, o.slug AS organization_slug, p.name AS project_name
	FROM updated u
	JOIN organization_scope o ON o.id = u.organization_id
	LEFT JOIN projects_project p ON p.id = u.project_id AND p.organization_id = u.organization_id
)
SELECT ` + monitorUpdateAccessFieldsSQL + `,
	(SELECT ` + monitorDocumentSQL + ` FROM updated_detail m),
	(SELECT organization_id FROM updated_detail),
	(SELECT organization_slug FROM updated_detail),
	(SELECT endpoint_id::text FROM updated_detail)
`

func (p *portal) organizationMonitorUpdateAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Monitor updates require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}

	monitorID, err := strconv.ParseUint(r.PathValue("monitor"), 10, 63)
	if err != nil || monitorID == 0 {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	input, issues := readMonitorCreateInput(readGlitchTipAPIFields(w, r, 64<<10))
	if input.monitorType == tcpPortMonitorType && len(issues) == 0 {
		issues = append(issues, monitorCreateValueError("Only Heartbeat, Ping, HTTP GET and HTTP POST monitors can be edited"))
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	arguments := []any{session.accountID, session.passwordVersion[:], token, organizationProjectWriteOnlyScope,
		orgID, slug, int64(monitorID), organizationProjectWriteScopesByRole[:]}
	ctx := r.Context()
	var access scopedOrganizationResult
	var kind *string
	err = p.db.QueryRow(ctx, readMonitorUpdateAccessSQL, arguments...).
		Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &kind)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if rejectMonitorUpdate(w, access, issues, kind, input.monitorType) {
		return
	}
	if monitorUsesHTTP(input.monitorType) {
		if err := p.validateUptimeMonitorTarget(ctx, input.monitorType, input.url); err != nil {
			writeMonitorWriteRejection(w, access, []glitchTipValidationIssue{monitorCreateValueError(err.Error())})
			return
		}
	}

	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	arguments = append(arguments, input.projectID, input.environmentID, input.interval, input.timeout, input.expectedStatus,
		input.confirmationThreshold, input.name, input.url, input.expectedBody, input.monitorType)
	var document map[string]json.RawMessage
	var organizationID *int
	var organizationSlug, endpointID *string
	err = tx.QueryRow(ctx, updateMonitorConfigurationSQL, arguments...).
		Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed,
			&kind, &document, &organizationID, &organizationSlug, &endpointID)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if rejectMonitorUpdate(w, access, nil, kind, input.monitorType) {
		return
	}
	if document == nil || organizationID == nil || organizationSlug == nil {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	histories, err := readCatalogMonitorHistory(ctx, tx, organizationID, []int64{int64(monitorID)})
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if p.activeHTTP != nil && monitorUsesHTTP(input.monitorType) {
		p.activeHTTP.requestRecheck(int64(monitorID))
	}
	p.writeMonitorDocument(w, http.StatusOK, document, histories[int64(monitorID)], *organizationSlug, endpointID)
}

func rejectMonitorUpdate(w http.ResponseWriter, access scopedOrganizationResult, issues []glitchTipValidationIssue,
	kind *string, intendedKind string,
) bool {
	if writeMonitorWriteRejection(w, access, issues) {
		return true
	}
	switch {
	case kind == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case *kind == intendedKind,
		monitorUsesHTTP(*kind) && monitorUsesHTTP(intendedKind):
		return false
	default:
		writeMonitorWriteRejection(w, access, []glitchTipValidationIssue{monitorCreateValueError("Choose the existing monitor type")})
	}
	return true
}
