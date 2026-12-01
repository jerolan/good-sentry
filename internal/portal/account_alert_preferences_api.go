package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

const accountProjectAlertPreferencesPath = "/api/0/users/{user}/notifications/alerts/{$}"

const accountProjectAlertPreferencesSQL = sharedAccountAPIAuthSQL + `
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	(
		SELECT COALESCE((
			SELECT jsonb_object_agg(alert.project_id::text, alert.status)
			FROM projects_userprojectalert alert WHERE alert.user_id = a.id
		), '{}'::jsonb)
		FROM authenticated a
		WHERE a.id IS NOT NULL AND $5::boolean AND ($4::bigint IS NULL OR a.id = $4)
	)`

func (p *portal) accountProjectAlertPreferencesAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	id, validTarget := accountProfileTarget(r.PathValue("user"))
	var authenticated bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), accountProjectAlertPreferencesSQL, session.accountID,
		session.passwordVersion[:], bearer, id, validTarget).Scan(&authenticated, &document)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account project alert preferences database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case document == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}
