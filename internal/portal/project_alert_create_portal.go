package portal

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const projectAlertCreatePortalPath = "/projects/{project}/alerts/new"
const projectAlertEditPortalPath = "/projects/{project}/alerts/{alert}/edit"

const projectAlertFormRuleSQL = organizationScopedViewerSQL + `
SELECT a.name, a.quantity, a.timespan_minutes, a.uptime, a.environments,
	COALESCE(jsonb_agg(jsonb_build_object('id', r.id, 'kind', r.recipient_type, 'url', r.url)
		ORDER BY r.id) FILTER (WHERE r.id IS NOT NULL), '[]'::jsonb)
FROM alerts_projectalert a JOIN projects_project p ON p.id = a.project_id
JOIN organization_scope o ON o.id = p.organization_id
LEFT JOIN alerts_alertrecipient r ON r.alert_id = a.id
WHERE $7::boolean AND o.viewer_allowed AND NOT p.is_deleted AND p.id = $9 AND a.id = $10
GROUP BY a.id
`

const projectAlertCanWriteSQL = organizationScopedViewerSQL + `
SELECT $7::boolean AND EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed)
`

const alertBrowserThresholdLimit = 10000

// Allow 100 environment names of up to 255 Unicode code points after form encoding.
const alertBrowserFormLimit = 320 << 10

type alertEnvironmentChoice struct {
	Name     string
	Selected bool
}

type projectAlertFormPage struct {
	alertID            int64
	Project            project
	Name               string
	Events             bool
	Quantity           string
	Minutes            string
	Uptime             bool
	Email              bool
	emailPosition      int
	WebhookURL         string
	AdditionalWebhooks string
	RecipientIDs       []int64
	WebhookID          int64
	Environments       []alertEnvironmentChoice
	CanDelete          bool
	DeleteName         string
	Error              string
}

func (p *portal) browserProjectAlertPermission(ctx context.Context, orgID, scopes int64, roleScopes []int64) (bool, error) {
	session, _ := currentBrowserSession(ctx)
	if session.accountID <= 0 {
		return false, nil
	}
	var permitted bool
	err := p.db.QueryRow(ctx, projectAlertCanWriteSQL, session.accountID, session.passwordVersion[:], "",
		scopes, orgID, "", true, roleScopes).Scan(&permitted)
	return permitted, err
}

