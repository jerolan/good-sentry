package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

func (p *portal) projectDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if strings.ContainsAny(projectSlug, "/\x00") {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	var authenticated, scoped, member, permitted bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), glitchTipProjectDetailSQL,
		token, glitchTipProjectReadScopes, orgID, orgSlug, projectSlug,
	).Scan(&authenticated, &scoped, &member, &permitted, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "project detail API database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_, _ = w.Write(document)
	}
}

const glitchTipProjectDetailSQL = glitchTipProjectAccessSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	(
		SELECT jsonb_build_object(
			'id', p.id::text,
			'name', p.name,
			'slug', p.slug,
			'platform', p.platform,
			'eventThrottleRate', p.event_throttle_rate,
			'scrubIPAddresses', p.scrub_ip_addresses,
			'dateCreated', to_char(p.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
			'firstEvent', to_char(p.first_event AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
			'avatar', '{"avatarType":"","avatarUuid":null}'::jsonb,
			'color', '',
			'features', '[]'::jsonb,
			'hasAccess', true,
			'isBookmarked', false,
			'isInternal', false,
			'isPublic', false,
			'isMember', EXISTS (
				SELECT 1 FROM teams_team_projects tp
				JOIN teams_team_members tm ON tm.team_id = tp.team_id
				JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
				WHERE tp.project_id = p.id AND m.organization_id = p.organization_id AND m.user_id = c.user_id
			),
			'organization', jsonb_build_object(
				'id', o.id::text,
				'name', o.name,
				'slug', o.slug,
				'isAcceptingEvents', o.is_accepting_events,
				'eventThrottleRate', o.event_throttle_rate,
				'dateCreated', to_char(o.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
				'avatar', '{"avatarType":"","avatarUuid":null}'::jsonb,
				'status', '{"id":"active","name":"active"}'::jsonb,
				'isEarlyAdopter', false,
				'require2fa', false
			)
		)
		FROM reachable_project scope
		JOIN projects_project p ON p.id = scope.id
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		CROSS JOIN credential c
	)`
