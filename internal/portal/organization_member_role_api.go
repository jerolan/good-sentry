package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

const organizationMemberRoleScopeSQL = organizationAPICredentialSQL + `,
member_role_scope AS (
	SELECT o.id, actor.id AS member_id, actor.role
	FROM credential c
	JOIN organizations_ext_organizationuser actor ON actor.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = actor.organization_id
	WHERE c.allowed AND NOT o.is_deleted
		AND (($5 <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT id FROM member_role_scope), 0), COALESCE((SELECT member_id FROM member_role_scope), 0),
	COALESCE((SELECT role FROM member_role_scope), -1),
	COALESCE((SELECT scopes FROM api_token), 0)
`

const anotherActiveOrganizationOwnerSQL = `EXISTS (
	SELECT 1 FROM organizations_ext_organizationuser peer
	JOIN users_user account ON account.id = peer.user_id AND account.is_active
	WHERE peer.organization_id = member.organization_id AND peer.id <> member.id AND peer.role = 3
)`

const organizationMemberRoleTargetSQL = `
SELECT member.role, ` + anotherActiveOrganizationOwnerSQL + `
FROM organizations_ext_organizationuser member
WHERE member.organization_id = $1 AND member.id = $2
FOR NO KEY UPDATE OF member
`

var changedOrganizationMemberDocumentSQL = `
SELECT ` + organizationMemberDetailDocumentSQL + `
FROM organizations_ext_organizationuser member
` + organizationMemberDocumentJoinsSQL + `
WHERE member.organization_id = $1 AND member.id = $2
`

const organizationMembershipLockNamespace = 2098071486

type organizationMemberRoleScope struct {
	authenticated  bool
	scoped         bool
	organizationID int64
	memberID       int64
	role           int
	tokenScopes    int64
}

func queryOrganizationMemberRoleScope(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string, requiredScope int64,
) (organizationMemberRoleScope, error) {
	var scope organizationMemberRoleScope
	err := tx.QueryRow(ctx, organizationMemberRoleScopeSQL, session.accountID, session.passwordVersion[:],
		token, requiredScope, orgID, slug,
	).Scan(&scope.authenticated, &scope.scoped, &scope.organizationID, &scope.memberID, &scope.role, &scope.tokenScopes)
	return scope, err
}

func lockOrganizationMemberships(ctx context.Context, tx pgx.Tx, organizationID int64) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::integer, hashint8($2::bigint))",
		organizationMembershipLockNamespace, organizationID)
	return err
}

func readOrganizationMemberRoleScope(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, slug string,
) (organizationMemberRoleScope, error) {
	scope, err := queryOrganizationMemberRoleScope(ctx, tx, session, token, orgID, slug, glitchTipMemberWriteScopes)
	switch {
	case err != nil:
		return scope, err
	case !scope.authenticated:
		return scope, &organizationMemberWriteError{http.StatusUnauthorized, "Unauthorized"}
	case !scope.scoped:
		return scope, &organizationMemberWriteError{http.StatusForbidden,
			organizationMemberWriteScopeMessage + "your token grants none of them."}
	case scope.organizationID == 0:
		return scope, &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case scope.role < 0 || scope.role >= len(organizationRoleNames):
		return scope, &organizationMemberWriteError{http.StatusForbidden, "Permission denied."}
	case scope.role < 2:
		return scope, &organizationMemberWriteError{http.StatusForbidden,
			organizationMemberWriteScopeMessage + "your role in this organization (" + organizationRoleNames[scope.role] + ") holds none of them."}
	default:
		return scope, nil
	}
}

func (p *portal) changeOrganizationMemberRoleAPI(w http.ResponseWriter, r *http.Request) {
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

	fields := readGlitchTipAPIFields(w, r, 64<<10)
	var name string
	if err := json.Unmarshal(fields["orgRole"], &name); err != nil {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Choose a valid organization role.")
		return
	}
	role := organizationMemberRole(name)
	if role < 0 {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Choose a valid organization role.")
		return
	}

	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	memberID := positiveID(rawID)
	document, err := p.updateOrganizationMemberRole(r.Context(), session, token, orgID, slug, memberID, role)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		writeGlitchTipAPIError(w, failure.status, failure.detail)
	case err != nil:
		readError(w, r, "change organization member role", err)
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}

func (p *portal) updateOrganizationMemberRole(ctx context.Context, session browserSession,
	token string, orgID int, slug string, memberID int64, role int,
) (json.RawMessage, error) {
	var document json.RawMessage
	err := pgx.BeginTxFunc(ctx, p.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var err error
		document, err = changeOrganizationMemberRole(ctx, tx, session, token, orgID, slug, memberID, role)
		return err
	})
	return document, err
}

func changeOrganizationMemberRole(ctx context.Context, tx pgx.Tx, session browserSession, token string,
	orgID int, slug string, memberID int64, role int,
) (json.RawMessage, error) {
	scope, err := readOrganizationMemberRoleScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return nil, err
	}
	// Serialize role edits in this organization so two requests cannot remove the last Owner.
	if err := lockOrganizationMemberships(ctx, tx, scope.organizationID); err != nil {
		return nil, err
	}
	// Use the current actor role after waiting for another role edit to commit.
	current, err := readOrganizationMemberRoleScope(ctx, tx, session, token, orgID, slug)
	if err != nil {
		return nil, err
	}
	if current.organizationID != scope.organizationID {
		return nil, &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	}
	scope = current
	var currentRole int
	var anotherOwner bool
	err = tx.QueryRow(ctx, organizationMemberRoleTargetSQL, scope.organizationID, memberID).Scan(&currentRole, &anotherOwner)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
	case err != nil:
		return nil, err
	case max(currentRole, role) > scope.role:
		return nil, organizationMemberRoleCeiling(scope.role, max(currentRole, role))
	case role < 3 && !anotherOwner:
		return nil, &organizationMemberWriteError{http.StatusUnprocessableEntity, "Organization must have at least one owner"}
	}

	if _, err := tx.Exec(ctx, `
UPDATE organizations_ext_organizationuser SET role = $3, modified = statement_timestamp()
WHERE organization_id = $1 AND id = $2`, scope.organizationID, memberID, role); err != nil {
		return nil, err
	}
	var document json.RawMessage
	err = tx.QueryRow(ctx, changedOrganizationMemberDocumentSQL, scope.organizationID, memberID).Scan(&document)
	return document, err
}
