package portal

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const tcpPortMonitorType = "TCP Port"

const organizationMonitorCreatePath = "/api/0/organizations/{organization}/monitors/{$}"

const organizationProjectWriteOnlyScope = 1 << 1
const organizationProjectWriteScopeNames = "['project:write']"

var organizationProjectWriteScopesByRole = [...]int64{0, organizationProjectWriteOnlyScope, organizationProjectWriteOnlyScope, organizationProjectWriteOnlyScope}

var monitorCreateSQL = organizationScopedViewerSQL + `,
selected_fields AS (
	SELECT o.id AS organization_id, p.id AS project_id, e.id AS environment_id
	FROM organization_scope o
	LEFT JOIN projects_project p ON p.id = $9::bigint AND p.organization_id = o.id AND NOT p.is_deleted
	LEFT JOIN environments_environment e ON e.id = $10::bigint AND e.organization_id = o.id
	WHERE o.viewer_allowed AND $7::boolean
),
created AS (
	INSERT INTO uptime_monitor (
		organization_id, project_id, environment_id, created, interval, timeout, expected_status,
		confirmation_threshold, monitor_type, endpoint_id, name, url, expected_body, cached_consecutive_down
	)
	SELECT organization_id, project_id, environment_id, statement_timestamp(), $11, $12, $13,
		$14, $18::text, CASE WHEN $18 = 'Heartbeat' THEN gen_random_uuid() END, $15, $16, $17, 0
	FROM selected_fields
	RETURNING *
),
created_detail AS (
	SELECT m.*, o.slug AS organization_slug, p.name AS project_name
	FROM created m
	JOIN organization_scope o ON o.id = m.organization_id
	LEFT JOIN projects_project p ON p.id = m.project_id AND p.organization_id = m.organization_id
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT ` + monitorDocumentSQL + ` FROM created_detail m),
	(SELECT organization_slug FROM created_detail),
	(SELECT endpoint_id::text FROM created_detail)
`

