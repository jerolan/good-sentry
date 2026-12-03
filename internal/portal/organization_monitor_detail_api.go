package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const organizationMonitorDetailPath = "/api/0/organizations/{organization}/monitors/{monitor}/{$}"

const monitorDetailReadLimit = 60
const monitorDetailReadScopeNames = "['org:read']"

const monitorLastChangeDateSQL = `to_char(%[1]s AT TIME ZONE 'UTC',
	CASE WHEN %[1]s = date_trunc('second', %[1]s)
		THEN 'YYYY-MM-DD"T"HH24:MI:SS"Z"'
		ELSE 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'
	END)`

var monitorDocumentSQL = fmt.Sprintf(`jsonb_build_object(
	'id', m.id, 'organizationID', m.organization_id, 'projectID', m.project_id::text,
	'projectName', m.project_name, 'environmentID', m.environment_id, 'envName', NULL,
	'monitorType', m.monitor_type, 'endpointID', m.endpoint_id, 'created', %s,
	'name', m.name, 'url', m.url, 'expectedStatus', m.expected_status,
	'expectedBody', m.expected_body, 'interval', m.interval, 'timeout', m.timeout,
	'confirmationThreshold', m.confirmation_threshold, 'isUp', m.cached_is_up, 'lastChange', %s
)`, fmt.Sprintf(accountProfileDateSQL, "m.created"), fmt.Sprintf(monitorLastChangeDateSQL, "m.cached_last_change"))

var monitorDetailSQL = organizationScopedViewerSQL + `,
monitor_detail AS (
	SELECT m.*, o.slug AS organization_slug, p.name AS project_name
	FROM organization_scope o
	JOIN uptime_monitor m ON m.organization_id = o.id
	LEFT JOIN projects_project p ON p.id = m.project_id AND p.organization_id = m.organization_id
	WHERE o.viewer_allowed AND m.id = $7
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(
		SELECT ` + monitorDocumentSQL + `
		FROM monitor_detail m
	),
	(SELECT organization_id FROM monitor_detail),
	(SELECT organization_slug FROM monitor_detail),
	(SELECT endpoint_id::text FROM monitor_detail)
`

var monitorDetailChecksSQL = fmt.Sprintf(`
SELECT COALESCE(jsonb_agg(jsonb_build_object(
	'isUp', c.is_up, 'reason', c.reason, 'responseTime', c.response_time, 'startCheck', %s
) ORDER BY c.id DESC), '[]'::jsonb)
FROM (
	SELECT id, is_up, reason, response_time
	FROM uptime_monitorcheck
	WHERE organization_id = $1 AND monitor_id = $2
	ORDER BY id DESC
	LIMIT $3
) c
`, fmt.Sprintf(accountProfileDateSQL, "uuid_extract_timestamp(c.id)"))

func (p *portal) organizationMonitorDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	monitorID, err := strconv.ParseUint(r.PathValue("monitor"), 10, 63)
	if err != nil || monitorID == 0 {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var authenticated, scoped, roleAllowed bool
	var viewerRole int
	var document map[string]json.RawMessage
	var organizationID *int
	var organizationSlug, endpointID *string
	err = tx.QueryRow(ctx, monitorDetailSQL, session.accountID, session.passwordVersion[:], token,
		organizationDetailTokenReadScope, orgID, slug, int64(monitorID), organizationDetailScopeByRole[:]).
		Scan(&authenticated, &scoped, &viewerRole, &roleAllowed, &document, &organizationID, &organizationSlug, &endpointID)
	switch {
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			monitorDetailReadScopeNames+"; your token grants none of them.")
		return
	case viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		return
	case !roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(viewerRole,
			organizationDetailScopeByRole[:], organizationDetailTokenReadScope, monitorDetailReadScopeNames))
		return
	case document == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}

	// Give PostgreSQL the organization up front so the partitioned history can use a custom plan.
	var checks json.RawMessage
	err = tx.QueryRow(ctx, monitorDetailChecksSQL, pgx.QueryExecModeExec, *organizationID, int64(monitorID), monitorDetailReadLimit).Scan(&checks)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}

	p.writeMonitorDocument(w, http.StatusOK, document, checks, *organizationSlug, endpointID)
}

func (p *portal) writeMonitorDocument(w http.ResponseWriter, status int, document map[string]json.RawMessage,
	checks json.RawMessage, organizationSlug string, endpointID *string,
) {
	p.completeMonitorDocument(document, checks, organizationSlug, endpointID)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(document)
}

func (p *portal) completeMonitorDocument(document map[string]json.RawMessage, checks json.RawMessage,
	organizationSlug string, endpointID *string,
) {
	document["checks"] = checks
	document["heartbeatEndpoint"] = json.RawMessage("null")
	if endpointID != nil {
		endpoint := p.publicURL.JoinPath("/api/0/organizations/", url.PathEscape(organizationSlug), "heartbeat_check", *endpointID+"/")
		document["heartbeatEndpoint"], _ = json.Marshal(endpoint.String())
	}
}

func writeMonitorDatabaseError(w http.ResponseWriter, r *http.Request, err error) {
	// The underlying error can include query details. This route handles capability URLs.
	slog.ErrorContext(r.Context(), "organization monitor database operation failed", "type", fmt.Sprintf("%T", err))
	writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
}
