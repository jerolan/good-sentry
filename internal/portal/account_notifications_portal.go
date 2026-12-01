package portal

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const accountNotificationsPortalPath = accountProfilePortalPath + "/notifications"

type accountNotificationsPageData struct {
	SubscribeByDefault   bool
	Saved                bool
	InvalidChoice        bool
	ProjectGroups        []accountAlertProjectGroup
	ProjectSaved         bool
	InvalidProjectChoice bool
}

func (p *portal) accountNotificationsPage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}

	var change *bool
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid notification preference form", http.StatusBadRequest)
			return
		}
		switch choice := r.PostForm.Get("preference"); choice {
		case "on", "off":
			value := choice == "on"
			change = &value
		}
	}
	document, err := p.accountNotificationDefault(r.Context(), session, "", change)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read or save account notification preference", err)
		return
	}
	if change != nil {
		http.Redirect(w, r, accountNotificationsPortalPath+"?saved=default#profile-notification-default-heading", http.StatusSeeOther)
		return
	}

	page := accountNotificationsPageData{SubscribeByDefault: document.SubscribeByDefault}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusUnprocessableEntity
		page.InvalidChoice = true
	} else {
		page.Saved = r.URL.Query().Get("saved") == "default"
		page.ProjectSaved = r.URL.Query().Get("saved") == "project"
	}
	p.renderAccountNotificationsPage(w, r, session, status, page)
}
