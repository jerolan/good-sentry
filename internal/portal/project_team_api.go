package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

func (p *portal) projectTeamAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	if session.accountID > 0 && !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Project team changes require HTTPS")
		return
	}
	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug, teamSlug := r.PathValue("project"), r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(projectSlug) || !projectRESTSlugPattern.MatchString(teamSlug) {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	query, success := projectTeamAttachSQL, http.StatusCreated
	if r.Method == http.MethodDelete {
		query, success = projectTeamDetachSQL, http.StatusOK
	}

	var authenticated, scoped, member, permitted bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), query,
		session.accountID, session.passwordVersion[:], token, organizationWriteScope, orgID, orgSlug, projectSlug, organizationDetailScopeByRole[:], teamSlug).
		Scan(&authenticated, &scoped, &member, &permitted, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "project team update failed")
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires org:write.")
	case !member:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeAPIError(w, http.StatusForbidden, "The organization scope exceeds the organization's role.")
	case len(document) == 0:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(success)
		_, _ = w.Write(document)
	}
}

const projectTeamTargetSQL = scopedProjectAccessSQL + `,
team_target AS (
	SELECT p.id AS project_id, t.id AS team_id
	FROM reachable_project scope
	JOIN projects_project p ON p.id = scope.id
	JOIN teams_team t ON t.organization_id = p.organization_id AND t.slug = $9
)
`

const projectTeamAttachChangeSQL = `attached AS (
	INSERT INTO teams_team_projects (team_id, project_id)
	SELECT team_id, project_id FROM team_target
	ON CONFLICT (team_id, project_id) DO NOTHING
)`

const projectTeamAttachSQL = projectTeamTargetSQL + `,
` + projectTeamAttachChangeSQL + `,
effective_teams AS (
	SELECT tp.team_id
	FROM team_target target JOIN teams_team_projects tp ON tp.project_id = target.project_id
	UNION
	-- The write and read use the same snapshot. Include the target on inserts and retries.
	SELECT team_id FROM team_target
),
project_result AS (
	SELECT project_id FROM team_target
)
` + projectTeamResultSQL

const projectTeamDetachChangeSQL = `detached AS (
	DELETE FROM teams_team_projects tp
	USING team_target target
	WHERE tp.project_id = target.project_id AND tp.team_id = target.team_id
	RETURNING tp.project_id, tp.team_id
)`

const projectTeamDetachSQL = projectTeamTargetSQL + `,
` + projectTeamDetachChangeSQL + `,
effective_teams AS (
	SELECT tp.team_id
	FROM detached d JOIN teams_team_projects tp ON tp.project_id = d.project_id
	WHERE tp.team_id <> d.team_id
),
project_result AS (
	SELECT project_id FROM detached
)
` + projectTeamResultSQL

const projectTeamResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_scope),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(
		SELECT jsonb_build_object(` + projectFieldsSQL + `,
			'isMember', EXISTS (
				SELECT 1 FROM effective_teams et
				JOIN teams_team_members tm ON tm.team_id = et.team_id
				JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
				WHERE m.organization_id = p.organization_id AND m.user_id = c.user_id
			),
			'teams', COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', t.id::text, 'slug', t.slug) ORDER BY t.id)
				FROM effective_teams et JOIN teams_team t ON t.id = et.team_id
			), '[]'::jsonb)
		)
		FROM project_result result
		JOIN projects_project p ON p.id = result.project_id
		CROSS JOIN credential c
	)`
