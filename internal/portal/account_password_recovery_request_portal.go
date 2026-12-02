package portal

import (
	"net/http"
	"strings"
)

const accountPasswordRecoveryPortalPath = "/reset-password"

type accountPasswordRecoveryRequestPage struct {
	Email         string
	EmailIssue    string
	Issue         string
	SignupEnabled bool
	Submitted     bool
}

func (p *portal) showPasswordRecoveryRequest(w http.ResponseWriter, r *http.Request) {
	if !p.passwordResetPortalAllowed(w, r) {
		return
	}
	render(w, "account-password-recovery-request", accountPasswordRecoveryRequestPage{
		SignupEnabled: p.allowSignup,
		Submitted:     r.URL.Query().Get("submitted") == "yes",
	})
}

func (p *portal) submitPasswordRecoveryRequest(w http.ResponseWriter, r *http.Request) {
	if !p.passwordResetPortalAllowed(w, r) {
		return
	}
	page := accountPasswordRecoveryRequestPage{SignupEnabled: p.allowSignup}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	err := r.ParseForm()
	page.Email = strings.TrimSpace(r.PostForm.Get("email"))
	email, issues := validateAccountEmailInput(page.Email, err != nil)
	if len(issues) != 0 {
		page.EmailIssue = "Enter a valid email address."
		renderStatus(w, http.StatusUnprocessableEntity, "account-password-recovery-request", page)
		return
	}
	if !p.acceptPasswordRecoveryRequest(r, email) {
		page.Issue = "Try again shortly."
		renderStatus(w, http.StatusTooManyRequests, "account-password-recovery-request", page)
		return
	}
	http.Redirect(w, r, accountPasswordRecoveryPortalPath+"?submitted=yes", http.StatusSeeOther)
}
