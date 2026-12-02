package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type organizationOwnershipTransferSource uint8

const (
	restOwnershipTransfer organizationOwnershipTransferSource = iota
	browserOwnershipTransfer
)

const organizationTransferOwnerAPIPath = "/api/0/organizations/{organization}/members/{member}/set_owner/{$}"

const organizationOwnershipTransferTargetSQL = `
SELECT ownership.organization_user_id
FROM users_user account
JOIN organizations_ext_organizationuser member ON member.user_id = account.id
JOIN organizations_ext_organizationowner ownership ON ownership.organization_id = member.organization_id
WHERE account.is_active AND ownership.organization_id = $1 AND member.id = $2
FOR SHARE OF account FOR UPDATE OF member, ownership
`

func (p *portal) transferOrganizationOwnerAPI(w http.ResponseWriter, r *http.Request) {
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
	document, err := p.transferOrganizationOwnership(r.Context(), session, token, orgID, slug, positiveID(rawID), restOwnershipTransfer)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		writeGlitchTipAPIError(w, failure.status, failure.detail)
	case err != nil:
		readError(w, r, "transfer organization account ownership", err)
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}

func readOrganizationOwnershipTransferScope(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string,
) (organizationMemberRoleScope, error) {
	scope, err := queryOrganizationMemberRoleScope(ctx, tx, session, token, orgID, slug, glitchTipMemberRemoveScope)
	const required = "Permission denied. This endpoint requires one of ['member:admin']; "
	switch {
	case err != nil:
		return scope, err
	case !scope.authenticated:
		return scope, &organizationMemberWriteError{http.StatusUnauthorized, "Unauthorized"}
	case !scope.scoped:
		return scope, &organizationMemberWriteError{http.StatusForbidden, required + "your token grants none of them."}
	case scope.organizationID == 0:
		return scope, &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case scope.role < 0 || scope.role >= len(organizationRoleNames):
		return scope, &organizationMemberWriteError{http.StatusForbidden, "Permission denied."}
	case scope.role < 2:
		return scope, &organizationMemberWriteError{http.StatusForbidden,
			required + "your role in this organization (" + organizationRoleNames[scope.role] + ") holds none of them."}
	default:
		return scope, nil
	}
}

func (p *portal) transferOrganizationOwnership(ctx context.Context, session browserSession,
	token string, orgID int, slug string, targetMemberID int64, source organizationOwnershipTransferSource,
) (json.RawMessage, error) {
	var document json.RawMessage
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		scope, err := readOrganizationOwnershipTransferScope(ctx, tx, session, token, orgID, slug)
		if err != nil {
			return err
		}
		if err := lockOrganizationMemberships(ctx, tx, scope.organizationID); err != nil {
			return err
		}
		current, err := readOrganizationOwnershipTransferScope(ctx, tx, session, token, orgID, slug)
		if err != nil {
			return err
		}
		if current.organizationID != scope.organizationID || current.memberID != scope.memberID {
			return &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
		}

		var primaryMemberID int64
		err = tx.QueryRow(ctx, organizationOwnershipTransferTargetSQL, current.organizationID, targetMemberID).
			Scan(&primaryMemberID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
		case err != nil:
			return err
		case source == browserOwnershipTransfer && current.role != 3:
			return &organizationMemberWriteError{http.StatusForbidden, "Only an Owner can transfer ownership from Members."}
		case current.memberID != primaryMemberID && current.role != 3:
			return &organizationMemberWriteError{http.StatusForbidden, "Only owner may set organization owner."}
		}

		if primaryMemberID != targetMemberID {
			_, err = tx.Exec(ctx, `UPDATE organizations_ext_organizationowner SET organization_user_id = $2
				WHERE organization_id = $1`, current.organizationID, targetMemberID)
			if err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, changedOrganizationMemberDocumentSQL, current.organizationID, targetMemberID).
			Scan(&document)
	})
	return document, err
}
