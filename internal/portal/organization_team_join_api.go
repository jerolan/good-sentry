package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const organizationTeamMembershipPath = "/api/0/organizations/{organization}/members/{member}/teams/{team}/{$}"

const organizationTeamAdditionSQL = organizationScopedViewerSQL + `,
team_assignment AS (
	SELECT t.id AS team_id, m.id AS member_id,
		(
			(o.open_membership AND m.user_id = c.user_id) OR o.viewer_role >= CASE WHEN EXISTS (
				SELECT 1 FROM teams_team_members membership
				WHERE membership.team_id = t.id AND membership.organizationuser_id = o.viewer_member_id
			) THEN 1 ELSE 2 END
		) IS TRUE AS can_assign
	FROM organization_scope o
	CROSS JOIN credential c
	JOIN teams_team t ON t.organization_id = o.id AND t.slug = $7
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
		AND (($9::boolean AND m.user_id = c.user_id) OR (NOT $9::boolean AND m.id = $10::bigint))
	WHERE o.viewer_allowed AND (c.scopes & $11::bigint) <> 0
),
added AS (
	INSERT INTO teams_team_members (team_id, organizationuser_id)
	SELECT team_id, member_id FROM team_assignment WHERE can_assign
	ON CONFLICT (team_id, organizationuser_id) DO NOTHING
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE (scopes & $11::bigint) <> 0),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	EXISTS (SELECT 1 FROM team_assignment),
	EXISTS (SELECT 1 FROM team_assignment WHERE can_assign)`

type organizationTeamAdditionAccess struct {
	authenticated bool
	writeScope    bool
	viewerRole    int
	roleAllowed   bool
	targetFound   bool
	canAssign     bool
}

func (p *portal) organizationTeamJoinAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	teamSlug, rawTarget := r.PathValue("team"), r.PathValue("member")
	if !projectRESTSlugPattern.MatchString(teamSlug) || !projectRESTSlugPattern.MatchString(rawTarget) {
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

	self := rawTarget == "me"
	var memberID int64
	if !self {
		var err error
		memberID, err = strconv.ParseInt(rawTarget, 10, 64)
		if err != nil {
			writeOrganizationTeamMemberTargetIssue(w)
			return
		}
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	document, err := p.addOrganizationTeamMember(r.Context(), session, token, orgID, orgSlug, teamSlug, self, memberID)
	var denied *organizationMemberWriteError
	switch {
	case errors.As(err, &denied):
		writeGlitchTipAPIError(w, denied.status, denied.detail)
	case err != nil:
		readError(w, r, "add organization team member", err)
	default:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(document)
	}
}

func writeOrganizationTeamMemberTargetIssue(w http.ResponseWriter) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string][]glitchTipValidationIssue{"detail": {
		{Type: "literal_error", Location: []string{"path", "member_id", "literal['me']"},
			Message: "Input should be 'me'", Context: map[string]any{"expected": "'me'"}},
		{Type: "int_parsing", Location: []string{"path", "member_id", "int"},
			Message: "Input should be a valid integer, unable to parse string as an integer"},
	}})
}

func (p *portal) addOrganizationTeamMember(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, teamSlug string, self bool, memberID int64,
) (json.RawMessage, error) {
	var document json.RawMessage
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var access organizationTeamAdditionAccess
		err := tx.QueryRow(ctx, organizationTeamAdditionSQL, session.accountID, session.passwordVersion[:],
			token, organizationTeamDetailReadScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
			self, memberID, organizationTeamRenameScopes,
		).Scan(&access.authenticated, &access.writeScope, &access.viewerRole, &access.roleAllowed,
			&access.targetFound, &access.canAssign)
		switch {
		case err != nil:
			return err
		case !access.authenticated:
			return &organizationMemberWriteError{http.StatusUnauthorized, "Unauthorized"}
		case !access.writeScope:
			return &organizationMemberWriteError{http.StatusForbidden, "Permission denied"}
		case access.viewerRole < 0:
			return &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
		case !access.roleAllowed:
			return &organizationMemberWriteError{http.StatusForbidden, organizationRoleScopeDenial(access.viewerRole,
				organizationTeamCatalogScopesByRole[:], organizationTeamDetailReadScopes, organizationTeamDetailScopeNames)}
		case !access.targetFound:
			return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
		case !access.canAssign:
			return &organizationMemberWriteError{http.StatusForbidden, "Must be admin to modify teams"}
		}

		data, err := loadOrganizationTeamDetail(ctx, tx.QueryRow, session, token, orgID, orgSlug, teamSlug)
		if err != nil {
			return err
		}
		if len(data.document) == 0 {
			return &organizationMemberWriteError{http.StatusNotFound, "Not Found"}
		}
		document = data.document
		return nil
	})
	return document, err
}
