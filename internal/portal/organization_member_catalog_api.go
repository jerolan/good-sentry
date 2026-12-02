package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const glitchTipMemberReadScope = 1 << 13
const glitchTipMemberCatalogScopes = 7 << 13
const glitchTipMemberRequiredScopes = "['member:admin', 'member:read', 'member:write']"
const glitchTipMemberMissingScope = "Permission denied. This endpoint requires one of " +
	glitchTipMemberRequiredScopes + "; your token grants none of them."

const organizationMemberAccessSQL = organizationAPICredentialSQL + `,
organization_member_viewer AS NOT MATERIALIZED (
	SELECT o.id AS organization_id, o.name AS organization_name, o.slug AS organization_slug,
		viewer.role, viewer.id AS viewer_member_id,
		(viewer.role IN (2, 3) OR (viewer.role IN (0, 1) AND (c.scopes & $7::bigint) <> 0)) AS permitted
	FROM credential c
	JOIN organizations_ext_organizationuser viewer ON viewer.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = viewer.organization_id
	WHERE c.allowed AND NOT o.is_deleted
		AND (($5 <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
)`

const visibleOrganizationMembersSQL = `,
visible_members AS NOT MATERIALIZED (
	SELECT member.id, member.created, member.organization_id, member.role, member.user_id, member.email
	FROM organization_member_viewer viewer
	JOIN organizations_ext_organizationuser member ON member.organization_id = viewer.organization_id
	WHERE viewer.permitted
)`

const organizationMemberCatalogRowsSQL = `,
catalog_team AS (
	SELECT team.id, team.created
	FROM organization_member_viewer viewer
	JOIN teams_team team ON team.organization_id = viewer.organization_id
	WHERE viewer.permitted AND team.slug = $8
),
assignable_team AS (
	SELECT team.id
	FROM catalog_team team
	CROSS JOIN organization_member_viewer viewer
	WHERE $14::boolean AND (viewer.role IN (2, 3) OR (
		viewer.role = 1 AND EXISTS (
			SELECT 1 FROM teams_team_members actor_membership
			WHERE actor_membership.team_id = team.id
				AND actor_membership.organizationuser_id = viewer.viewer_member_id
		)
	))
),
catalog_members AS NOT MATERIALIZED (
	SELECT member.* FROM visible_members member
	WHERE $8::text = '' OR EXISTS (
		SELECT 1 FROM teams_team_members membership
		WHERE membership.organizationuser_id = member.id
			AND membership.team_id = (SELECT id FROM catalog_team)
	)
)`

const organizationMemberDocumentJoinsSQL = `
	LEFT JOIN users_user u ON u.id = member.user_id
	LEFT JOIN organizations_ext_organizationowner owner ON owner.organization_id = member.organization_id
		AND owner.organization_user_id = member.id
	LEFT JOIN (VALUES (0, 'Member'), (1, 'Admin'), (2, 'Manager'), (3, 'Owner')) roles(id, name)
		ON roles.id = member.role
`

var organizationMemberDocumentSQL = fmt.Sprintf(`jsonb_build_object(
	'id', member.id::text,
	'dateCreated', %s,
	'email', COALESCE(u.email, member.email),
	'role', lower(roles.name),
	'roleName', roles.name,
	'pending', member.user_id IS NULL,
	'isOwner', owner.organization_user_id IS NOT NULL,
	'user', CASE WHEN u.id IS NULL THEN NULL ELSE %s END
)`, fmt.Sprintf(accountProfileDateSQL, "member.created"), accountProfileDocumentSQL)

type organizationTeamMemberChoice struct {
	ID    string
	Email string
}

type organizationMemberCatalogData struct {
	authenticated    bool
	scoped           bool
	organizationName string
	organizationSlug string
	viewerMemberID   string
	teamCreated      *time.Time
	canInvite        bool
	canAssignTeam    bool
	memberChoices    []organizationTeamMemberChoice
	hits             int
	items            []datedCatalogItem
}

func (p *portal) readOrganizationMemberCatalog(ctx context.Context, session browserSession, token string,
	orgID int, slug, team string, limit int, cursor catalogCursor[time.Time],
	includeMemberChoices bool,
) (organizationMemberCatalogData, error) {
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := organizationMemberAccessSQL + visibleOrganizationMembersSQL + organizationMemberCatalogRowsSQL + fmt.Sprintf(`,
page AS (
	SELECT member.* FROM catalog_members member
	WHERE ($12::timestamptz IS NULL AND ($9::timestamptz IS NULL OR member.created %s $9))
		OR ($12 IS NOT NULL AND (member.created, member.id) %s ($12, $13::bigint))
	ORDER BY member.created %s, member.id %s
	OFFSET $10 LIMIT $11
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT organization_name FROM organization_member_viewer WHERE permitted), ''),
	COALESCE((SELECT organization_slug FROM organization_member_viewer WHERE permitted), ''),
	COALESCE((SELECT viewer_member_id::text FROM organization_member_viewer WHERE permitted), ''),
	(SELECT created FROM catalog_team),
	EXISTS (SELECT 1 FROM organization_member_viewer WHERE permitted AND role IN (2, 3)),
	EXISTS (SELECT 1 FROM assignable_team),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id', member.id::text, 'email', COALESCE(u.email, member.email))
			ORDER BY member.created DESC, member.id DESC)
		FROM assignable_team team CROSS JOIN visible_members member
		LEFT JOIN users_user u ON u.id = member.user_id
		WHERE NOT EXISTS (
			SELECT 1 FROM teams_team_members membership
			WHERE membership.team_id = team.id AND membership.organizationuser_id = member.id
		)
	), '[]'::jsonb),
	(SELECT count(*) FROM (SELECT 1 FROM catalog_members LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', member.id, 'position', member.created, 'document', `+organizationMemberDocumentSQL+`
		) ORDER BY member.created %s, member.id %s)
		FROM page member
		`+organizationMemberDocumentJoinsSQL+`
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var data organizationMemberCatalogData
	err := p.db.QueryRow(ctx, query, session.accountID, session.passwordVersion[:],
		token, glitchTipMemberCatalogScopes, orgID, slug, glitchTipMemberReadScope,
		team, cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID, includeMemberChoices,
	).Scan(&data.authenticated, &data.scoped, &data.organizationName, &data.organizationSlug,
		&data.viewerMemberID, &data.teamCreated, &data.canInvite,
		&data.canAssignTeam, &data.memberChoices, &data.hits, &data.items)
	return data, err
}

func (p *portal) organizationMemberCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	limit, cursor, valid := catalogQuery(r.URL.Query())
	data, err := p.readOrganizationMemberCatalog(r.Context(), session, token, orgID, slug, r.PathValue("team"), limit, cursor, false)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "organization member catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, glitchTipMemberMissingScope)
		return
	}

	page, previous, next := datedCatalogPage(data.items, limit, cursor)
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, data.hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}
