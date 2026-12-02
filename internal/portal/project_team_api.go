package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

func (p *portal) projectTeamAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug, teamSlug := r.PathValue("project"), r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(projectSlug) || !projectRESTSlugPattern.MatchString(teamSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	query, success := glitchTipProjectTeamAttachSQL, http.StatusCreated
	if r.Method == http.MethodDelete {
		query, success = glitchTipProjectTeamDetachSQL, http.StatusOK
	}

	var authenticated, scoped, member, permitted bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), query,
		token, glitchTipOrganizationWriteScope, orgID, orgSlug, projectSlug, teamSlug).
		Scan(&authenticated, &scoped, &member, &permitted, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "project team update failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires org:write.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The organization scope exceeds the organization's role.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(success)
		_, _ = w.Write(document)
	}
}

const glitchTipProjectTeamTargetSQL = glitchTipProjectAccessSQL + `,
team_target AS (
	SELECT p.id AS project_id, t.id AS team_id
	FROM reachable_project scope
	JOIN projects_project p ON p.id = scope.id
	JOIN teams_team t ON t.organization_id = p.organization_id AND t.slug = $6
)
`

const glitchTipProjectTeamAttachChangeSQL = `attached AS (
	INSERT INTO teams_team_projects (team_id, project_id)
	SELECT team_id, project_id FROM team_target
	ON CONFLICT (team_id, project_id) DO NOTHING
)`

const glitchTipProjectTeamAttachSQL = glitchTipProjectTeamTargetSQL + `,
` + glitchTipProjectTeamAttachChangeSQL + `,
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
` + glitchTipProjectTeamResultSQL

const glitchTipProjectTeamDetachChangeSQL = `detached AS (
	DELETE FROM teams_team_projects tp
	USING team_target target
	WHERE tp.project_id = target.project_id AND tp.team_id = target.team_id
	RETURNING tp.project_id, tp.team_id
)`

const glitchTipProjectTeamDetachSQL = glitchTipProjectTeamTargetSQL + `,
` + glitchTipProjectTeamDetachChangeSQL + `,
effective_teams AS (
	SELECT tp.team_id
	FROM detached d JOIN teams_team_projects tp ON tp.project_id = d.project_id
	WHERE tp.team_id <> d.team_id
),
project_result AS (
	SELECT project_id FROM detached
)
` + glitchTipProjectTeamResultSQL

const glitchTipProjectTeamResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	(
		SELECT jsonb_build_object(` + glitchTipProjectFieldsSQL + `,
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