func (p *portal) projectAlertFormPortal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	selected, err := p.project(ctx, positiveID(r.PathValue("project")))
	if err != nil {
		readError(w, r, "read project for alert creation", err)
		return
	}
	canWrite, err := p.browserProjectAlertPermission(ctx, selected.OrganizationID, projectWriteScopes, projectAlertWriteScopesByRole[:])
	if err != nil {
		readError(w, r, "check alert form access", err)
		return
	}
	if !canWrite {
		http.Error(w, "You do not have permission to change alerts for this project.", http.StatusForbidden)
		return
	}
	page := projectAlertFormPage{
		Project: selected, Events: true, Quantity: "1", Minutes: "1", Email: true,
	}
	session, _ := currentBrowserSession(ctx)
	var existing []string
	if alert := r.PathValue("alert"); alert != "" {
		page.alertID = positiveID(alert)
		if page.alertID == 0 {
			http.NotFound(w, r)
			return
		}
		var unsupported bool
		existing, unsupported, err = p.loadProjectAlertFormRule(ctx, session, &page)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			http.NotFound(w, r)
			return
		case err != nil:
			readError(w, r, "read rule for alert editing", err)
			return
		case unsupported:
			http.Error(w, "This form supports standard email and generic webhooks.", http.StatusUnprocessableEntity)
			return
		}
	}
	if page.alertID != 0 {
		page.CanDelete, err = p.browserProjectAlertPermission(ctx, selected.OrganizationID,
			projectAdminScope, projectAlertAdminScopesByRole[:])
		if err != nil {
			readError(w, r, "check alert deletion access", err)
			return
		}
	}
	environments, err := p.projectEnvironments(ctx, selected.ID, environmentsVisible)
	if err != nil {
		readError(w, r, "read environments for the alert form", err)
		return
	}
	names := make(map[string]bool, len(environments)+len(existing))
	for _, name := range existing {
		if !names[name] {
			page.Environments = append(page.Environments, alertEnvironmentChoice{Name: name, Selected: true})
			names[name] = true
		}
	}
	for _, environment := range environments {
		if !names[environment.Name] {
			page.Environments = append(page.Environments, alertEnvironmentChoice{Name: environment.Name})
			names[environment.Name] = true
		}
	}
	if r.Method != http.MethodPost {
		render(w, "projectAlertForm", page)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, alertBrowserFormLimit)
	if err := r.ParseForm(); err != nil {
		page.Error = "Enter a valid alert configuration."
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertForm", page)
		return
	}
	if page.alertID != 0 && (!slices.Equal(r.PostForm["recipient_id"], page.RecipientFields()) ||
		r.PostForm.Has("webhook_url") != page.AllowsWebhook() ||
		r.PostForm.Has("additional_webhooks") != page.Group()) {
		http.Error(w, "The alert recipients changed. Reopen the rule before saving.", http.StatusConflict)
		return
	}
	page.Name = strings.TrimSpace(r.PostForm.Get("name"))
	page.Events = r.PostForm.Has("events")
	page.Quantity = r.PostForm.Get("quantity")
	page.Minutes = r.PostForm.Get("minutes")
	page.Uptime = r.PostForm.Has("uptime")
	page.Email = r.PostForm.Has("email")
	if page.alertID == 0 || page.Group() {
		page.AdditionalWebhooks = r.PostForm.Get("additional_webhooks")
	}
	if page.AllowsWebhook() {
		page.WebhookURL = strings.TrimSpace(r.PostForm.Get("webhook_url"))
	}
	requested := make(map[string]bool, len(r.PostForm["environment"]))
	for _, name := range r.PostForm["environment"] {
		requested[name] = true
	}
	for index, option := range page.Environments {
		page.Environments[index].Selected = requested[option.Name]
		delete(requested, option.Name)
	}
	if len(requested) != 0 {
		page.Error = "An environment is no longer available. Review the selection."
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertForm", page)
		return
	}
	input, message := page.input()
	if message == "" && !input.publicDestinations(ctx) {
		message = "Enter a public webhook URL."
	}
	if message != "" {
		page.Error = message
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertForm", page)
		return
	}
	var saved scopedOrganizationResult
	var unsupported bool
	organization := strconv.FormatInt(selected.OrganizationID, 10)
	if page.alertID == 0 {
		saved, err = p.queryProjectAlertCreate(ctx, session, "", organization, selected.Slug, selected.ID, input, true)
	} else {
		changes := projectAlertChanges{
			input: input, recipientIDs: page.RecipientIDs, name: true, timespan: true, quantity: true, uptime: true, environments: true,
		}
		saved, unsupported, err = p.queryProjectAlertEdit(ctx, session, "", organization,
			selected.Slug, selected.ID, page.alertID, changes, true)
	}
	switch {
	case err != nil:
		readError(w, r, "save alert from the browser", err)
	case !saved.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case saved.viewerRole < 0:
		http.NotFound(w, r)
	case !saved.roleAllowed:
		http.Error(w, "You do not have permission to change alerts for this project.", http.StatusForbidden)
	case unsupported:
		http.Error(w, "The alert recipients changed. Reopen the rule before saving.", http.StatusConflict)
	case len(saved.document) == 0:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, "/projects/"+strconv.FormatInt(selected.ID, 10)+"/alerts", http.StatusSeeOther)
	}
}

func (p *portal) loadProjectAlertFormRule(ctx context.Context, session browserSession, page *projectAlertFormPage) ([]string, bool, error) {
	var quantity, minutes *int16
	var environments []string
	var recipients []struct {
		ID   int64
		Kind string
		URL  string
	}
	err := p.db.QueryRow(ctx, projectAlertFormRuleSQL, session.accountID, session.passwordVersion[:], "",
		projectWriteScopes, page.Project.OrganizationID, "", true, projectAlertWriteScopesByRole[:],
		page.Project.ID, page.alertID,
	).Scan(&page.Name, &quantity, &minutes, &page.Uptime, &environments, &recipients)
	if err != nil {
		return nil, false, err
	}
	page.Email = false
	page.RecipientIDs = make([]int64, 0, len(recipients))
	var targets []string
	for position, recipient := range recipients {
		page.RecipientIDs = append(page.RecipientIDs, recipient.ID)
		switch {
		case recipient.Kind == "email" && recipient.URL == "":
			page.Email = true
			page.emailPosition = position
		case recipient.Kind == "webhook" && recipient.URL != "":
			targets = append(targets, recipient.URL)
		default:
			return nil, true, nil
		}
	}
	if len(targets) > 0 {
		page.WebhookURL = targets[0]
		page.AdditionalWebhooks = strings.Join(targets[1:], "\n")
		if len(recipients) == 1 {
			page.WebhookID = recipients[0].ID
		}
	}
	rule := projectAlertSetting{Name: page.Name, Uptime: page.Uptime}
	if quantity != nil {
		rule.Quantity = *quantity
	}
	if minutes != nil {
		rule.Minutes = *minutes
	}
	page.DeleteName = rule.Label()
	if quantity != nil && *quantity != 0 {
		page.Quantity = strconv.Itoa(int(*quantity))
	}
	if minutes != nil && *minutes != 0 {
		page.Minutes = strconv.Itoa(int(*minutes))
	}
	page.Events = (quantity != nil && *quantity != 0) || (minutes != nil && *minutes != 0)
	return environments, false, nil
}

