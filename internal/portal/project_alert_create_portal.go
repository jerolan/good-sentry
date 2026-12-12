package portal

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

const projectAlertCreatePortalPath = "/projects/{project}/alerts/new"

const projectAlertCanCreateSQL = organizationScopedViewerSQL + `
SELECT $7::boolean AND EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed)
`

const alertBrowserThresholdLimit = 10000

// Allow 100 environment names of up to 255 Unicode code points after form encoding.
const alertBrowserFormLimit = 320 << 10

type alertEnvironmentChoice struct {
	Name     string
	Selected bool
}

type projectAlertCreatePage struct {
	Project      project
	Name         string
	Events       bool
	Quantity     string
	Minutes      string
	Uptime       bool
	Email        bool
	Environments []alertEnvironmentChoice
	Error        string
}

func (p *portal) browserCanCreateProjectAlert(ctx context.Context, orgID int64) (bool, error) {
	session, _ := currentBrowserSession(ctx)
	if session.accountID <= 0 {
		return false, nil
	}
	var canCreate bool
	err := p.db.QueryRow(ctx, projectAlertCanCreateSQL, session.accountID, session.passwordVersion[:], "",
		glitchTipProjectWriteScopes, orgID, "", true, projectAlertWriteScopesByRole[:]).Scan(&canCreate)
	return canCreate, err
}

func (p *portal) projectAlertCreatePortal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	selected, err := p.project(ctx, positiveID(r.PathValue("project")))
	if err != nil {
		readError(w, r, "read project for alert creation", err)
		return
	}
	canCreate, err := p.browserCanCreateProjectAlert(ctx, selected.OrganizationID)
	if err != nil {
		readError(w, r, "check alert creation access", err)
		return
	}
	if !canCreate {
		http.Error(w, "You do not have permission to create alerts for this project.", http.StatusForbidden)
		return
	}
	environments, err := p.projectEnvironments(ctx, selected.ID, environmentsVisible)
	if err != nil {
		readError(w, r, "read environments for alert creation", err)
		return
	}
	page := projectAlertCreatePage{
		Project: selected, Events: true, Quantity: "1", Minutes: "1", Email: true,
	}
	for _, environment := range environments {
		page.Environments = append(page.Environments, alertEnvironmentChoice{Name: environment.Name})
	}
	if r.Method != http.MethodPost {
		render(w, "projectAlertCreate", page)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, alertBrowserFormLimit)
	if err := r.ParseForm(); err != nil {
		page.Error = "Enter a valid alert configuration."
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertCreate", page)
		return
	}
	page.Name = strings.TrimSpace(r.PostForm.Get("name"))
	page.Events = r.PostForm.Has("events")
	page.Quantity = r.PostForm.Get("quantity")
	page.Minutes = r.PostForm.Get("minutes")
	page.Uptime = r.PostForm.Has("uptime")
	page.Email = r.PostForm.Has("email")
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
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertCreate", page)
		return
	}
	input, message := page.input()
	if message != "" {
		page.Error = message
		renderStatus(w, http.StatusUnprocessableEntity, "projectAlertCreate", page)
		return
	}
	session, _ := currentBrowserSession(ctx)
	created, err := p.queryProjectAlertCreate(ctx, session, "", strconv.FormatInt(selected.OrganizationID, 10),
		selected.Slug, selected.ID, input, true)
	switch {
	case err != nil:
		readError(w, r, "create alert from the browser", err)
	case !created.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case created.viewerRole < 0:
		http.NotFound(w, r)
	case !created.roleAllowed:
		http.Error(w, "You do not have permission to create alerts for this project.", http.StatusForbidden)
	case len(created.document) == 0:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, "/projects/"+strconv.FormatInt(selected.ID, 10)+"/alerts", http.StatusSeeOther)
	}
}

func (page projectAlertCreatePage) input() (projectAlertInput, string) {
	input := projectAlertInput{
		name: page.Name, uptime: page.Uptime, environments: []string{},
		email: projectAlertEmailInput{enabled: page.Email, tags: []string{}},
	}
	switch {
	case !validGlitchTipAPIText(input.name, 255):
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
