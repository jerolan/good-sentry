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
	if currentAccountID(r.Context()) != 0 {
		http.Error(w, "This account has read access", http.StatusForbidden)
		return project{}, false
	}
	id := positiveID(r.PathValue("project"))
	selected, err := p.project(r.Context(), id)
	if err != nil {
		readError(w, r, "read project settings", err)
		return project{}, false
	}
	allowed, err := p.projectEditor.canEditProject(r.Context(), id)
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
	selected, ok := p.loadEditableProject(w, r)
	if !ok {
		return
	}
	view := projectSettingsView{Project: selected, CanDelete: p.sharedAccounts != nil, Name: selected.Name, Platform: selected.Platform}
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
	if strings.TrimSpace(view.Name) == "" || !utf8.ValidString(view.Name) || !validGlitchTipAPIText(view.Name, 64) {
		view.NameError = "Enter a project name of 64 characters or fewer."
	}
	if !utf8.ValidString(view.Platform) || !validGlitchTipAPIText(view.Platform, 64) {
		view.PlatformError = "Enter a platform of 64 characters or fewer."
	}
	if view.NameError != "" || view.PlatformError != "" {
		renderStatus(w, http.StatusUnprocessableEntity, "projectSettings", view)
		return
	}
	if err := p.projectEditor.editProjectMetadata(r.Context(), selected.ID, view.Name, view.Platform); err != nil {
		readError(w, r, "save project settings", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(selected.ID, 10), http.StatusSeeOther)
}

func (s *nativeStore) editProjectMetadata(ctx context.Context, projectID int64, name, platform string) error {
	var updatedID int64
	return s.db.QueryRow(ctx, `
		UPDATE projects SET name = $2, platform = $3 WHERE id = $1 RETURNING id`,
		projectID, name, platform).Scan(&updatedID)
}

func (s *glitchTipV7Store) editProjectMetadata(ctx context.Context, projectID int64, name, platform string) error {
	var updatedID int64
	return s.db.QueryRow(ctx, `
		UPDATE projects_project p SET name = $3, platform = NULLIF($4, '')
		WHERE p.id = $1 AND NOT p.is_deleted AND EXISTS (`+glitchTipProjectEditScope+`) RETURNING p.id`,
		projectID, s.operatorEmail, name, platform).Scan(&updatedID)
}
