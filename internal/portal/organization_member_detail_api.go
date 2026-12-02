package portal

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

var organizationMemberDetailSQL = organizationMemberAccessSQL + visibleOrganizationMembersSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT role FROM organization_member_viewer), -1),
	COALESCE((SELECT permitted FROM organization_member_viewer), false),
	(
		SELECT ` + organizationMemberDocumentSQL + ` || jsonb_build_object('teams', COALESCE((
			SELECT jsonb_agg(team.slug ORDER BY team.id)
			FROM teams_team_members membership
			JOIN teams_team team ON team.id = membership.team_id AND team.organization_id = member.organization_id
			WHERE membership.organizationuser_id = member.id
		), '[]'::jsonb))
		FROM visible_members member
		` + organizationMemberDocumentJoinsSQL + `
		WHERE member.id = $8
	)`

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

	var authenticated, scoped, permitted bool
	var role int
	var document json.RawMessage
	err = p.db.QueryRow(r.Context(), organizationMemberDetailSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipMemberCatalogScopes, orgID, slug, glitchTipMemberReadScope, memberID).
		Scan(&authenticated, &scoped, &role, &permitted, &document)
	switch {
	case err != nil:
		readError(w, r, "read organization member detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, glitchTipMemberMissingScope)
	case role == -1:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		roleName := "Member"
		if role == 1 {
			roleName = "Admin"
		}
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			glitchTipMemberRequiredScopes+"; your role ("+roleName+") grants them but the API token you used does not.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}
