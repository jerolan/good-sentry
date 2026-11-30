package portal

import (
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"
)

const glitchTipDeploymentAPIJSON = `jsonb_build_object(
	'id', d.id, 'environment', d.environment, 'url', d.url,
	'dateCreated', d.created, 'dateStarted', d.date_started, 'dateFinished', d.date_finished
)`

const glitchTipDeploymentAPIRead = glitchTipReleaseChildTarget + `
, result AS (
	SELECT COALESCE(jsonb_agg(` + glitchTipDeploymentAPIJSON + ` ORDER BY d.id)
		FILTER (WHERE d.id IS NOT NULL), '[]'::jsonb) AS document
	FROM visible_release r LEFT JOIN releases_deploy d ON d.release_id = r.id
	GROUP BY r.id
)
` + glitchTipReleaseChildResult

const glitchTipDeploymentAPIWrite = glitchTipReleaseChildTarget + `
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
` + glitchTipReleaseChildResult

func (s *glitchTipV7Store) releaseDeploymentAPI(w http.ResponseWriter, r *http.Request) {
	s.releaseChildAPI(w, r, glitchTipDeploymentAPIRead, glitchTipDeploymentAPIWrite, http.StatusCreated,
		"Expected an environment, optional URL, and optional deployment dates.", func() ([]any, bool) {
			deploy, valid := readReleaseDeploymentAPI(w, r)
			return []any{deploy.Environment, deploy.URL, deploy.StartedAt, deploy.FinishedAt}, valid
		})
}

func readReleaseDeploymentAPI(w http.ResponseWriter, r *http.Request) (releaseDeployment, bool) {
	fields := readGlitchTipAPIFields(w, r, 8192)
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
