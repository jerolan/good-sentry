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

const organizationTeamMembershipTargetSQL = organizationScopedViewerSQL + `,
team_assignment AS (
	SELECT t.id AS team_id, m.id AS member_id, m.id = o.viewer_member_id AS own_membership,
		(
			(o.open_membership AND m.user_id = c.user_id) OR o.viewer_role >= CASE WHEN EXISTS (
				SELECT 1 FROM teams_team_members membership
				WHERE membership.team_id = t.id AND membership.organizationuser_id = o.viewer_member_id
			) THEN 1 ELSE 2 END
		) IS TRUE AND (NOT $12::boolean OR m.id <> o.viewer_member_id)
			AND o.viewer_role >= $13::integer AS can_change
	FROM organization_scope o
	CROSS JOIN credential c
	JOIN teams_team t ON t.organization_id = o.id AND t.slug = $7
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
		AND (($9::boolean AND m.user_id = c.user_id) OR (NOT $9::boolean AND m.id = $10::bigint))
	WHERE o.viewer_allowed AND (c.scopes & $11::bigint) <> 0
),`

const organizationTeamAdditionSQL = organizationTeamMembershipTargetSQL + `
added AS (
	INSERT INTO teams_team_members (team_id, organizationuser_id)
	SELECT team_id, member_id FROM team_assignment WHERE can_change
	ON CONFLICT (team_id, organizationuser_id) DO NOTHING
)
` + organizationTeamMembershipResultSQL

const organizationTeamRemovalSQL = organizationTeamMembershipTargetSQL + `
removed AS (
	DELETE FROM teams_team_members link
	USING team_assignment candidate
	WHERE candidate.can_change AND link.team_id = candidate.team_id
		AND link.organizationuser_id = candidate.member_id
)
` + organizationTeamMembershipResultSQL

const organizationTeamMembershipResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE (scopes & $11::bigint) <> 0),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	EXISTS (SELECT 1 FROM team_assignment),
	EXISTS (SELECT 1 FROM team_assignment WHERE own_membership),
	EXISTS (SELECT 1 FROM team_assignment WHERE can_change)`

type organizationTeamMembershipTarget struct {
	self        bool
	memberID    int64
	delegated   bool
	minimumRole int
}

type organizationTeamMembershipAccess struct {
	authenticated bool
	writeScope    bool
	viewerRole    int
	roleAllowed   bool
	targetFound   bool
	ownMembership bool
	canChange     bool
}

func (p *portal) organizationTeamMembershipAPI(w http.ResponseWriter, r *http.Request) {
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
	remove := r.Method == http.MethodDelete
	document, err := p.changeOrganizationTeamMembership(r.Context(), session, token, orgID, orgSlug, teamSlug, organizationTeamMembershipTarget{self: self, memberID: memberID}, remove)
	var denied *organizationMemberWriteError
	switch {
	case errors.As(err, &denied):
		writeGlitchTipAPIError(w, denied.status, denied.detail)
	case err != nil:
		readError(w, r, "change organization team membership", err)
	default:
		status := http.StatusCreated
		if remove {
			status = http.StatusOK
		}
		w.WriteHeader(status)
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

func (p *portal) changeOrganizationTeamMembership(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, teamSlug string, target organizationTeamMembershipTarget, remove bool,
) (json.RawMessage, error) {
	query := organizationTeamAdditionSQL
	if remove {
		query = organizationTeamRemovalSQL
	}
	var document json.RawMessage
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var access organizationTeamMembershipAccess
		err := tx.QueryRow(ctx, query, session.accountID, session.passwordVersion[:],
			token, organizationTeamDetailReadScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
			target.self, target.memberID, glitchTipTeamWriteScopes, target.delegated, target.minimumRole,
		).Scan(&access.authenticated, &access.writeScope, &access.viewerRole, &access.roleAllowed,
			&access.targetFound, &access.ownMembership, &access.canChange)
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
		case target.delegated && access.ownMembership:
			return &organizationMemberWriteError{http.StatusForbidden, "Use the Teams directory to change your own membership."}
		case !access.canChange:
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
