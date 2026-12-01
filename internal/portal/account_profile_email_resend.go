package portal

import (
	"log/slog"
	"net/http"
)

const accountProfileEmailResendPath = accountProfilePortalPath + "/emails/resend"

func (p *portal) resendAccountProfileEmail(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid email confirmation form", http.StatusBadRequest)
		return
	}
	email, valid := normalizeAccountEmail(r.PostForm.Get("email"))
	if !valid {
		http.Error(w, "Select a valid email address", http.StatusUnprocessableEntity)
		return
	}

	authenticated, addressID, err := p.lookupSecondaryEmailConfirmation(r.Context(), session, "", true, email, true)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "profile email confirmation address read failed")
		http.Error(w, "Could not read email address", http.StatusInternalServerError)
		return
	case !authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	case addressID == 0:
		http.NotFound(w, r)
		return
	}

	result := "email-resend-sent"
	if p.accountEmailSMTP == nil {
		result = "email-resend-disabled"
	}
	if err := p.deliverSecondaryEmailConfirmation(r.Context(), addressID, email); err != nil {
		slog.ErrorContext(r.Context(), "profile email resend delivery failed")
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusInternalServerError, accountProfilePageData{
			EmailResendError: "Confirmation email could not be sent.",
		})
		return
	}
	http.Redirect(w, r, accountProfilePortalPath+"?saved="+result+"#profile-email-heading", http.StatusSeeOther)
}
