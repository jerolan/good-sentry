package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Deployment routes accept project:write, project:admin, and project:releases.
const glitchTipDeploymentScope = (1 << 1) | (1 << 2) | glitchTipReleaseScope

const glitchTipDeploymentAPIRelease = glitchTipReleaseAPICredential + `
, membership AS (
	SELECT o.id, (c.scopes & CASE WHEN m.role = 0 THEN $6::bigint ELSE $2::bigint END) <> 0 AS permitted
	FROM organizations_ext_organization o
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN credential c ON c.user_id = m.user_id
	WHERE NOT o.is_deleted AND m.role IN (0, 1, 2, 3)
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
), visible_release AS (
	SELECT r.id FROM releases_release r JOIN membership m ON r.organization_id = m.id
	WHERE m.permitted AND r.version = $5
)
`

const glitchTipDeploymentAPIJSON = `jsonb_build_object(
	'id', d.id, 'environment', d.environment, 'url', d.url,
	'dateCreated', d.created, 'dateStarted', d.date_started, 'dateFinished', d.date_finished
)`

const glitchTipDeploymentAPIResult = `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership WHERE NOT permitted),
	(SELECT document FROM result)
`

const glitchTipDeploymentAPIRead = glitchTipDeploymentAPIRelease + `
, result AS (
	SELECT COALESCE(jsonb_agg(` + glitchTipDeploymentAPIJSON + ` ORDER BY d.id)
		FILTER (WHERE d.id IS NOT NULL), '[]'::jsonb) AS document
	FROM visible_release r LEFT JOIN releases_deploy d ON d.release_id = r.id
	GROUP BY r.id
)
` + glitchTipDeploymentAPIResult

const glitchTipDeploymentAPIWrite = glitchTipDeploymentAPIRelease + `
, inserted AS (
	INSERT INTO releases_deploy (release_id, environment, url, date_started, date_finished, created)
	SELECT r.id, $7, $8, $9, $10, CURRENT_TIMESTAMP FROM visible_release r WHERE $11::boolean
	RETURNING *
), counted AS (
	UPDATE releases_release r SET deploy_count = r.deploy_count + 1
	FROM inserted d WHERE d.release_id = r.id
	RETURNING r.id
), result AS (
	SELECT ` + glitchTipDeploymentAPIJSON + ` AS document
	FROM inserted d JOIN counted r ON d.release_id = r.id
)
` + glitchTipDeploymentAPIResult

func (s *glitchTipV7Store) releaseDeploymentAPI(w http.ResponseWriter, r *http.Request) {
	setReleaseAPIHeaders(w)
	token := releaseAPIToken(r)
	if token == "" {
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := releaseAPIOrganization(r.PathValue("organization"))
	version := r.PathValue("version")
	if !validReleaseMetadata(version) || strings.ContainsRune(version, '/') {
		orgID, slug, version = 0, "", ""
	}
	query := glitchTipDeploymentAPIRead
	params := []any{token, glitchTipDeploymentScope, orgID, slug, version, glitchTipReleaseScope}
	valid := true
	status := http.StatusOK
	if r.Method == http.MethodPost {
		var deploy releaseDeployment
		deploy, valid = readReleaseDeploymentAPI(w, r)
		query, status = glitchTipDeploymentAPIWrite, http.StatusCreated
		params = append(params, deploy.Environment, deploy.URL, deploy.StartedAt, deploy.FinishedAt, valid)
	}
	var authenticated, hasScope, roleDenied bool
	var document json.RawMessage
	err := s.db.QueryRow(r.Context(), query, params...).Scan(&authenticated, &hasScope, &roleDenied, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "release deployment API database operation failed")
		writeReleaseAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeReleaseAPIError(w, http.StatusUnprocessableEntity, "Expected an environment, optional URL, and optional deployment dates.")
	case !hasScope || roleDenied:
		writeReleaseAPIError(w, http.StatusForbidden, "The token or organization role lacks permission for release deployments.")
	case len(document) == 0:
		writeReleaseAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(status)
		_, _ = w.Write(document)
	}
}

func readReleaseDeploymentAPI(w http.ResponseWriter, r *http.Request) (releaseDeployment, bool) {
	fields := readReleaseAPIFields(w, r, 8192)
	var environment *string
	if json.Unmarshal(fields["environment"], &environment) != nil || environment == nil ||
		!validReleaseMetadata(*environment) || utf8.RuneCountInString(*environment) > 64 {
		return releaseDeployment{}, false
	}
	deploy := releaseDeployment{Environment: *environment}
	if raw, supplied := fields["url"]; supplied {
		var link *string
		if json.Unmarshal(raw, &link) != nil || link == nil ||
			!validReleaseMetadata(*link) || utf8.RuneCountInString(*link) > 200 {
			return releaseDeployment{}, false
		}
		deploy.URL = *link
	}
	started, valid := optionalDeploymentAPIDate(fields["dateStarted"])
	if !valid {
		return releaseDeployment{}, false
	}
	finished, valid := optionalDeploymentAPIDate(fields["dateFinished"])
	if !valid {
		return releaseDeployment{}, false
	}
	deploy.StartedAt, deploy.FinishedAt = started, finished
	return deploy, true
}

func optionalDeploymentAPIDate(raw json.RawMessage) (*time.Time, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	value, valid := parseReleaseAPIDate(raw)
	return &value, valid
}
