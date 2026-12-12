package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

const projectAlertWriteScopeNames = "['project:admin', 'project:write']"

var projectAlertWriteScopesByRole = [...]int64{0, glitchTipProjectWriteScopes, glitchTipProjectWriteScopes, glitchTipProjectWriteScopes}

const projectAlertCreateSQL = organizationScopedViewerSQL + `,
selected_project AS (
	SELECT p.id FROM projects_project p
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE o.viewer_allowed AND p.slug = $9 AND NOT p.is_deleted
		AND ($17::bigint = 0 OR p.id = $17)
),
created_rule AS (
	INSERT INTO alerts_projectalert (project_id, created, name, timespan_minutes, quantity, uptime, environments)
	SELECT id, statement_timestamp(), $10, $11, $12, $13, $14::varchar[]
	FROM selected_project WHERE $7::boolean
	RETURNING *
),
created_recipient AS (
	INSERT INTO alerts_alertrecipient (alert_id, recipient_type, url, config, tags_to_add)
	SELECT id, 'email', '', '{}'::jsonb, $16::varchar[]
	FROM created_rule WHERE $15::boolean
	RETURNING *
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT jsonb_build_object(
		` + projectAlertRuleFieldsSQL + `,
		'alertRecipients', COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				` + projectAlertRecipientFieldsSQL + `
			)) FROM created_recipient recipient
		), '[]'::jsonb)
	) FROM created_rule a)
`

type projectAlertInput struct {
	name               string
	timespan, quantity *int16
	uptime             bool
	environments       []string
	email              projectAlertEmailInput
}

func (p *portal) createProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Alert rule creation requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	input, valid := readProjectAlertInput(readGlitchTipAPIFields(w, r, 64<<10))
	result, err := p.queryProjectAlertCreate(r.Context(), session, token, r.PathValue("organization"),
		r.PathValue("project"), 0, input, valid)
	switch {
	case err != nil:
		readError(w, r, "create project alert", err)
	case !result.authenticated:
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a valid alert rule with a standard email recipient or no recipients.")
	case !result.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			projectAlertWriteScopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole,
			projectAlertWriteScopesByRole[:], glitchTipProjectWriteScopes, projectAlertWriteScopeNames))
	case len(result.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(result.document)
	}
}

func (p *portal) queryProjectAlertCreate(ctx context.Context, session browserSession, token, organization,
	projectSlug string, projectID int64, input projectAlertInput, valid bool,
) (scopedOrganizationResult, error) {
	orgID, slug := glitchTipAPIOrganization(organization)
	var result scopedOrganizationResult
	err := p.db.QueryRow(ctx, projectAlertCreateSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipProjectWriteScopes, orgID, slug, valid, projectAlertWriteScopesByRole[:],
		projectSlug, input.name, input.timespan, input.quantity, input.uptime,
		input.environments, input.email.enabled, input.email.tags, projectID,
	).Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.document)
	return result, err
}

func readProjectAlertInput(fields map[string]json.RawMessage) (projectAlertInput, bool) {
	input := projectAlertInput{environments: []string{}}
	if fields == nil {
		return input, false
	}
	if raw := fields["name"]; raw != nil {
		if string(raw) == "null" || json.Unmarshal(raw, &input.name) != nil || !validGlitchTipAPIText(input.name, 255) {
			return input, false
		}
	}
	var valid bool
	input.timespan, valid = parseProjectAlertThreshold(projectAlertField(fields, "timespanMinutes", "timespan_minutes"))
	if !valid {
		return input, false
	}
	input.quantity, valid = parseProjectAlertThreshold(fields["quantity"])
	if !valid {
		return input, false
	}
	if raw := fields["uptime"]; raw != nil {
		text := string(raw)
		if raw[0] == '"' {
			_ = json.Unmarshal(raw, &text)
		}
		input.uptime, valid = parseGlitchTipBoolean(text)
		if !valid {
			return input, false
		}
	}
	if raw := fields["environments"]; raw != nil {
		input.environments, valid = readProjectAlertEnvironments(raw)
		if !valid {
			return input, false
		}
	}
	if raw := projectAlertField(fields, "alertRecipients", "alert_recipients"); raw != nil {
		input.email, valid = readProjectAlertEmail(raw)
		if !valid {
			return input, false
		}
	}
	return input, true
}

func projectAlertField(fields map[string]json.RawMessage, camel, snake string) json.RawMessage {
	if raw := fields[camel]; raw != nil {
		return raw
	}
	return fields[snake]
}

func parseProjectAlertThreshold(raw json.RawMessage) (*int16, bool) {
	if raw == nil || string(raw) == "null" {
		return nil, true
	}
	var number json.Number
	if json.Unmarshal(raw, &number) != nil {
		return nil, false
	}
	value, valid := glitchTipAPINonnegativeInt16(number)
	return &value, valid
}

func readProjectAlertEnvironments(raw json.RawMessage) ([]string, bool) {
	var values []*string
	if json.Unmarshal(raw, &values) != nil || values == nil || len(values) > 100 {
		return nil, false
	}
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if value == nil || strings.ContainsRune(*value, 0) {
			return nil, false
		}
		text := []rune(strings.TrimSpace(*value))
		name := string(text[:min(len(text), 255)])
		if name != "" && !slices.Contains(cleaned, name) {
			cleaned = append(cleaned, name)
		}
	}
	return cleaned, true
}

type projectAlertEmailInput struct {
	enabled      bool
	tags         []string
	tagsProvided bool
}

func readProjectAlertEmail(raw json.RawMessage) (projectAlertEmailInput, bool) {
	var recipients []map[string]json.RawMessage
	if json.Unmarshal(raw, &recipients) != nil || recipients == nil || len(recipients) > 1 {
		return projectAlertEmailInput{}, false
	}
	if len(recipients) == 0 {
		return projectAlertEmailInput{}, true
	}
	email := recipients[0]
	var kind, url string
	if json.Unmarshal(projectAlertField(email, "recipientType", "recipient_type"), &kind) != nil || kind != "email" {
		return projectAlertEmailInput{}, false
	}
	if value := email["url"]; value != nil && (string(value) == "null" || json.Unmarshal(value, &url) != nil || url != "") {
		return projectAlertEmailInput{}, false
	}
	input := projectAlertEmailInput{enabled: true, tags: []string{}}
	if value := projectAlertField(email, "tagsToAdd", "tags_to_add"); value != nil {
		input.tagsProvided = true
		var list []*string
		if json.Unmarshal(value, &list) != nil {
			return projectAlertEmailInput{}, false
		}
		if list == nil {
			input.tags = nil
			return input, true
		}
		for _, tag := range list {
			if tag == nil || !validGlitchTipAPIText(*tag, 255) {
				return projectAlertEmailInput{}, false
			}
			input.tags = append(input.tags, *tag)
		}
	}
	return input, true
}
