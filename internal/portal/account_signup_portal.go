package portal

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

const accountSignupPortalPath = "/register"

type accountSignupPage struct {
	Open              bool
	InvitationID      int64
	Email             string
	Issue             string
	EmailIssues       []string
	PasswordIssues    []string
	ConfirmationIssue string
}

func (p accountSignupPage) FocusPassword() bool {
	return len(p.EmailIssues) == 0 && (len(p.PasswordIssues) != 0 || p.ConfirmationIssue != "")
}

func (p accountSignupPage) SignInURL() string {
	if p.InvitationID > 0 {
		return organizationInviteLoginURL(p.InvitationID)
	}
	return "/login"
}

func (p *portal) signupPortalAllowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Registration requires HTTPS", http.StatusForbidden)
		return false
	}
	active, err := p.hasActiveSignupSession(r)
	if err != nil {
		readError(w, r, "validate account session before registration", err)
		return false
	}
	if active {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return false
	}
	return true
}

func (p *portal) showAccountSignup(w http.ResponseWriter, r *http.Request) {
	if !p.signupPortalAllowed(w, r) {
		return
	}
	invitation, err := p.readAccountSignupInvitation(r)
	if err != nil {
		readError(w, r, "read invitation for account registration", err)
		return
	}
	render(w, "account-signup", accountSignupPage{Open: p.allowSignup, Email: invitation.email, InvitationID: invitation.memberID})
}

func (p *portal) submitAccountSignup(w http.ResponseWriter, r *http.Request) {
	if !p.signupPortalAllowed(w, r) {
		return
	}
	if !p.allowSignup {
		renderStatus(w, http.StatusForbidden, "account-signup", accountSignupPage{})
		return
	}

	invitation, err := p.readAccountSignupInvitation(r)
	if err != nil {
		readError(w, r, "read invitation for account registration", err)
		return
	}
	page := accountSignupPage{Open: true, InvitationID: invitation.memberID}
	r.Body = http.MaxBytesReader(w, r.Body, 6*(maxBrowserPasswordBytes+254)+128)
	if r.ParseForm() != nil {
		renderSignupIssue(w, http.StatusUnprocessableEntity, page, "Enter a valid email and password.")
		return
	}
	page.Email = strings.TrimSpace(r.PostForm.Get("email"))
	password := r.PostForm.Get("password")
	if password != r.PostForm.Get("confirm_password") {
		page.ConfirmationIssue = "Passwords must match."
		renderStatus(w, http.StatusUnprocessableEntity, "account-signup", page)
		return
	}
	email, password, issues, err := validateAccountSignup(page.Email, password, false, false)
	if err != nil {
		readError(w, r, "load account password policy", err)
		return
	}
	if len(issues) != 0 {
		for _, issue := range issues {
			switch issue.Param {
			case "email":
				page.EmailIssues = append(page.EmailIssues, issue.Message)
			case "password":
				page.PasswordIssues = append(page.PasswordIssues, issue.Message)
			}
		}
		renderStatus(w, http.StatusUnprocessableEntity, "account-signup", page)
		return
	}

	registration, err := p.registerPasswordAccount(r, email, password)
	switch {
	case errors.Is(err, errSignupCapacity):
		renderSignupIssue(w, http.StatusTooManyRequests, page, "Try again shortly.")
	case errors.Is(err, pgx.ErrNoRows):
		page.EmailIssues = []string{"An account already exists with this email address."}
		renderStatus(w, http.StatusUnprocessableEntity, "account-signup", page)
	case err != nil:
		readError(w, r, "register password account", err)
	default:
		p.completePasswordSignup(w, r, registration, email)
		destination := organizationCreatePortalPath
		if invitation.memberID > 0 {
			http.SetCookie(w, p.invitationSignupCookie(invitation.memberID, "", -1))
			if strings.EqualFold(email, invitation.email) {
				http.SetCookie(w, p.invitationCookie(invitation.memberID, invitation.proof, organizationInviteCookieAge))
				destination = organizationInviteResumeURL(invitation.memberID)
			}
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
	}
}

func renderSignupIssue(w http.ResponseWriter, status int, page accountSignupPage, message string) {
	page.Issue = message
	renderStatus(w, status, "account-signup", page)
}
