package portal

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type projectSettingsView struct {
	Project       project
	CanDelete     bool
	Name          string
	Platform      string
	NameError     string
	PlatformError string
}

func (p *portal) loadEditableProject(w http.ResponseWriter, r *http.Request) (project, bool) {
	id := positiveID(r.PathValue("project"))
	selected, err := p.project(r.Context(), id)
	if err != nil {
		readError(w, r, "read project settings", err)
		return project{}, false
	}
	allowed, err := p.sharedAccounts.canManageProjectSettings(r.Context(), id)
	if err != nil {
		readError(w, r, "check project edit permissions", err)
		return project{}, false
	}
	if !allowed {
		http.Error(w, "You do not have permission to edit this project", http.StatusForbidden)
		return project{}, false
	}
	return selected, true
}

func (p *portal) projectSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && currentAccountID(r.Context()) > 0 && !p.loginTransportAllowed(r) {
		http.Error(w, "Project changes require HTTPS", http.StatusForbidden)
		return
	}
	selected, ok := p.loadEditableProject(w, r)
	if !ok {
		return
	}
	view := projectSettingsView{Project: selected, CanDelete: currentAccountID(r.Context()) == 0 && p.projectEditor != nil, Name: selected.Name, Platform: selected.Platform}
	if r.Method != http.MethodPost {
		render(w, "projectSettings", view)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["name"]) != 1 || len(r.PostForm["platform"]) != 1 {
		http.Error(w, "Invalid project settings form", http.StatusBadRequest)
		return
	}
	view.Name = r.PostForm.Get("name")
	view.Platform = strings.TrimSpace(r.PostForm.Get("platform"))
	if strings.TrimSpace(view.Name) == "" || !utf8.ValidString(view.Name) || !validAPIText(view.Name, 64) {
		view.NameError = "Enter a project name of 64 characters or fewer."
	}
	if !utf8.ValidString(view.Platform) || !validAPIText(view.Platform, 64) {
		view.PlatformError = "Enter a platform of 64 characters or fewer."
	}
	if view.NameError != "" || view.PlatformError != "" {
		renderStatus(w, http.StatusUnprocessableEntity, "projectSettings", view)
		return
	}
	if err := p.sharedAccounts.editProjectMetadata(r.Context(), selected.ID, view.Name, view.Platform); err != nil {
		readError(w, r, "save project settings", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(selected.ID, 10), http.StatusSeeOther)
}

func (s *postgresStore) editProjectMetadata(ctx context.Context, projectID int64, name, platform string) error {
	session, _ := currentBrowserSession(ctx)
	var updatedID int64
	return s.db.QueryRow(ctx, projectSettingsTargetSQL+`
		UPDATE projects_project SET name = $5, platform = NULLIF($6, '')
		WHERE id IN (SELECT id FROM editable_project) AND NOT is_deleted RETURNING id`,
		session.accountID, session.passwordVersion[:], projectID, s.operatorEmail, name, platform).Scan(&updatedID)
}
