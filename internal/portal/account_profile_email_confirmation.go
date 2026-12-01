package portal

import (
	_ "embed"
	"encoding/base64"
	"net/http"
	"time"
)

const accountProfileEmailConfirmationPath = accountProfilePortalPath + "/confirm-email"
const accountEmailConfirmationCookieName = "goodsentry_email_confirmation"
const maxAccountEmailConfirmationKeyLength = 200
const resumeEmailConfirmationLogin = "/login?continue=email-confirmation"

//go:embed templates/account-email-confirmation.js
var accountEmailConfirmationScript []byte

type accountEmailConfirmationPage struct {
	Key       string
	Integrity string
}

func (p *portal) showAccountEmailConfirmation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Email confirmation requires HTTPS", http.StatusForbidden)
		return
	}
	key := r.PathValue("key")
	if len(key) > maxAccountEmailConfirmationKeyLength {
		key = "invalid-confirmation"
	}

	session, _ := p.sessions.get(sessionToken(r), time.Now())
	var active bool
	if session.accountID > 0 {
		var err error
		active, err = p.sharedAccounts.browserAccountCurrent(r.Context(), session.browserIdentity)
		if err != nil {
			readError(w, r, "read email confirmation session", err)
			return
		}
	}
	if !active {
		p.resumeAccountEmailConfirmationAfterLogin(w, r, key)
		return
	}
	if key == "" {
		key = pendingAccountEmailConfirmationKey(r)
	}
	if key == "" {
		redirectAfterAccountEmailConfirmation(w, r, "invalid")
		return
	}
	integrity := setPortalScriptPolicy(w, accountEmailConfirmationScript)
	render(w, "account-email-confirmation", accountEmailConfirmationPage{Key: key, Integrity: integrity})
}

func (p *portal) confirmAccountProfileEmail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Email confirmation requires HTTPS", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid email confirmation form", http.StatusBadRequest)
		return
	}
	key := r.PostForm.Get("key")
	now := time.Now()
	session, _ := p.sessions.get(sessionToken(r), now)
	if session.accountID <= 0 {
		p.resumeAccountEmailConfirmationAfterLogin(w, r, key)
		return
	}

	id := p.secondaryEmailConfirmationID(key, now)
	verified, user, err := p.applySecondaryEmailVerification(r.Context(), session, id, true)
	result := "verified"
	switch {
	case verifiedEmailConflict(err):
		result = "taken"
	case err != nil:
		readError(w, r, "confirm account email", err)
		return
	case user == nil:
		p.resumeAccountEmailConfirmationAfterLogin(w, r, key)
		return
	case !verified:
		result = "invalid"
	}
	if key != "" && pendingAccountEmailConfirmationKey(r) == key {
		http.SetCookie(w, p.accountEmailConfirmationCookie("", -1))
	}
	redirectAfterAccountEmailConfirmation(w, r, result)
}

func (p *portal) resumeAccountEmailConfirmationAfterLogin(w http.ResponseWriter, r *http.Request, key string) {
	if key != "" && len(key) <= maxAccountEmailConfirmationKeyLength {
		encoded := base64.RawURLEncoding.EncodeToString([]byte(key))
		http.SetCookie(w, p.accountEmailConfirmationCookie(encoded, 600))
	}
	http.Redirect(w, r, resumeEmailConfirmationLogin, http.StatusSeeOther)
}

func pendingAccountEmailConfirmationKey(r *http.Request) string {
	cookie, err := r.Cookie(accountEmailConfirmationCookieName)
	if err != nil || len(cookie.Value) > base64.RawURLEncoding.EncodedLen(maxAccountEmailConfirmationKeyLength) {
		return ""
	}
	value, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return ""
	}
	return string(value)
}

func (p *portal) accountEmailConfirmationCookie(value string, maxAge int) *http.Cookie {
	cookie := p.browserCookie(value, maxAge)
	cookie.Name = accountEmailConfirmationCookieName
	cookie.Path = accountProfileEmailConfirmationPath
	return cookie
}

func redirectAfterAccountEmailConfirmation(w http.ResponseWriter, r *http.Request, result string) {
	http.Redirect(w, r, accountProfilePortalPath+"?email-confirmation="+result+"#profile-email-heading", http.StatusSeeOther)
}

func serveAccountEmailConfirmationScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountEmailConfirmationScript)
}
