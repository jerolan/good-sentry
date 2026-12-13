package portal

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
)

const projectAlertWebhookPortalPath = "/projects/{project}/alerts/{alert}/webhook"

const projectAlertWebhookPortalSQL = `
SELECT a.name, COALESCE(a.quantity, 0), COALESCE(a.timespan_minutes, 0), a.uptime,
	jsonb_agg(jsonb_build_object('id', r.id, 'url', r.url) ORDER BY r.id)
FROM alerts_projectalert a
JOIN alerts_alertrecipient r ON r.alert_id = a.id
WHERE a.project_id = $1 AND a.id = $2 AND r.recipient_type = 'webhook'
GROUP BY a.id
`

type projectAlertWebhookChoice struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
}

// A stored path or query can contain a secret. Identify a receiver by host and ID.
func (choice projectAlertWebhookChoice) Label() string {
	if target, err := url.Parse(choice.URL); err == nil && target.Host != "" {
		return fmt.Sprintf("%s · #%d", target.Host, choice.ID)
	}
	return fmt.Sprintf("Webhook #%d", choice.ID)
}

//go:embed templates/project-alert-webhook.js
var projectAlertWebhookScript []byte

func serveProjectAlertWebhookScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(projectAlertWebhookScript)
}

func (p *portal) projectAlertWebhookPortal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	selected, err := p.project(ctx, positiveID(r.PathValue("project")))
	if err != nil {
		readError(w, r, "read project for webhook test", err)
		return
	}
	canWrite, err := p.browserProjectAlertPermission(ctx, selected.OrganizationID, projectWriteScopes, projectAlertWriteScopesByRole[:])
	if err != nil {
		readError(w, r, "check webhook test access", err)
		return
	}
	if !canWrite {
		http.Error(w, "You do not have permission to test alerts for this project.", http.StatusForbidden)
		return
	}
	alert := positiveID(r.PathValue("alert"))
	var rule projectAlertSetting
	var choices []projectAlertWebhookChoice
	if err := p.db.QueryRow(ctx, projectAlertWebhookPortalSQL, selected.ID, alert).Scan(&rule.Name, &rule.Quantity, &rule.Minutes, &rule.Uptime, &choices); err != nil {
		readError(w, r, "read saved webhook for test", err)
		return
	}
	testURL := fmt.Sprintf("/api/0/projects/%d/%s/alerts/%d/test/",
		selected.OrganizationID, url.PathEscape(selected.Slug), alert)
	if len(choices) == 1 {
		testURL += fmt.Sprintf("?recipient_id=%d", choices[0].ID)
	} else {
		// A form submission without the picker script must never select every recipient.
		testURL += "?recipient_id=0"
	}
	integrity := setPortalScriptPolicy(w, projectAlertWebhookScript)
	const csp = "Content-Security-Policy"
	w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	render(w, "projectAlertWebhook", struct {
		Project   project
		Name      string
		TestURL   string
		Choices   []projectAlertWebhookChoice
		Integrity string
	}{selected, rule.Label(), testURL, choices, integrity})
}
