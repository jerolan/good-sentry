package portal

import (
	"log/slog"
	"net/http"
	"strings"
)

const accountProfileEmailAddPath = accountProfilePortalPath + "/emails/add"

func (p *portal) addAccountProfileEmail(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid email address form", http.StatusBadRequest)
		return
	}
	input := strings.TrimSpace(r.PostForm.Get("email"))
	email, valid := normalizeAccountEmail(input)
	if !valid {
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusUnprocessableEntity, accountProfilePageData{
			NewEmailAddress: input, EmailAddError: "Enter a valid email address.", EmailInputInvalid: true,
		})
		return
	}

	authenticated, _, addressID, err := p.addSecondaryEmail(r.Context(), session, "", nil, true, email)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "profile email addition database write failed")
		http.Error(w, "Could not add email address", http.StatusInternalServerError)
		return
	case !authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	case addressID == 0:
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusBadRequest, accountProfilePageData{
			NewEmailAddress: input, EmailAddError: "This email address is already registered.", EmailInputInvalid: true,
		})
		return
	}

	if err := p.deliverSecondaryEmailConfirmation(r.Context(), addressID, email); err != nil {
		slog.ErrorContext(r.Context(), "profile email confirmation delivery failed")
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusInternalServerError, accountProfilePageData{
			EmailAddError: "Email address added. Confirmation delivery failed.",
		})
		return
	}
	http.Redirect(w, r, accountProfilePortalPath+"?saved=email-added#profile-email-heading", http.StatusSeeOther)
}
