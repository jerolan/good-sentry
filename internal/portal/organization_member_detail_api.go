package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

var organizationMemberDetailDocumentSQL = organizationMemberDocumentSQL + ` || jsonb_build_object('teams', COALESCE((
	SELECT jsonb_agg(team.slug ORDER BY team.id)
	FROM teams_team_members membership
	JOIN teams_team team ON team.id = membership.team_id AND team.organization_id = member.organization_id
	WHERE membership.organizationuser_id = member.id
), '[]'::jsonb))`

var organizationMemberDetailSQL = organizationMemberAccessSQL + visibleOrganizationMembersSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT role FROM organization_member_viewer), -1),
	COALESCE((SELECT permitted FROM organization_member_viewer), false),
	COALESCE((SELECT organization_slug FROM organization_member_viewer WHERE permitted), ''),
	COALESCE((SELECT organization_name FROM organization_member_viewer WHERE permitted), ''),
	COALESCE((SELECT viewer_member_id::text FROM organization_member_viewer WHERE permitted), ''),
	(
		SELECT ` + organizationMemberDetailDocumentSQL + `
		FROM visible_members member
		` + organizationMemberDocumentJoinsSQL + `
		WHERE member.id = $8
	)`

type organizationMemberDetailData struct {
	authenticated    bool
	scoped           bool
	permitted        bool
	role             int
	organizationSlug string
	organizationName string
	viewerMemberID   string
	document         json.RawMessage
}

func (p *portal) readOrganizationMemberDetail(ctx context.Context, session browserSession, token string,
	orgID int, slug string, memberID int64,
) (organizationMemberDetailData, error) {
	var data organizationMemberDetailData
	err := p.db.QueryRow(ctx, organizationMemberDetailSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipMemberCatalogScopes, orgID, slug, glitchTipMemberReadScope, memberID).
		Scan(&data.authenticated, &data.scoped, &data.role, &data.permitted, &data.organizationSlug, &data.organizationName, &data.viewerMemberID, &data.document)
	return data, err
}

func (p *portal) organizationMemberDetailAPI(w http.ResponseWriter, r *http.Request) {
	rawID := r.PathValue("member")
	if rawID == "" || strings.Trim(rawID, "0123456789") != "" {
		http.NotFound(w, r)
		return
	}
	memberID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		memberID = 0
	}

	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))

	data, err := p.readOrganizationMemberDetail(r.Context(), session, token, orgID, slug, memberID)
	switch {
	case err != nil:
		readError(w, r, "read organization member detail", err)
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, glitchTipMemberMissingScope)
	case data.role == -1:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !data.permitted:
		roleName := "Member"
		if data.role == 1 {
			roleName = "Admin"
		}
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			glitchTipMemberRequiredScopes+"; your role ("+roleName+") grants them but the API token you used does not.")
	case len(data.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_ = json.NewEncoder(w).Encode(data.document)
	}
}
