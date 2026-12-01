package portal

import (
	"log/slog"
	"net/http"
)

const accountProfileEmailPrimaryPath = accountProfilePortalPath + "/emails/primary"

func (p *portal) setPrimaryAccountProfileEmail(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid primary email form", http.StatusBadRequest)
		return
	}
	email, valid := normalizeAccountEmail(r.PostForm.Get("email"))
	if !valid {
		http.Error(w, "Select a valid email address", http.StatusUnprocessableEntity)
		return
	}

	authenticated, promoted, err := p.promotePrimaryEmail(r.Context(), session, "", nil, true, email)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "profile primary email update failed")
		http.Error(w, "Could not change the primary email address", http.StatusInternalServerError)
	case !authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
	case !promoted:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, accountProfilePortalPath+"?saved=email-primary#profile-email-heading", http.StatusSeeOther)
	}
}
