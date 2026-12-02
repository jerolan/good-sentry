package portal

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const glitchTipMemberRemoveScope = 1 << 15

const organizationMemberRemovalTargetSQL = `
SELECT member.role, EXISTS (
	SELECT 1 FROM organizations_ext_organizationowner owner WHERE owner.organization_user_id = member.id
)
FROM organizations_ext_organizationuser member
WHERE member.organization_id = $1 AND member.id = $2 AND member.id <> $3 AND member.user_id IS NOT NULL
FOR UPDATE OF member
`

func (p *portal) removeOrganizationMemberAPI(w http.ResponseWriter, r *http.Request) {
	rawID := r.PathValue("member")
	if rawID == "" || strings.Trim(rawID, "0123456789") != "" {
		http.NotFound(w, r)
		return
	}
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Organization member changes require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	err := p.removeLinkedOrganizationMember(r.Context(), session, token, orgID, slug, positiveID(rawID))
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		writeGlitchTipAPIError(w, failure.status, failure.detail)
	case err != nil:
		readError(w, r, "remove linked organization member", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func readOrganizationMemberRemovalScope(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string,
) (organizationMemberRoleScope, error) {
	scope, err := queryOrganizationMemberRoleScope(ctx, tx, session, token, orgID, slug, glitchTipMemberRemoveScope)
	switch {
	case err != nil:
		return scope, err
	case !scope.authenticated:
		return scope, &organizationMemberWriteError{http.StatusUnauthorized, "Unauthorized"}
	case !scope.scoped:
		return scope, &organizationMemberWriteError{http.StatusForbidden, "Permission denied"}
	case scope.organizationID == 0:
		return scope, &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case scope.role < 0 || scope.role >= len(organizationRoleNames):
		return scope, &organizationMemberWriteError{http.StatusForbidden, "Permission denied"}
	default:
		return scope, nil
	}
}

func (p *portal) removeLinkedOrganizationMember(ctx context.Context, session browserSession,
	token string, orgID int, slug string, memberID int64,
) error {
	attempt := func() error {
		return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
			return removeLinkedMember(ctx, tx, session, token, orgID, slug, memberID)
		})
	}
	err := attempt()
	var conflict *pgconn.PgError
	// An issue assignment can hold its issue row while waiting on the membership foreign key.
	if errors.As(err, &conflict) && conflict.Code == "40P01" {
		return attempt()
	}
	return err
}

func removeLinkedMember(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string, memberID int64,
) error {
	scope, err := readOrganizationMemberRemovalScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return err
	}
	if err := lockOrganizationMemberships(ctx, tx, scope.organizationID); err != nil {
		return err
	}
	var role int
	var primary bool
	targetErr := tx.QueryRow(ctx, organizationMemberRemovalTargetSQL, scope.organizationID, memberID, scope.memberID).
		Scan(&role, &primary)
	if targetErr != nil && !errors.Is(targetErr, pgx.ErrNoRows) {
		return targetErr
	}
	current, err := readOrganizationMemberRemovalScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return err
	}
	switch {
	case current.organizationID != scope.organizationID || current.memberID != scope.memberID:
		return &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case errors.Is(targetErr, pgx.ErrNoRows):
		return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
	case current.role < 2:
		return &organizationMemberWriteError{http.StatusForbidden, "Removing another member requires the manager role or above."}
	case role > current.role:
		return organizationMemberRoleCeiling(current.role, role)
	case primary:
		return &organizationMemberWriteError{http.StatusBadRequest, "User is organization owner. Transfer ownership first."}
	}

	var changes pgx.Batch
	changes.Queue("UPDATE issue_events_issue SET assigned_to_org_user_id = NULL WHERE assigned_to_org_user_id = $1", memberID)
	changes.Queue("DELETE FROM teams_team_members WHERE organizationuser_id = $1", memberID)
	changes.Queue("DELETE FROM organizations_ext_organizationuser WHERE organization_id = $1 AND id = $2", scope.organizationID, memberID)
	return tx.SendBatch(ctx, &changes).Close()
}
