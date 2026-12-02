package portal

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	organizationTeamDeleteScope      = 1 << 6
	organizationTeamDeleteScopeNames = "['team:admin']"
)

const lockOrganizationTeamForDeletionSQL = organizationScopedViewerSQL + `,
locked_team AS (
	SELECT t.id
	FROM teams_team t JOIN organization_scope o ON o.id = t.organization_id
	WHERE o.viewer_allowed AND t.slug = $7 AND ($9::bigint = 0 OR t.id = $9)
	FOR UPDATE OF t
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	COALESCE((SELECT id FROM locked_team), 0)
`

type organizationTeamDeleteResult struct {
	authenticated bool
	scoped        bool
	viewerRole    int
	roleAllowed   bool
	teamID        int64
}

func (p *portal) organizationTeamDeleteAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	slug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(slug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Organization team changes require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	data, err := p.deleteOrganizationTeam(r.Context(), session, token, orgID, orgSlug, slug, 0)
	switch {
	case err != nil:
		readError(w, r, "delete organization team", err)
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			organizationTeamDeleteScopeNames+"; your token grants none of them.")
	case data.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !data.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(data.viewerRole,
			organizationTeamCatalogScopesByRole[:], organizationTeamDeleteScope, organizationTeamDeleteScopeNames))
	case data.teamID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (p *portal) deleteOrganizationTeam(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, slug string, expectedTeamID int64,
) (organizationTeamDeleteResult, error) {
	result, err := p.deleteOrganizationTeamOnce(ctx, session, token, orgID, orgSlug, slug, expectedTeamID)
	var conflict *pgconn.PgError
	// An assignment can already hold the issue row while its deferred foreign key waits on the team.
	// PostgreSQL aborts a deadlock victim's transaction, so it is safe to retry that transaction.
	if errors.As(err, &conflict) && conflict.Code == "40P01" {
		return p.deleteOrganizationTeamOnce(ctx, session, token, orgID, orgSlug, slug, expectedTeamID)
	}
	return result, err
}

func (p *portal) deleteOrganizationTeamOnce(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, slug string, expectedTeamID int64,
) (organizationTeamDeleteResult, error) {
	var result organizationTeamDeleteResult
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		readTarget := func() error {
			return tx.QueryRow(ctx, lockOrganizationTeamForDeletionSQL, session.accountID, session.passwordVersion[:],
				token, organizationTeamDeleteScope, orgID, orgSlug, slug, organizationTeamCatalogScopesByRole[:], expectedTeamID,
			).Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.teamID)
		}
		if err := readTarget(); err != nil || result.teamID == 0 {
			return err
		}
		// Refresh authorization with the lock held in case it changed while we waited.
		if err := readTarget(); err != nil || result.teamID == 0 {
			return err
		}

		var changes pgx.Batch
		changes.Queue("UPDATE issue_events_issue SET assigned_to_team_id = NULL WHERE assigned_to_team_id = $1", result.teamID)
		changes.Queue("DELETE FROM teams_team_members WHERE team_id = $1", result.teamID)
		changes.Queue("DELETE FROM teams_team_projects WHERE team_id = $1", result.teamID)
		changes.Queue("DELETE FROM teams_team WHERE id = $1", result.teamID)
		return tx.SendBatch(ctx, &changes).Close()
	})
	return result, err
}
