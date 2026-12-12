package portal

import (
	"net/http"
	"strconv"
)

const projectAlertDeletePortalPath = "/projects/{project}/alerts/{alert}/delete"

func (p *portal) projectAlertDeletePortal(w http.ResponseWriter, r *http.Request) {
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Alert rule deletion requires HTTPS", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	session, _ := currentBrowserSession(ctx)
	if session.accountID <= 0 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	alertID := positiveID(r.PathValue("alert"))
	if alertID == 0 {
		http.NotFound(w, r)
		return
	}
	selected, err := p.project(ctx, positiveID(r.PathValue("project")))
	if err != nil {
		readError(w, r, "read project for alert deletion", err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil || r.PostForm.Get("confirm") != "yes" {
		http.Error(w, "Confirm deletion from the alert editor.", http.StatusBadRequest)
		return
	}
	access, removed, err := p.queryProjectAlertDelete(ctx, session, "",
		strconv.FormatInt(selected.OrganizationID, 10), selected.Slug, selected.ID, alertID)
	switch {
	case err != nil:
		readError(w, r, "delete alert from the browser", err)
	case !access.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case access.viewerRole < 0:
		http.NotFound(w, r)
	case !access.roleAllowed:
		http.Error(w, "You do not have permission to delete alerts for this project.", http.StatusForbidden)
	case !removed:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, "/projects/"+strconv.FormatInt(selected.ID, 10)+"/alerts", http.StatusSeeOther)
	}
}
