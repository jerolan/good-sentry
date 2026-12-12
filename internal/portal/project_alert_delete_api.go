package portal

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const projectAlertAdminScopeNames = "['project:admin']"

var projectAlertAdminScopesByRole = [...]int64{0, projectAdminScope, projectAdminScope, projectAdminScope}

func (p *portal) deleteProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Alert rule deletion requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	alertID, idError := strconv.ParseInt(r.PathValue("alert"), 10, 64)
	if idError != nil || alertID <= 0 {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	access, removed, err := p.queryProjectAlertDelete(r.Context(), session, token,
		r.PathValue("organization"), r.PathValue("project"), 0, alertID)
	switch {
	case err != nil:
		readError(w, r, "delete project alert", err)
	case !access.authenticated:
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case !access.scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			projectAlertAdminScopeNames+"; your token grants none of them.")
	case access.viewerRole < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !access.roleAllowed:
		writeAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(access.viewerRole,
			projectAlertAdminScopesByRole[:], projectAdminScope, projectAlertAdminScopeNames))
	case !removed:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (p *portal) queryProjectAlertDelete(ctx context.Context, session browserSession, token, organization,
	projectSlug string, projectID, alertID int64,
) (scopedOrganizationResult, bool, error) {
	orgID, slug := parseOrganizationSelector(organization)
	var access scopedOrganizationResult
	var removed bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var rule *int64
		err := tx.QueryRow(ctx, projectAlertWriteTargetSQL, session.accountID, session.passwordVersion[:],
			token, projectAdminScope, orgID, slug, true, projectAlertAdminScopesByRole[:],
			projectSlug, alertID, projectID,
		).Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &rule)
		if err != nil || rule == nil {
			return err
		}

		// Remove relationships with non-cascading foreign keys before deleting the rule.
		for _, query := range []string{
			`DELETE FROM alerts_notification_issues link USING alerts_notification notification
			 WHERE link.notification_id = notification.id AND notification.project_alert_id = $1`,
			`DELETE FROM alerts_notification WHERE project_alert_id = $1`,
			`DELETE FROM alerts_alertrecipient WHERE alert_id = $1`,
		} {
			if _, err := tx.Exec(ctx, query, *rule); err != nil {
				return err
			}
		}
		var deletedID int64
		err = tx.QueryRow(ctx, `DELETE FROM alerts_projectalert WHERE id = $1 RETURNING id`, *rule).Scan(&deletedID)
		removed = err == nil
		return err
	})
	return access, removed, err
}
