package portal

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

const accountAlertProjectVisibilitySQL = `NOT p.is_deleted AND NOT o.is_deleted
	AND EXISTS (
		SELECT 1 FROM organizations_ext_organizationuser m
		WHERE m.user_id = a.id AND m.organization_id = o.id AND m.role BETWEEN 0 AND 3
	)`

const changeAccountProjectAlertPreferenceSQL = sharedAccountAPIAuthSQL + `,
selected_account AS (
	SELECT id FROM authenticated
	WHERE id IS NOT NULL AND $7::boolean AND ($4::bigint IS NULL OR id = $4)
), visible_project AS (
	SELECT a.id AS user_id, p.id AS project_id
	FROM selected_account a
	CROSS JOIN projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	WHERE $8::boolean AND p.id = $5::bigint AND ` + accountAlertProjectVisibilitySQL + `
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
	change := readAccountProjectAlertPreference(readGlitchTipAPIFields(w, r, 16<<10))
	scope, err := p.changeAccountProjectAlertPreference(r.Context(), session, bearer, target, validTarget, change)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account project alert preference database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !scope.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case !scope.ownAccount:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case change == nil:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide one project ID with status -1, 0, or 1.")
	case !scope.visibleProject:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
	}
}

type accountProjectAlertPreferenceChange struct {
	projectID  int64
	preference int16
}

type accountProjectAlertPreferenceScope struct {
	authenticated  bool
	ownAccount     bool
	visibleProject bool
}

func (p *portal) changeAccountProjectAlertPreference(ctx context.Context, session browserSession, bearer string, target *int64, validTarget bool, change *accountProjectAlertPreferenceChange) (accountProjectAlertPreferenceScope, error) {
	var scope accountProjectAlertPreferenceScope
	var values accountProjectAlertPreferenceChange
	if change != nil {
		values = *change
	}
	err := p.db.QueryRow(ctx, changeAccountProjectAlertPreferenceSQL,
		session.accountID, session.passwordVersion[:], bearer, target, values.projectID, values.preference, validTarget, change != nil).
		Scan(&scope.authenticated, &scope.ownAccount, &scope.visibleProject)
	return scope, err
}

func readAccountProjectAlertPreference(fields map[string]json.RawMessage) *accountProjectAlertPreferenceChange {
	if len(fields) != 1 {
		return nil
	}
	for key, raw := range fields {
		projectID, err := strconv.ParseInt(key, 10, 64)
		if err != nil || projectID <= 0 {
			return nil
		}
		value := string(raw)
		switch raw[0] {
		case '"':
			if json.Unmarshal(raw, &value) != nil {
				return nil
			}
		case 't':
			return &accountProjectAlertPreferenceChange{projectID: projectID, preference: 1}
		case 'f':
			return &accountProjectAlertPreferenceChange{projectID: projectID, preference: 0}
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil && (number == -1 || number == 0 || number == 1) {
			return &accountProjectAlertPreferenceChange{projectID: projectID, preference: int16(number)}
		}
	}
	return nil
}
