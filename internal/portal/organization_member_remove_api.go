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

type organizationMemberRemovalMode uint8

const (
	removeOtherOrganizationMember organizationMemberRemovalMode = iota
	removeOwnOrOtherOrganizationMember
	removeOwnOrganizationMember
	revokePendingOrganizationInvitation
)

type organizationMemberRemovalTarget struct {
	memberID int64
	mode     organizationMemberRemovalMode
}

func (target organizationMemberRemovalTarget) matchesActor(actorID int64) bool {
	own := target.memberID == actorID
	return target.mode == removeOwnOrOtherOrganizationMember ||
		(target.mode == removeOwnOrganizationMember && own) ||
		((target.mode == removeOtherOrganizationMember || target.mode == revokePendingOrganizationInvitation) && !own)
}

const organizationMemberRemovalTargetSQL = `
SELECT member.role, member.user_id IS NOT NULL, EXISTS (
	SELECT 1 FROM organizations_ext_organizationowner owner WHERE owner.organization_user_id = member.id
), ` + anotherActiveOrganizationOwnerSQL + `
FROM organizations_ext_organizationuser member
WHERE member.organization_id = $1 AND member.id = $2 AND ((member.user_id IS NULL AND $3) OR (member.user_id IS NOT NULL AND $4))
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
	err := p.removeOrganizationMembership(r.Context(), session, token, orgID, slug, organizationMemberRemovalTarget{
		memberID: positiveID(rawID),
		mode:     removeOwnOrOtherOrganizationMember,
	})
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		writeGlitchTipAPIError(w, failure.status, failure.detail)
	case err != nil:
		readError(w, r, "remove organization membership or invitation", err)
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
	case scope.role < 2 && scope.tokenScopes != 0 && scope.tokenScopes&glitchTipMemberReadScope == 0:
		return scope, &organizationMemberWriteError{http.StatusForbidden,
			"Permission denied. This endpoint requires one of " + glitchTipMemberRequiredScopes +
				"; your role (" + organizationRoleNames[scope.role] + ") grants them but the API token you used does not."}
	default:
		return scope, nil
	}
}

func (p *portal) removeOrganizationMembership(ctx context.Context, session browserSession,
	token string, orgID int, slug string, target organizationMemberRemovalTarget,
) error {
	attempt := func() error {
		return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
			return removeOrganizationMembership(ctx, tx, session, token, orgID, slug, target)
		})
	}
	err := attempt()
	var conflict *pgconn.PgError
	// An issue assignment can hold its issue row while waiting on the membership foreign key.
	if errors.As(err, &conflict) && conflict.Code == "40P01" {
		err = attempt()
	}
	if errors.As(err, &conflict) && conflict.Code == "23514" && conflict.ConstraintName == "organization_has_members" {
		return &organizationMemberWriteError{http.StatusBadRequest,
			"Cannot remove the last member of an organization. Delete the organization instead."}
	}
	return err
}

func removeOrganizationMembership(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string, target organizationMemberRemovalTarget,
) error {
	memberID := target.memberID
	scope, err := readOrganizationMemberRemovalScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return err
	}
	if !target.matchesActor(scope.memberID) {
		return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
	}
	if err := lockOrganizationMemberships(ctx, tx, scope.organizationID); err != nil {
		return err
	}
	var role int
	var linked, primary, anotherActiveOwner bool
	allowPending := target.mode == removeOwnOrOtherOrganizationMember || target.mode == revokePendingOrganizationInvitation
	allowLinked := target.mode != revokePendingOrganizationInvitation
	targetErr := tx.QueryRow(ctx, organizationMemberRemovalTargetSQL, scope.organizationID, memberID, allowPending, allowLinked).
		Scan(&role, &linked, &primary, &anotherActiveOwner)
	if targetErr != nil && !errors.Is(targetErr, pgx.ErrNoRows) {
		return targetErr
	}
	current, err := readOrganizationMemberRemovalScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return err
	}
	self := current.memberID == memberID
	switch {
	case current.organizationID != scope.organizationID || current.memberID != scope.memberID:
		return &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case errors.Is(targetErr, pgx.ErrNoRows):
		return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
	case !self && current.role < 2:
		return &organizationMemberWriteError{http.StatusForbidden, "Removing another member requires the manager role or above."}
	case !self && role > current.role:
		return organizationMemberRoleCeiling(current.role, role)
	case primary:
		return &organizationMemberWriteError{http.StatusBadRequest, "User is organization owner. Transfer ownership first."}
	case linked && role == 3 && !anotherActiveOwner:
		return &organizationMemberWriteError{http.StatusBadRequest, "Organization must have at least one owner."}
	}

	var changes pgx.Batch
	changes.Queue("UPDATE issue_events_issue SET assigned_to_org_user_id = NULL WHERE assigned_to_org_user_id = $1", memberID)
	changes.Queue("DELETE FROM teams_team_members WHERE organizationuser_id = $1", memberID)
	changes.Queue("DELETE FROM organizations_ext_organizationuser WHERE organization_id = $1 AND id = $2", scope.organizationID, memberID)
	return tx.SendBatch(ctx, &changes).Close()
}
