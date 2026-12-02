package portal

import (
	"context"
	"net/http"
)

const organizationTeamAvailableProjectsSQL = organizationScopedViewerSQL + `
SELECT COALESCE((
	SELECT jsonb_agg(jsonb_build_object('id', p.id::text, 'name', p.name) ORDER BY p.name, p.id)
	FROM organization_scope scope
	JOIN teams_team t ON t.organization_id = scope.id AND t.slug = $7
	JOIN projects_project p ON p.organization_id = scope.id AND NOT p.is_deleted
	WHERE scope.viewer_allowed AND NOT EXISTS (
		SELECT 1 FROM teams_team_projects link WHERE link.team_id = t.id AND link.project_id = p.id
	)
), '[]'::jsonb)
`

const organizationTeamProjectTargetSQL = organizationScopedViewerSQL + `,
team_target AS (
	SELECT t.id AS team_id, p.id AS project_id
	FROM organization_scope scope
	JOIN organizations_ext_organizationuser actor ON actor.id = scope.viewer_member_id
	JOIN teams_team t ON t.organization_id = scope.id AND t.slug = $7 AND ($10::bigint = 0 OR t.id = $10)
	JOIN projects_project p ON p.organization_id = scope.id AND p.id = $9 AND NOT p.is_deleted
	WHERE scope.viewer_allowed AND COALESCE(($8::bigint[])[actor.role + 1], 0) & $4::bigint <> 0
	FOR SHARE OF actor, t, p
)
`

const organizationTeamProjectResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM organization_scope),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	COALESCE((SELECT slug FROM organization_scope WHERE viewer_allowed), ''),
`

const organizationTeamAddProjectSQL = organizationTeamProjectTargetSQL + ",\n" + glitchTipProjectTeamAttachChangeSQL +
	organizationTeamProjectResultSQL + "EXISTS (SELECT 1 FROM team_target)"

const organizationTeamRemoveProjectSQL = organizationTeamProjectTargetSQL + ",\n" + glitchTipProjectTeamDetachChangeSQL +
	organizationTeamProjectResultSQL + "EXISTS (SELECT 1 FROM detached)"

func canEditOrganizationTeamProjects(role int) bool {
	scopes := organizationDetailScopeByRole
	return role >= 0 && role < len(scopes) && scopes[role]&glitchTipOrganizationWriteScope != 0
}

func (p *portal) organizationTeamAvailableProjects(ctx context.Context, session browserSession,
	orgID int, orgSlug, team string,
) ([]organizationTeamProjectRow, error) {
	var projects []organizationTeamProjectRow
	err := p.db.QueryRow(ctx, organizationTeamAvailableProjectsSQL, session.accountID, session.passwordVersion[:],
		"", glitchTipOrganizationWriteScope, orgID, orgSlug, team, organizationDetailScopeByRole[:],
	).Scan(&projects)
	return projects, err
}

func (p *portal) addOrganizationTeamProject(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, orgSlug, team string,
) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["project_id"]) != 1 {
		http.Error(w, "Choose a project.", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PostForm.Get("project_id"))
	if projectID == 0 {
		http.Error(w, "Choose a project.", http.StatusBadRequest)
		return
	}
	p.writeOrganizationTeamProject(w, r, session, orgID, orgSlug, team, projectID, 0, organizationTeamAddProjectSQL)
}

func (p *portal) writeOrganizationTeamProject(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, orgSlug, team string, projectID, teamID int64, query string,
) {
	var authenticated, member, permitted, found bool
	var canonicalOrganization string
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:],
		"", glitchTipOrganizationWriteScope, orgID, orgSlug, team, organizationDetailScopeByRole[:], projectID, teamID,
	).Scan(&authenticated, &member, &permitted, &canonicalOrganization, &found)
	switch {
	case err != nil:
		readError(w, r, "change project link from team Projects", err)
	case !authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case !member:
		http.NotFound(w, r)
	case !permitted:
		http.Error(w, "Managers and owners can change projects on this team.", http.StatusForbidden)
	case !found:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, "/"+canonicalOrganization+"/settings/teams/"+team+"/projects", http.StatusSeeOther)
	}
}
