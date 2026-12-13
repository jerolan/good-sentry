package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const projectAlertTestPath = "/api/0/projects/{organization}/{project}/alerts/{alert}/test/{$}"

const projectAlertTestSQL = organizationScopedViewerSQL + `,
selected_rule AS (
	SELECT a.id, p.id AS project_id, p.name, o.slug AS organization_slug, o.id AS organization_id
	FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE $7::boolean AND o.viewer_allowed AND p.slug = $9 AND a.id = $10 AND NOT p.is_deleted
),
destinations AS (
	SELECT ar.id, ar.recipient_type AS kind, ar.url, ar.tags_to_add
	FROM alerts_alertrecipient ar JOIN selected_rule r ON r.id = ar.alert_id
	WHERE $11::bigint IS NULL OR ar.id = $11
),
visible_issue AS (
	SELECT i.id, i.title, i.culprit, observed.level,
		r.organization_slug, r.organization_id,
		$12::text[] || ARRAY(SELECT unnest(tags_to_add::text[]) FROM destinations WHERE kind = 'webhook') AS tag_keys
	FROM issue_events_issue i
	JOIN selected_rule r ON r.project_id = i.project_id
	JOIN issue_events_issueindex observed ON observed.issue_id = i.id AND observed.organization_id = r.organization_id
	WHERE NOT i.is_deleted AND EXISTS (SELECT 1 FROM destinations WHERE kind = 'webhook')
	ORDER BY i.id DESC LIMIT 1
),
` + projectAlertIssueTagValuesSQL + `
SELECT ` + projectAlertWriteAccessFieldsSQL + `,
	(SELECT name FROM selected_rule),
	(
		SELECT jsonb_build_object('id', id, 'title', title, 'culprit', culprit, 'level', level,
			'organization', organization_slug, 'tags', COALESCE((SELECT labels FROM issue_tags), '{}'::jsonb))
		FROM visible_issue
	),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('kind', kind, 'url', url, 'tags', tags_to_add) ORDER BY id)
		FROM destinations
	), '[]'::jsonb)
`

// On the latest day for each key, choose the most recently introduced
// value on this issue. Repeating a value does not promote it.
// Only look up events for ambiguous keys. Aggregates can outlive the events.
const projectAlertIssueTagValuesSQL = `
	tag_candidates AS (
		SELECT k.key, v.value, t.date, i.id, i.organization_id,
			max(t.date) OVER (PARTITION BY k.key) AS last_day,
			count(*) OVER (PARTITION BY k.key, t.date) AS choices
		FROM visible_issue i
		JOIN issue_events_issuetag t ON t.issue_id = i.id AND t.organization_id = i.organization_id
		JOIN issue_events_tagkey k ON k.id = t.tag_key_id
		JOIN issue_events_tagvalue v ON v.id = t.tag_value_id
		WHERE k.key = ANY(i.tag_keys)
	), ambiguous_keys AS (
		SELECT DISTINCT id, organization_id, date, key
		FROM tag_candidates WHERE date = last_day AND choices > 1
	), first_occurrences AS (
		SELECT a.key, e.tags->>a.key AS value, min(e.id::text COLLATE "C") AS first_id
		FROM ambiguous_keys a
		JOIN issue_events_issueevent e ON e.issue_id = a.id AND e.organization_id = a.organization_id
			AND e.timestamp >= a.date AND e.timestamp < a.date + interval '24 hours'
		GROUP BY a.key, e.tags->>a.key
	), selected_tags AS (
		SELECT DISTINCT ON (c.key) c.key, c.value
		FROM tag_candidates c
		LEFT JOIN first_occurrences f ON f.key = c.key AND f.value = c.value
		WHERE c.date = c.last_day
		ORDER BY c.key, f.first_id DESC NULLS LAST, c.value
	), issue_tags AS (
		SELECT jsonb_object_agg(key, value) AS labels FROM selected_tags
	)
`

type projectAlertTestDestination struct {
	Kind string   `json:"kind"`
	URL  string   `json:"url"`
	Tags []string `json:"tags"`
}

type projectAlertTestResult struct {
	RecipientType string  `json:"recipientType"`
	Status        string  `json:"status"`
	Message       *string `json:"message"`
}

type projectAlertTestMessage struct {
	Text        string                       `json:"text"`
	Attachments []projectAlertTestAttachment `json:"attachments"`
}

type projectAlertTestAttachment struct {
	Title     string                  `json:"title"`
	TitleLink string                  `json:"title_link"`
	Text      *string                 `json:"text,omitempty"`
	Color     string                  `json:"color,omitempty"`
	Fields    []projectAlertTestField `json:"fields,omitempty"`
	Markdown  []string                `json:"mrkdown_in,omitempty"`
}

type projectAlertTestField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

type projectAlertTestIssue struct {
	ID           int64             `json:"id"`
	Title        string            `json:"title"`
	Culprit      *string           `json:"culprit"`
	Level        int16             `json:"level"`
	Organization string            `json:"organization"`
	Tags         map[string]string `json:"tags"`
}

