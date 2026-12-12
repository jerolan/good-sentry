package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

const projectAlertTestPath = "/api/0/projects/{organization}/{project}/alerts/{alert}/test/{$}"

const projectAlertTestSQL = organizationScopedViewerSQL + `,
selected_rule AS (
	SELECT a.id, p.id AS project_id, p.name
	FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE $7::boolean AND o.viewer_allowed AND p.slug = $9 AND a.id = $10 AND NOT p.is_deleted
)
SELECT ` + projectAlertWriteAccessFieldsSQL + `,
	(SELECT name FROM selected_rule),
	EXISTS (
		SELECT 1 FROM issue_events_issue i
		JOIN selected_rule r ON r.project_id = i.project_id
		WHERE NOT i.is_deleted
	),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('kind', ar.recipient_type, 'url', ar.url) ORDER BY ar.id)
		FROM alerts_alertrecipient ar JOIN selected_rule r ON r.id = ar.alert_id
		WHERE $11::bigint IS NULL OR ar.id = $11
	), '[]'::jsonb)
`

type projectAlertTestDestination struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type projectAlertTestResult struct {
	RecipientType string  `json:"recipientType"`
	Status        string  `json:"status"`
	Message       *string `json:"message"`
}

type projectAlertTestAttachment struct {
	Title     string `json:"title"`
	TitleLink string `json:"title_link"`
	Text      string `json:"text"`
}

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
	var hasIssues bool
	var recipients []projectAlertTestDestination
	err = p.db.QueryRow(r.Context(), projectAlertTestSQL, session.accountID, session.passwordVersion[:],
		token, projectWriteScopes, orgID, slug, true, projectAlertWriteScopesByRole[:], r.PathValue("project"), alertID, recipientID).
		Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &projectName, &hasIssues, &recipients)
	if err != nil {
		readError(w, r, "read project alert test destination", err)
		return
	}
	if writeScopedProjectAlertRejection(w, access, true, projectName != nil) {
		return
	}

	results := make([]projectAlertTestResult, 0, 1)
	switch {
	case len(recipients) == 0:
	case len(recipients) > 1:
		writeAPIError(w, http.StatusUnprocessableEntity, "Select one recipient to test.")
		return
	case recipients[0].Kind == "email":
		results = append(results, projectAlertTestResult{RecipientType: "email", Status: "skipped"})
	case recipients[0].Kind == "webhook" && !hasIssues:
		results = append(results, p.sendProjectAlertTest(r.Context(), *projectName, recipients[0].URL))
	default:
		writeAPIError(w, http.StatusUnprocessableEntity, "A generic test is available for a webhook in a project without issues.")
		return
	}
	_ = json.NewEncoder(w).Encode(results)
}

func (p *portal) sendProjectAlertTest(ctx context.Context, projectName, target string) projectAlertTestResult {
	title := "GoodSentry Test Notification"
	message := struct {
		Text        string                       `json:"text"`
		Attachments []projectAlertTestAttachment `json:"attachments"`
	}{
		Text: title,
		Attachments: []projectAlertTestAttachment{{
			Title: title,
			Text:  "Test notification for project " + projectName + ". Your alert recipient is configured correctly.",
		}},
	}
	payload, _ := json.Marshal(message)

	destination := normalizeProjectAlertWebhookURL(target)
	failed := "The webhook test request could not be sent."
	result := projectAlertTestResult{RecipientType: "webhook", Status: "error", Message: &failed}
	if destination == nil {
		return result
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, destination.String(), bytes.NewReader(payload))
	if err != nil {
		return result
	}
	request.Header.Set("Content-Type", "application/json")
	reply, err := p.alertWebhookClient.Do(request)
	if err != nil {
		return result
	}
	_ = reply.Body.Close()
	// The public test reports submission once the recipient responds.
	return projectAlertTestResult{RecipientType: "webhook", Status: "sent"}
}
