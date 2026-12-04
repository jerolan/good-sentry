package portal

import (
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const lockMonitorForRemovalSQL = organizationScopedViewerSQL + `,
locked_monitor AS (
	SELECT m.organization_id
	FROM organization_scope o
	JOIN uptime_monitor m ON m.organization_id = o.id
	WHERE o.viewer_allowed AND m.id = $7
	FOR UPDATE OF m
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT organization_id FROM locked_monitor)
`

func (p *portal) organizationMonitorRemovalAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Monitor removal requires HTTPS")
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

	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	var access scopedOrganizationResult
	var organizationID *int64
	err = tx.QueryRow(ctx, lockMonitorForRemovalSQL, session.accountID, session.passwordVersion[:], token,
		organizationProjectWriteOnlyScope, orgID, slug, int64(monitorID), organizationProjectWriteScopesByRole[:]).
		Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &organizationID)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if writeMonitorWriteRejection(w, access, nil) {
		return
	}
	if organizationID == nil {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}

	// The v7 check-history foreign key cascades. The status-page through
	// relation needs explicit cleanup, and hourly organization counts stay.
	if _, err := tx.Exec(ctx, "DELETE FROM uptime_statuspage_monitors WHERE monitor_id = $1", int64(monitorID)); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	deleted, err := tx.Exec(ctx, "DELETE FROM uptime_monitor WHERE id = $1 AND organization_id = $2",
		int64(monitorID), *organizationID)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if deleted.RowsAffected() != 1 {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
