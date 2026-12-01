package portal

import "net/http"

const accountProfileEmailRemovePath = accountProfilePortalPath + "/emails/remove"

const reviewAccountEmailRemovalSQL = sharedAccountSessionSQL + `
SELECT EXISTS (SELECT 1 FROM current_account),
	EXISTS (
		SELECT 1 FROM account_emailaddress e JOIN current_account a ON e.user_id = a.id
		WHERE e.email = $3 AND NOT e."primary"
	)`

func (p *portal) removeAccountProfileEmail(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid email removal form", http.StatusBadRequest)
		return
	}
	email, valid := normalizeAccountEmail(r.PostForm.Get("email"))
	confirm := r.PostForm.Get("confirm")
	if !valid || (confirm != "" && confirm != "yes") {
		http.Error(w, "Select a valid email address to remove", http.StatusUnprocessableEntity)
		return
	}
	if confirm == "yes" {
		authenticated, removed, err := p.removeAccountEmail(r.Context(), session, "", nil, true, email)
		switch {
		case err != nil:
			readError(w, r, "remove account email", err)
		case !authenticated:
			http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		case !removed:
			http.NotFound(w, r)
		default:
			http.Redirect(w, r, accountProfilePortalPath+"?saved=email-removed#profile-email-heading", http.StatusSeeOther)
		}
		return
	}

	var authenticated, removable bool
	err := p.db.QueryRow(r.Context(), reviewAccountEmailRemovalSQL, session.accountID,
		session.passwordVersion[:], email).Scan(&authenticated, &removable)
	switch {
	case err != nil:
		readError(w, r, "review account email removal", err)
	case !authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
	case !removable:
		http.NotFound(w, r)
	default:
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusOK, accountProfilePageData{EmailToRemove: email})
	}
}
