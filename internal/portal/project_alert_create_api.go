package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/idna"
)

const projectAlertWriteScopeNames = "['project:admin', 'project:write']"

var projectAlertWriteScopesByRole = [...]int64{0, projectWriteScopes, projectWriteScopes, projectWriteScopes}

const projectAlertCreateTargetSQL = organizationScopedViewerSQL + `,
selected_project AS (
	SELECT p.id FROM projects_project p
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE $7::boolean AND o.viewer_allowed AND p.slug = $9 AND NOT p.is_deleted
		AND ($10::bigint = 0 OR p.id = $10)
)
`

const projectAlertWriteAccessFieldsSQL = `EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed)`

const projectAlertCreateAccessSQL = projectAlertCreateTargetSQL + `
SELECT ` + projectAlertWriteAccessFieldsSQL + `, EXISTS (SELECT 1 FROM selected_project)
`

const projectAlertCreateSQL = projectAlertCreateTargetSQL + `,
created_rule AS (
	INSERT INTO alerts_projectalert (project_id, created, name, timespan_minutes, quantity, uptime, environments)
	SELECT id, statement_timestamp(), $11, $12, $13, $14, $15::varchar[]
	FROM selected_project
	RETURNING *
),
created_recipient AS (
	INSERT INTO alerts_alertrecipient (alert_id, recipient_type, url, config, tags_to_add)
	SELECT a.id, r.kind, r.url, '{}'::jsonb, r.tags
	FROM created_rule a
	CROSS JOIN ROWS FROM (jsonb_to_recordset($16::jsonb) AS (kind text, url text, tags varchar[]))
		WITH ORDINALITY AS r
	ORDER BY r.ordinality
	RETURNING *
)
SELECT ` + projectAlertWriteAccessFieldsSQL + `,
	(SELECT jsonb_build_object(
		` + projectAlertRuleFieldsSQL + `,
		'alertRecipients', COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				` + projectAlertRecipientFieldsSQL + `
			) ORDER BY recipient.id) FROM created_recipient recipient
		), '[]'::jsonb)
	) FROM created_rule a)
`

type projectAlertInput struct {
	name               string
	timespan, quantity *int16
	uptime             bool
	environments       []string
	recipients         []projectAlertRecipientInput
}

func (p *portal) createProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Alert rule creation requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	input, valid := readProjectAlertInput(readAPIFields(w, r, 64<<10))
	ctx := r.Context()
	organization, slug := r.PathValue("organization"), r.PathValue("project")
	if valid && input.hasWebhook() {
		// Authorize the project before resolving a request-supplied hostname.
		// The subsequent write repeats the same checks.
		var access scopedOrganizationResult
		var found bool
		args := projectAlertCreateArgs(session, token, organization, slug, 0, true)
		err := p.db.QueryRow(ctx, projectAlertCreateAccessSQL, args...).
			Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &found)
		if err != nil {
			readError(w, r, "check project access for alert creation", err)
			return
		}
		if writeScopedProjectAlertRejection(w, access, true, found) {
			return
		}
		if !input.publicDestinations(ctx) {
			writeAPIError(w, http.StatusUnprocessableEntity, "Expected a public webhook destination.")
			return
		}
	}
	result, err := p.queryProjectAlertCreate(ctx, session, token, organization, slug, 0, input, valid)
	if err != nil {
		readError(w, r, "create project alert", err)
		return
	}
	if !writeScopedProjectAlertRejection(w, result, valid, len(result.document) != 0) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(result.document)
	}
}

func writeScopedProjectAlertRejection(w http.ResponseWriter, result scopedOrganizationResult, valid, found bool) bool {
	switch {
	case !result.authenticated:
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Expected a valid alert rule with distinct standard email or generic webhook recipients.")
	case !result.scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			projectAlertWriteScopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole,
			projectAlertWriteScopesByRole[:], projectWriteScopes, projectAlertWriteScopeNames))
	case !found:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		return false
	}
	return true
}

func projectAlertCreateArgs(session browserSession, token, organization, slug string, projectID int64, valid bool) []any {
	orgID, orgSlug := parseOrganizationSelector(organization)
	return []any{session.accountID, session.passwordVersion[:], token, projectWriteScopes,
		orgID, orgSlug, valid, projectAlertWriteScopesByRole[:], slug, projectID}
}

func (p *portal) queryProjectAlertCreate(ctx context.Context, session browserSession, token, organization,
	projectSlug string, projectID int64, input projectAlertInput, valid bool,
) (scopedOrganizationResult, error) {
	args := projectAlertCreateArgs(session, token, organization, projectSlug, projectID, valid)
	args = append(args, input.name, input.timespan, input.quantity, input.uptime, input.environments, input.recipientRows())
	var result scopedOrganizationResult
	err := p.db.QueryRow(ctx, projectAlertCreateSQL, args...).
		Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.document)
	return result, err
}

