package portal

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const accountProjectAlertsPortalPath = accountNotificationsPortalPath + "/projects"

const accountAlertProjectGroupsSQL = sharedAccountSessionSQL + `
SELECT o.id, o.name, p.id, p.name, COALESCE(alert.status, -1)
FROM current_account a
CROSS JOIN projects_project p
JOIN organizations_ext_organization o ON o.id = p.organization_id
LEFT JOIN projects_userprojectalert alert ON alert.user_id = a.id AND alert.project_id = p.id
WHERE ` + accountAlertProjectVisibilitySQL + `
ORDER BY o.id, p.name, p.id`

type accountAlertProjectGroup struct {
	ID       int64
	Name     string
	Projects []accountAlertProject
}

type accountAlertProject struct {
	ID         int64
	Name       string
	Preference int16
}

func (p *portal) renderAccountNotificationsPage(w http.ResponseWriter, r *http.Request, session browserSession, status int, page accountNotificationsPageData) {
	rows, err := p.db.Query(r.Context(), accountAlertProjectGroupsSQL, session.accountID, session.passwordVersion[:])
	if err != nil {
		readError(w, r, "read project alert preferences", err)
		return
	}

	var group accountAlertProjectGroup
	var project accountAlertProject
	var groups []accountAlertProjectGroup
	_, err = pgx.ForEachRow(rows, []any{&group.ID, &group.Name, &project.ID, &project.Name, &project.Preference}, func() error {
		if len(groups) == 0 || groups[len(groups)-1].ID != group.ID {
			groups = append(groups, group)
		}
		last := &groups[len(groups)-1]
		last.Projects = append(last.Projects, project)
		return nil
	})
	if err != nil {
		readError(w, r, "read project alert preferences", err)
		return
	}
	page.ProjectGroups = groups
	renderStatus(w, status, "account-notifications", page)
}

func (p *portal) changeAccountProjectAlertPreferencePortal(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid project alert preference form", http.StatusBadRequest)
		return
	}
	projectID, err := strconv.ParseInt(r.PostForm.Get("project_id"), 10, 64)
	if err != nil || projectID <= 0 {
		http.Error(w, "Select a project.", http.StatusUnprocessableEntity)
		return
	}
	preference, err := strconv.ParseInt(r.PostForm.Get("preference"), 10, 16)
	if err != nil || preference < -1 || preference > 1 {
		document, readErr := p.accountNotificationDefault(r.Context(), session, "", nil)
		if errors.Is(readErr, pgx.ErrNoRows) {
			http.Error(w, "Account sign-in required", http.StatusUnauthorized)
			return
		}
		if readErr != nil {
			readError(w, r, "read account notification default", readErr)
			return
		}
		p.renderAccountNotificationsPage(w, r, session, http.StatusUnprocessableEntity, accountNotificationsPageData{
			SubscribeByDefault: document.SubscribeByDefault, InvalidProjectChoice: true,
		})
		return
	}
	change := accountProjectAlertPreferenceChange{projectID: projectID, preference: int16(preference)}
	scope, err := p.changeAccountProjectAlertPreference(r.Context(), session, "", nil, true, &change)
	switch {
	case err != nil:
		readError(w, r, "save project alert preference", err)
	case !scope.authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
	case !scope.visibleProject:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, accountNotificationsPortalPath+"?saved=project#profile-alert-project-"+strconv.FormatInt(projectID, 10), http.StatusSeeOther)
	}
}
