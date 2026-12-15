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
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if r.Method == http.MethodPut && session.accountID > 0 && !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Project changes require HTTPS")
		return
	}
	if token == "" && session.accountID <= 0 {
		if r.Method == http.MethodPut {
			writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
			return
		}
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if !projectRESTSlugPattern.MatchString(projectSlug) {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	query := projectDetailSQL
	scope := projectReadScopes
	if r.Method == http.MethodPut {
		query = projectUpdateSQL
		scope = projectWriteScopes
	}
	params := []any{session.accountID, session.passwordVersion[:], token, scope, orgID, orgSlug, projectSlug,
		[]int64{projectReadScope, projectReadScopes, projectReadScopes, projectReadScopes}}
	valid := true
	if r.Method == http.MethodPut {
		var update projectAPIUpdate
		update, valid = readProjectAPIUpdate(readAPIFields(w, r, p.ingestLimits.requestBytes))
		params = append(params, update.name, update.slug, update.platformSupplied, update.platform, update.rate, valid)
	}
	var authenticated, scoped, member, permitted bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), query, params...).Scan(&authenticated, &scoped, &member, &permitted, &document)
	if err != nil {
		var constraint *pgconn.PgError
		if errors.As(err, &constraint) && constraint.Code == "23505" {
			writeAPIError(w, http.StatusConflict, "The project slug already exists.")
			return
		}
		slog.ErrorContext(r.Context(), "project API database operation failed")
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Expected a project name and valid project metadata.")
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case len(document) == 0:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_, _ = w.Write(document)
	}
}

const projectMetadataAccessSQL = organizationScopedViewerSQL + `,
reachable_project AS (
	SELECT p.id
	FROM projects_project p JOIN organization_scope o ON o.id = p.organization_id
	WHERE o.viewer_allowed AND NOT p.is_deleted AND p.slug = $7
)`

const projectDetailSQL = projectMetadataAccessSQL + `,
project_result AS (
	SELECT p.* FROM reachable_project scope JOIN projects_project p ON p.id = scope.id
)
` + projectResultSQL

const projectUpdateSQL = projectMetadataAccessSQL + `,
project_result AS (
	UPDATE projects_project AS p
	SET name = $9,
		slug = COALESCE($10::text, p.slug),
		platform = CASE WHEN $11::boolean THEN $12::text ELSE p.platform END,
		event_throttle_rate = COALESCE($13::smallint, p.event_throttle_rate)
	FROM reachable_project scope
	WHERE p.id = scope.id AND $14::boolean
	RETURNING p.*
)
` + projectResultSQL

const projectFieldsSQL = `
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

const projectIsMemberSQL = `EXISTS (
				SELECT 1 FROM teams_team_projects tp
				JOIN teams_team_members tm ON tm.team_id = tp.team_id
				JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
				WHERE tp.project_id = p.id AND m.organization_id = p.organization_id AND m.user_id = c.user_id
			)`

const organizationFieldsSQL = `
				'id', o.id::text,
				'name', o.name,
				'slug', o.slug,
				'isAcceptingEvents', o.is_accepting_events,
				'eventThrottleRate', o.event_throttle_rate,
				'avatar', '{"avatarType":"","avatarUuid":null}'::jsonb,
				'status', '{"id":"active","name":"active"}'::jsonb,
				'isEarlyAdopter', false,
				'require2fa', false`

const projectOrganizationSQL = `jsonb_build_object(` + organizationFieldsSQL + `,
				'dateCreated', to_char(o.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')
)`

const projectResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_scope),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(
		SELECT jsonb_build_object(
` + projectFieldsSQL + `,
			'isMember', ` + projectIsMemberSQL + `,
			'organization', ` + projectOrganizationSQL + `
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
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validAPIText(*name, 64) {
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
		if !validAPIText(*update.slug, 50) || !projectRESTSlugPattern.MatchString(*update.slug) {
			return projectAPIUpdate{}, false
		}
	}
	if raw, supplied := fields["platform"]; supplied {
		update.platformSupplied = true
		if json.Unmarshal(raw, &update.platform) != nil ||
			(update.platform != nil && !validAPIText(*update.platform, 64)) {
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
		rate, valid := aPINonnegativeInt16(number)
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
