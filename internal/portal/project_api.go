package portal

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

var projectRESTSlugPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (p *portal) projectAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if !projectRESTSlugPattern.MatchString(projectSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	query := glitchTipProjectDetailSQL
	params := []any{token, glitchTipProjectReadScopes, orgID, orgSlug, projectSlug}
	valid := true
	if r.Method == http.MethodPut {
		query = glitchTipProjectUpdateSQL
		params[1] = glitchTipProjectWriteScopes
		var update projectAPIUpdate
		update, valid = readProjectAPIUpdate(readGlitchTipAPIFields(w, r, p.ingestLimits.requestBytes))
		params = append(params, update.name, update.slug, update.platformSupplied, update.platform, update.rate, valid)
	}
	var authenticated, scoped, member, permitted bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), query, params...).Scan(&authenticated, &scoped, &member, &permitted, &document)
	if err != nil {
		var constraint *pgconn.PgError
		if errors.As(err, &constraint) && constraint.Code == "23505" {
			writeGlitchTipAPIError(w, http.StatusConflict, "The project slug already exists.")
			return
		}
		slog.ErrorContext(r.Context(), "project API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a project name and valid project metadata.")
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

const glitchTipProjectDetailSQL = glitchTipProjectAccessSQL + `,
project_result AS (
	SELECT p.* FROM reachable_project scope JOIN projects_project p ON p.id = scope.id
)
` + glitchTipProjectResultSQL

const glitchTipProjectUpdateSQL = glitchTipProjectAccessSQL + `,
project_result AS (
	UPDATE projects_project AS p
	SET name = $6,
		slug = COALESCE($7::text, p.slug),
		platform = CASE WHEN $8::boolean THEN $9::text ELSE p.platform END,
		event_throttle_rate = COALESCE($10::smallint, p.event_throttle_rate)
	FROM reachable_project scope
	WHERE p.id = scope.id AND $11::boolean
	RETURNING p.*
)
` + glitchTipProjectResultSQL

const glitchTipProjectFieldsSQL = `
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
			'isPublic', false`

const glitchTipProjectIsMemberSQL = `EXISTS (
				SELECT 1 FROM teams_team_projects tp
				JOIN teams_team_members tm ON tm.team_id = tp.team_id
				JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
				WHERE tp.project_id = p.id AND m.organization_id = p.organization_id AND m.user_id = c.user_id
			)`

const glitchTipOrganizationFieldsSQL = `
				'id', o.id::text,
				'name', o.name,
				'slug', o.slug,
				'isAcceptingEvents', o.is_accepting_events,
				'eventThrottleRate', o.event_throttle_rate,
				'avatar', '{"avatarType":"","avatarUuid":null}'::jsonb,
				'status', '{"id":"active","name":"active"}'::jsonb,
				'isEarlyAdopter', false,
				'require2fa', false`

const glitchTipProjectOrganizationSQL = `jsonb_build_object(` + glitchTipOrganizationFieldsSQL + `,
				'dateCreated', to_char(o.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')
)`

const glitchTipProjectResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	(
		SELECT jsonb_build_object(
` + glitchTipProjectFieldsSQL + `,
			'isMember', ` + glitchTipProjectIsMemberSQL + `,
			'organization', ` + glitchTipProjectOrganizationSQL + `
		)
		FROM project_result p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		CROSS JOIN credential c
	)`

type projectAPIUpdate struct {
	name             string
	slug             *string
	platform         *string
	platformSupplied bool
	rate             *int16
}

func readProjectAPIUpdate(fields map[string]json.RawMessage) (projectAPIUpdate, bool) {
	var name *string
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validGlitchTipAPIText(*name, 64) {
		return projectAPIUpdate{}, false
	}
	update := projectAPIUpdate{name: *name}
	if raw, supplied := fields["slug"]; supplied {
		if json.Unmarshal(raw, &update.slug) != nil {
			return projectAPIUpdate{}, false
		}
		if update.slug == nil || *update.slug == "" {
			slug := projectSlugFromName(update.name)
			if slug == "" {
				slug = "project"
			}
			update.slug = &slug
		}
		if !validGlitchTipAPIText(*update.slug, 50) || !projectRESTSlugPattern.MatchString(*update.slug) {
			return projectAPIUpdate{}, false
		}
	}
	if raw, supplied := fields["platform"]; supplied {
		update.platformSupplied = true
		if json.Unmarshal(raw, &update.platform) != nil ||
			(update.platform != nil && !validGlitchTipAPIText(*update.platform, 64)) {
			return projectAPIUpdate{}, false
		}
	}
	raw, supplied := fields["eventThrottleRate"]
	if !supplied {
		raw, supplied = fields["event_throttle_rate"]
	}
	if supplied {
		var number json.Number
		if json.Unmarshal(raw, &number) != nil {
			return projectAPIUpdate{}, false
		}
		rate, valid := glitchTipAPINonnegativeInt16(number)
		if !valid || rate > 100 {
			return projectAPIUpdate{}, false
		}
		update.rate = &rate
	}
	return update, true
}

func projectSlugFromName(name string) string {
	slug := slugFromName(name, 50)
	if slug == "new" {
		return "new-1"
	}
	return slug
}

func slugFromName(name string, limit int) string {
	var value strings.Builder
	separator := false
	for _, char := range norm.NFKD.String(strings.ToLower(name)) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '_':
			if separator && value.Len() > 0 {
				value.WriteByte('-')
			}
			value.WriteByte(byte(char))
			separator = false
		case char == '-', char == ' ', char >= '\t' && char <= '\r':
			separator = true
		}
	}
	slug := strings.Trim(value.String(), "-_")
	return strings.TrimRight(slug[:min(len(slug), limit)], "-_")
}