const monitorCreateAccessSQL = organizationScopedViewerSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	$7::boolean AND EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed)
`

func (p *portal) organizationMonitorCreateAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Monitor creation requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}

	input, issues := readMonitorCreateInput(readGlitchTipAPIFields(w, r, 64<<10))
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	arguments := []any{session.accountID, session.passwordVersion[:], token, organizationProjectWriteOnlyScope,
		orgID, orgSlug, len(issues) == 0, organizationProjectWriteScopesByRole[:]}
	var created scopedOrganizationResult
	if (monitorUsesHTTP(input.monitorType) || input.monitorType == tcpPortMonitorType) && len(issues) == 0 {
		// Resolve the requested hostname only after authenticating the caller
		// and checking organization access. The write repeats that check.
		err := p.db.QueryRow(r.Context(), monitorCreateAccessSQL, arguments...).
			Scan(&created.authenticated, &created.scoped, &created.viewerRole, &created.roleAllowed)
		if err != nil {
			writeMonitorDatabaseError(w, r, err)
			return
		}
		if writeMonitorWriteRejection(w, created, nil) {
			return
		}
		if err := p.validateUptimeMonitorTarget(r.Context(), input.monitorType, input.url); err != nil {
			writeMonitorWriteRejection(w, created, []glitchTipValidationIssue{monitorCreateValueError(err.Error())})
			return
		}
	}

	var document map[string]json.RawMessage
	var canonicalSlug, endpointID *string
	arguments = append(arguments, input.projectID, input.environmentID, input.interval, input.timeout, input.expectedStatus,
		input.confirmationThreshold, input.name, input.url, input.expectedBody, input.monitorType)
	err := p.db.QueryRow(r.Context(), monitorCreateSQL, arguments...).
		Scan(&created.authenticated, &created.scoped, &created.viewerRole, &created.roleAllowed, &document,
			&canonicalSlug, &endpointID)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if writeMonitorWriteRejection(w, created, issues) {
		return
	}
	if document == nil || canonicalSlug == nil || (input.monitorType == "Heartbeat" && endpointID == nil) {
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	p.writeMonitorDocument(w, http.StatusCreated, document, json.RawMessage("[]"), *canonicalSlug, endpointID)
}

func writeMonitorWriteRejection(w http.ResponseWriter, access scopedOrganizationResult, issues []glitchTipValidationIssue) bool {
	switch {
	case !access.authenticated:
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case len(issues) != 0:
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string][]glitchTipValidationIssue{"detail": issues})
	case !access.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			organizationProjectWriteScopeNames+"; your token grants none of them.")
	case access.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !access.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(access.viewerRole,
			organizationProjectWriteScopesByRole[:], organizationProjectWriteOnlyScope, organizationProjectWriteScopeNames))
	default:
		return false
	}
	return true
}

func monitorCreateValueError(message string) glitchTipValidationIssue {
	return glitchTipValidationIssue{
		Type: "value_error", Location: []string{"body", "payload"}, Message: message,
	}
}

type monitorCreateInput struct {
	monitorType                       string
	projectID, environmentID          *int64
	interval, timeout, expectedStatus *int64
	confirmationThreshold             *int64
	name, url, expectedBody           string
}

type monitorInputField struct {
	name, alias        string
	required, nullable bool
}

func (field monitorInputField) read(fields map[string]json.RawMessage) (json.RawMessage, string) {
	if value, ok := fields[field.name]; ok {
		return value, field.name
	}
	if value, ok := fields[field.alias]; ok && field.alias != "" {
		return value, field.alias
	}
	return nil, field.name
}

func readMonitorCreateInput(fields map[string]json.RawMessage) (monitorCreateInput, []glitchTipValidationIssue) {
	defaultThreshold := int64(1)
	input := monitorCreateInput{confirmationThreshold: &defaultThreshold}
	var issues []glitchTipValidationIssue
	add := func(location, kind, message string, context map[string]any) {
		issues = append(issues, glitchTipValidationIssue{
			Location: []string{"body", "payload", location}, Type: kind, Message: message, Context: context,
		})
	}
	for _, text := range []struct {
		field monitorInputField
		value *string
		limit int
	}{
		{monitorInputField{name: "name", required: true}, &input.name, 200},
		{monitorInputField{name: "url", nullable: true}, &input.url, 2000},
		{monitorInputField{name: "expectedBody", alias: "expected_body", required: true}, &input.expectedBody, 2000},
	} {
		raw, location := text.field.read(fields)
		switch {
		case raw == nil:
			if text.field.required {
				add(location, "missing", "Field required", nil)
			}
		case string(raw) == "null" && text.field.nullable:
		case string(raw) == "null" || json.Unmarshal(raw, text.value) != nil:
			add(location, "string_type", "Input should be a valid string", nil)
		case strings.IndexByte(*text.value, 0) >= 0:
			add(location, "value_error", "Input contains a null character", nil)
		case utf8.RuneCountInString(*text.value) > text.limit:
			add(location, "string_too_long", "String should have at most "+strconv.Itoa(text.limit)+" characters",
				map[string]any{"max_length": text.limit})
		}
	}

	kind, location := (monitorInputField{name: "monitorType", alias: "monitor_type"}).read(fields)
	switch {
	case kind == nil:
		input.monitorType = "Ping"
	case json.Unmarshal(kind, &input.monitorType) != nil ||
		(input.monitorType != "Heartbeat" && input.monitorType != tcpPortMonitorType && !monitorUsesHTTP(input.monitorType)):
		add(location, "value_error", "Only Heartbeat, Ping, HTTP GET, HTTP POST and TCP Port monitors are supported", nil)
	}
	project, location := (monitorInputField{name: "project"}).read(fields)
	if project != nil && string(project) != "null" {
		var value string
		if json.Unmarshal(project, &value) != nil {
			add(location, "string_type", "Input should be a valid string", nil)
		} else if value != "" {
			id, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				add(location, "int_parsing", "Input should be a valid project ID", nil)
			} else {
				input.projectID = &id
			}
		}
	}

	for _, number := range []struct {
		field   monitorInputField
		value   **int64
		minimum int64
		maximum int64
	}{
		{monitorInputField{name: "interval", required: true}, &input.interval, 1, 86400},
		{monitorInputField{name: "timeout", required: true, nullable: true}, &input.timeout, 1, 60},
		{monitorInputField{name: "expectedStatus", alias: "expected_status", required: true, nullable: true}, &input.expectedStatus, 0, 32767},
		{monitorInputField{name: "confirmationThreshold", alias: "confirmation_threshold"}, &input.confirmationThreshold, 1, 100},
		{monitorInputField{name: "environmentID", alias: "environment_id", nullable: true}, &input.environmentID, 0, 0},
	} {
		raw, location := number.field.read(fields)
		if raw == nil {
			if number.field.required {
				add(location, "missing", "Field required", nil)
			}
			continue
		}
		if string(raw) == "null" && number.field.nullable {
			continue
		}
		value, ok := monitorInteger(raw)
		switch {
		case !ok:
			add(location, "int_parsing", "Input should be a valid integer", nil)
		case number.maximum != 0 && value < number.minimum:
			add(location, "greater_than_equal", "Input should be greater than or equal to "+strconv.FormatInt(number.minimum, 10),
				map[string]any{"ge": number.minimum})
		case number.maximum != 0 && value > number.maximum:
			add(location, "less_than_equal", "Input should be less than or equal to "+strconv.FormatInt(number.maximum, 10),
				map[string]any{"le": number.maximum})
		default:
			*number.value = &value
		}
	}
	if len(issues) == 0 && input.monitorType == tcpPortMonitorType {
		target, err := normalizeTCPPortTarget(input.url)
		if err != nil {
			issues = append(issues, monitorCreateValueError("Invalid Port URL, expected hostname and port"))
		} else {
			input.url = target
		}
	}
	if len(issues) == 0 && monitorUsesHTTP(input.monitorType) && input.url == "" {
		issues = append(issues, monitorCreateValueError("URL is required for "+input.monitorType))
	}
	if len(issues) == 0 && monitorChecksHTTPResponse(input.monitorType) {
		if input.expectedStatus == nil {
			issues = append(issues, monitorCreateValueError("Expected status is required for "+input.monitorType))
		} else if *input.expectedStatus < 100 || *input.expectedStatus > 599 {
			issues = append(issues, monitorCreateValueError("Expected status must be a valid HTTP response status"))
		}
	}
	return input, issues
}

func monitorUsesHTTP(kind string) bool {
	return kind == "Ping" || monitorChecksHTTPResponse(kind)
}

func monitorChecksHTTPResponse(kind string) bool {
	return kind == "GET" || kind == "POST"
}

func monitorInteger(raw json.RawMessage) (int64, bool) {
	value, err := strconv.ParseInt(string(raw), 10, 64)
	if err == nil {
		return value, true
	}
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			value, err = strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		}
	}
	return value, err == nil
}