var projectAlertStandardTags = []string{"environment", "server_name", "release"}

func newProjectAlertWebhookClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext:            dialPublicHTTPDestination,
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (p *portal) testProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Alert tests require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	alertID, err := strconv.ParseInt(r.PathValue("alert"), 10, 64)
	if err != nil || alertID <= 0 {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	var recipientID *int64
	if query := r.URL.Query(); query.Has("recipient_id") {
		id, err := strconv.ParseInt(query.Get("recipient_id"), 10, 64)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric recipient ID.")
			return
		}
		recipientID = &id
	}

	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	var access scopedOrganizationResult
	var projectName *string
	var issue *projectAlertTestIssue
	var recipients []projectAlertTestDestination
	err = p.db.QueryRow(r.Context(), projectAlertTestSQL, session.accountID, session.passwordVersion[:],
		token, projectWriteScopes, orgID, slug, true, projectAlertWriteScopesByRole[:], r.PathValue("project"), alertID, recipientID, projectAlertStandardTags).
		Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &projectName, &issue, &recipients)
	if err != nil {
		readError(w, r, "read project alert test destination", err)
		return
	}
	if writeScopedProjectAlertRejection(w, access, true, projectName != nil) {
		return
	}

	// Reject unsupported lists before sending to any of their destinations.
	for _, destination := range recipients {
		if destination.Kind != "email" && destination.Kind != "webhook" {
			writeAPIError(w, http.StatusUnprocessableEntity, "A test is available for a generic webhook.")
			return
		}
	}

	// Reserve time for writing the response if several receivers are slow.
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	results := make([]projectAlertTestResult, 0, len(recipients))
	for _, destination := range recipients {
		if destination.Kind == "email" {
			results = append(results, projectAlertTestResult{RecipientType: "email", Status: "skipped"})
			continue
		}
		message := projectAlertWebhookMessage(p.publicURL, *projectName, destination.Tags, issue)
		results = append(results, p.sendProjectAlertTest(ctx, destination.URL, message))
	}
	_ = json.NewEncoder(w).Encode(results)
}

func projectAlertWebhookMessage(publicURL url.URL, projectName string, requestedTags []string, issue *projectAlertTestIssue) projectAlertTestMessage {
	if issue == nil {
		const title = "GoodSentry Test Notification"
		body := "Test notification for project " + projectName + ". Your alert recipient is configured correctly."
		return projectAlertTestMessage{Text: title, Attachments: []projectAlertTestAttachment{{
			Title: title,
			Text:  &body,
		}}}
	}

	fields := []projectAlertTestField{{Title: "Project", Value: projectName, Short: true}}
	seen := make(map[string]bool)
	for _, key := range slices.Concat(projectAlertStandardTags, requestedTags) {
		if seen[key] || issue.Tags[key] == "" {
			continue
		}
		seen[key] = true
		field := projectAlertTestField{Value: issue.Tags[key]}
		switch key {
		case "environment":
			field.Title, field.Short = "Environment", true
		case "server_name":
			field.Title, field.Short = "Server Name", true
		case "release":
			field.Title = "Release"
		default:
			first, size := utf8.DecodeRuneInString(key)
			field.Title = string(unicode.ToTitle(first)) + strings.ToLower(key[size:])
		}
		fields = append(fields, field)
	}

	link := publicURL.JoinPath(url.PathEscape(issue.Organization), "issues", strconv.FormatInt(issue.ID, 10))
	attachment := projectAlertTestAttachment{
		Title: issue.Title, TitleLink: link.String(), Text: issue.Culprit, Fields: fields, Markdown: []string{"text"},
	}
	switch issue.Level {
	case 2:
		attachment.Color = "#4b60b4"
	case 3:
		attachment.Color = "#e9b949"
	case 4, 5:
		attachment.Color = "#e52b50"
	}
	return projectAlertTestMessage{Text: "GoodSentry Alert", Attachments: []projectAlertTestAttachment{attachment}}
}

func (p *portal) sendProjectAlertTest(ctx context.Context, target string, message projectAlertTestMessage) projectAlertTestResult {
	// The public test reports submission once the recipient responds.
	if sendProjectAlertWebhook(ctx, p.alertWebhookClient, target, message) {
		return projectAlertTestResult{RecipientType: "webhook", Status: "sent"}
	}
	failed := "The webhook test request could not be sent."
	return projectAlertTestResult{RecipientType: "webhook", Status: "error", Message: &failed}
}

func sendProjectAlertWebhook(ctx context.Context, client *http.Client, target string, message projectAlertTestMessage) bool {
	destination := normalizeProjectAlertWebhookURL(target)
	if destination == nil {
		return false
	}
	payload, _ := json.Marshal(message)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, destination.String(), bytes.NewReader(payload))
	if err != nil {
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	reply, err := client.Do(request)
	if err != nil {
		return false
	}
	_ = reply.Body.Close()
	return true
}
