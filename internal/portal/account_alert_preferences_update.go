package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

const changeAccountProjectAlertPreferenceSQL = sharedAccountAPIAuthSQL + `,
selected_account AS (
	SELECT id FROM authenticated
	WHERE id IS NOT NULL AND $7::boolean AND ($4::bigint IS NULL OR id = $4)
), visible_project AS (
	SELECT a.id AS user_id, p.id AS project_id
	FROM selected_account a
	CROSS JOIN projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	WHERE $8::boolean AND p.id = $5::bigint AND NOT p.is_deleted AND NOT o.is_deleted
		AND EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.user_id = a.id AND m.organization_id = o.id AND m.role BETWEEN 0 AND 3
		)
), cleared AS (
	DELETE FROM projects_userprojectalert alert USING visible_project p
	WHERE $6::smallint = -1 AND alert.user_id = p.user_id AND alert.project_id = p.project_id
), stored AS (
	INSERT INTO projects_userprojectalert (user_id, project_id, status)
	SELECT user_id, project_id, $6::smallint FROM visible_project WHERE $6::smallint IN (0, 1)
	ON CONFLICT (user_id, project_id) DO UPDATE SET status = EXCLUDED.status
)
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	EXISTS (SELECT 1 FROM selected_account), EXISTS (SELECT 1 FROM visible_project)`

func (p *portal) changeAccountProjectAlertPreferenceAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	target, validTarget := accountProfileTarget(r.PathValue("user"))
	projectID, preference, validBody := readAccountProjectAlertPreference(readGlitchTipAPIFields(w, r, 16<<10))
	var authenticated, ownAccount, visibleProject bool
	err := p.db.QueryRow(r.Context(), changeAccountProjectAlertPreferenceSQL,
		session.accountID, session.passwordVersion[:], bearer, target, projectID, preference, validTarget, validBody).
		Scan(&authenticated, &ownAccount, &visibleProject)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account project alert preference database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case !ownAccount:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case !validBody:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide one project ID with status -1, 0, or 1.")
	case !visibleProject:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
	}
}

func readAccountProjectAlertPreference(fields map[string]json.RawMessage) (int64, int16, bool) {
	if len(fields) != 1 {
		return 0, 0, false
	}
	for key, raw := range fields {
		projectID, err := strconv.ParseInt(key, 10, 64)
		if err != nil || projectID <= 0 {
			return 0, 0, false
		}
		value := string(raw)
		switch raw[0] {
		case '"':
			if json.Unmarshal(raw, &value) != nil {
				return 0, 0, false
			}
		case 't':
			return projectID, 1, true
		case 'f':
			return projectID, 0, true
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil && (number == -1 || number == 0 || number == 1) {
			return projectID, int16(number), true
		}
	}
	return 0, 0, false
}