func (page projectAlertFormPage) Group() bool {
	return len(page.RecipientIDs) > 1
}

func (page projectAlertFormPage) RecipientFields() []string {
	fields := make([]string, len(page.RecipientIDs))
	for i, id := range page.RecipientIDs {
		fields[i] = strconv.FormatInt(id, 10)
	}
	return fields
}

func (page projectAlertFormPage) AllowsWebhook() bool {
	return page.alertID == 0 || page.WebhookID != 0 || page.Group()
}

func (page projectAlertFormPage) Title() string {
	if page.alertID != 0 {
		return "Edit alert"
	}
	return "New alert"
}

func (page projectAlertFormPage) SubmitLabel() string {
	if page.alertID != 0 {
		return "Save alert"
	}
	return "Create alert"
}

func (page projectAlertFormPage) Action() string {
	root := "/projects/" + strconv.FormatInt(page.Project.ID, 10) + "/alerts/"
	if page.alertID != 0 {
		return root + strconv.FormatInt(page.alertID, 10) + "/edit"
	}
	return root + "new"
}

func (page projectAlertFormPage) DeleteAction() string {
	return "/projects/" + strconv.FormatInt(page.Project.ID, 10) + "/alerts/" +
		strconv.FormatInt(page.alertID, 10) + "/delete"
}

func (page projectAlertFormPage) input() (projectAlertInput, string) {
	input := projectAlertInput{
		name: page.Name, uptime: page.Uptime, environments: []string{},
	}
	if page.WebhookID != 0 && (page.WebhookURL == "" || page.Email) {
		return input, "Enter a webhook URL for this recipient."
	}
	seen := make(map[string]bool)
	targets := []string{page.WebhookURL}
	if page.alertID == 0 || page.Group() {
		targets = append(targets, strings.Split(page.AdditionalWebhooks, "\n")...)
	}
	for _, raw := range targets {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		destination := normalizeProjectAlertWebhookURL(raw)
		if destination == nil {
			return input, "Enter an HTTP or HTTPS webhook URL."
		}
		if seen[destination.String()] {
			return input, "Enter each webhook URL only once."
		}
		seen[destination.String()] = true
		input.recipients = append(input.recipients, projectAlertRecipientInput{
			kind: "webhook", destination: destination, tags: []string{},
		})
	}
	if page.Email {
		// Keep the saved position when editing a mixed list.
		position := min(page.emailPosition, len(input.recipients))
		input.recipients = slices.Insert(input.recipients, position, projectAlertRecipientInput{kind: "email", tags: []string{}})
	}
	switch {
	case !validAPIText(input.name, 255):
		return input, "Enter an alert name of 255 characters or fewer."
	case !page.Events && !page.Uptime:
		return input, "Select at least one condition."
	case page.Events:
		quantity, quantityErr := strconv.ParseInt(page.Quantity, 10, 16)
		minutes, minutesErr := strconv.ParseInt(page.Minutes, 10, 16)
		if quantityErr != nil || minutesErr != nil ||
			quantity < 1 || quantity > alertBrowserThresholdLimit ||
			minutes < 1 || minutes > alertBrowserThresholdLimit {
			return input, "Enter whole numbers from 1 to 10000 for event count and time."
		}
		count, window := int16(quantity), int16(minutes)
		input.quantity, input.timespan = &count, &window
	}
	for _, environment := range page.Environments {
		if environment.Selected {
			input.environments = append(input.environments, environment.Name)
		}
	}
	if len(input.environments) > 100 {
		return input, "Select at most 100 environments."
	}
	return input, ""
}