func readProjectAlertInput(fields map[string]json.RawMessage) (projectAlertInput, bool) {
	input := projectAlertInput{environments: []string{}}
	if fields == nil {
		return input, false
	}
	if raw := fields["name"]; raw != nil {
		if string(raw) == "null" || json.Unmarshal(raw, &input.name) != nil || !validAPIText(input.name, 255) {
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
		input.uptime, valid = parseBoolean(text)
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
		input.recipients, valid = readProjectAlertRecipients(raw)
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
	value, valid := aPINonnegativeInt16(number)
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

type projectAlertRecipientInput struct {
	kind         string
	destination  *url.URL
	tags         []string
	tagsProvided bool
}

func (r projectAlertRecipientInput) target() string {
	if r.destination == nil {
		return ""
	}
	return r.destination.String()
}

func (input projectAlertInput) publicDestinations(ctx context.Context) bool {
	checked := make(map[string]bool)
	for _, recipient := range input.recipients {
		if recipient.destination == nil {
			continue
		}
		host := recipient.destination.Hostname()
		if !checked[host] && validatePublicTargetHost(ctx, host) != nil {
			return false
		}
		checked[host] = true
	}
	return true
}

func (input projectAlertInput) hasWebhook() bool {
	return slices.ContainsFunc(input.recipients, func(r projectAlertRecipientInput) bool { return r.destination != nil })
}

type projectAlertRecipientRow struct {
	Kind         string   `json:"kind"`
	URL          string   `json:"url"`
	Tags         []string `json:"tags"`
	TagsProvided bool     `json:"tags_provided"`
}

func (input projectAlertInput) recipientRows() []projectAlertRecipientRow {
	rows := make([]projectAlertRecipientRow, 0, len(input.recipients))
	for _, recipient := range input.recipients {
		rows = append(rows, projectAlertRecipientRow{
			Kind: recipient.kind, URL: recipient.target(), Tags: recipient.tags, TagsProvided: recipient.tagsProvided,
		})
	}
	return rows
}

func readProjectAlertRecipients(raw json.RawMessage) ([]projectAlertRecipientInput, bool) {
	var entries []map[string]json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, false
	}
	seen := make(map[string]bool)
	recipients := make([]projectAlertRecipientInput, 0, len(entries))
	for _, entry := range entries {
		recipient, valid := readProjectAlertRecipient(entry)
		if !valid || seen[recipient.target()] {
			return nil, false
		}
		seen[recipient.target()] = true
		recipients = append(recipients, recipient)
	}
	return recipients, true
}

func readProjectAlertRecipient(recipient map[string]json.RawMessage) (projectAlertRecipientInput, bool) {
	input := projectAlertRecipientInput{tags: []string{}}
	if json.Unmarshal(projectAlertField(recipient, "recipientType", "recipient_type"), &input.kind) != nil {
		return projectAlertRecipientInput{}, false
	}
	var target string
	if value := recipient["url"]; value != nil && (string(value) == "null" || json.Unmarshal(value, &target) != nil) {
		return projectAlertRecipientInput{}, false
	}
	switch input.kind {
	case "email":
		if target != "" {
			return projectAlertRecipientInput{}, false
		}
	case "webhook":
		input.destination = normalizeProjectAlertWebhookURL(target)
		if input.destination == nil {
			return projectAlertRecipientInput{}, false
		}
	default:
		return projectAlertRecipientInput{}, false
	}
	if value := projectAlertField(recipient, "tagsToAdd", "tags_to_add"); value != nil {
		input.tagsProvided = true
		var list []*string
		if json.Unmarshal(value, &list) != nil {
			return projectAlertRecipientInput{}, false
		}
		if list == nil {
			input.tags = nil
			return input, true
		}
		for _, tag := range list {
			if tag == nil || !validAPIText(*tag, 255) {
				return projectAlertRecipientInput{}, false
			}
			input.tags = append(input.tags, *tag)
		}
	}
	return input, true
}

func normalizeProjectAlertWebhookURL(raw string) *url.URL {
	destination, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !validHTTPProbeURL(destination) || strings.Contains(raw, "#") {
		return nil
	}
	host := destination.Hostname()
	if strings.Contains(host, ":") {
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Zone() != "" {
			return nil
		}
		host = "[" + ip.String() + "]"
	} else {
		host, err = idna.Lookup.ToASCII(host)
		if err != nil || host == "" {
			return nil
		}
	}
	port := strings.TrimLeft(destination.Port(), "0")
	destination.Host = strings.ToLower(host)
	if port != "" && !(destination.Scheme == "https" && port == "443") &&
		!(destination.Scheme == "http" && port == "80") {
		destination.Host += ":" + port
	}
	if destination.Path == "" {
		destination.Path = "/"
	}
	if !validAPIText(destination.String(), 2000) {
		return nil
	}
	return destination
}
