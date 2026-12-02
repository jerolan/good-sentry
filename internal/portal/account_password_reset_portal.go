package portal

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const accountPasswordResetPortalPath = "/reset-password/set-new-password"

type accountPasswordResetPage struct {
	Key               string
	Issue             string
	PasswordIssues    []string
	ConfirmationIssue string
}

func (p *portal) passwordResetPortalAllowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Password recovery requires HTTPS", http.StatusForbidden)
		return false
	}
	return true
}

func (p *portal) showPasswordReset(w http.ResponseWriter, r *http.Request) {
	if !p.passwordResetPortalAllowed(w, r) {
		return
	}
	key := r.PathValue("key")
	if _, valid := parsePasswordResetLink(key); !valid {
		renderStatus(w, http.StatusBadRequest, "account-password-reset", accountPasswordResetPage{
			Issue: invalidPasswordResetMessage,
		})
		return
	}
	render(w, "account-password-reset", accountPasswordResetPage{Key: key})
}

func (p *portal) submitPasswordReset(w http.ResponseWriter, r *http.Request) {
	if !p.passwordResetPortalAllowed(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6*maxBrowserPasswordBytes+1024)
	if r.ParseForm() != nil {
		renderStatus(w, http.StatusBadRequest, "account-password-reset", accountPasswordResetPage{
			Issue: "Open your recovery link and enter the new password again.",
		})
		return
	}
	key := r.PostForm.Get("key")
	if _, valid := parsePasswordResetLink(key); !valid {
		renderStatus(w, http.StatusBadRequest, "account-password-reset", accountPasswordResetPage{
			Issue: invalidPasswordResetMessage,
		})
		return
	}

	page := accountPasswordResetPage{Key: key}
	password := r.PostForm.Get("password")
	if password != r.PostForm.Get("confirm_password") {
		page.ConfirmationIssue = "Passwords must match."
		renderStatus(w, http.StatusUnprocessableEntity, "account-password-reset", page)
		return
	}
	issues, err := p.applyPasswordReset(r.Context(), key, password, !utf8.ValidString(password))
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errPasswordResetInvalid):
		page.Issue = invalidPasswordResetMessage
		renderStatus(w, http.StatusBadRequest, "account-password-reset", page)
	case errors.Is(err, errPasswordResetCapacity):
		page.Issue = "Try again shortly."
		renderStatus(w, http.StatusTooManyRequests, "account-password-reset", page)
	case err != nil:
		readError(w, r, "reset account password from the browser", err)
	case len(issues) != 0:
		for _, issue := range issues {
			page.PasswordIssues = append(page.PasswordIssues, issue.Message)
		}
		renderStatus(w, http.StatusUnprocessableEntity, "account-password-reset", page)
	default:
		http.Redirect(w, r, "/login?password=changed", http.StatusSeeOther)
	}
}
