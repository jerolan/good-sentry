package portal

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type accountTokenForm struct {
	Label       string
	LabelError  string
	ScopesError string
	Scopes      []accountTokenScopeChoice
}

type accountTokenScopeChoice struct {
	Name     string
	Selected bool
}

func (p *portal) accountTokenCreateForm(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	var form accountTokenForm
	var mask int64
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid token form", http.StatusBadRequest)
			return
		}
		form.Label = r.PostForm.Get("label")
		if form.Label == "" {
			form.LabelError = "Enter a label for the token."
		} else if !validGlitchTipAPIText(form.Label, 255) {
			form.LabelError = "Use at most 255 valid characters for the label."
		}
		var valid bool
		mask, valid = accountTokenScopeMask(r.PostForm["scope"])
		switch {
		case !valid:
			form.ScopesError = "Select valid scopes."
		case mask == 0:
			form.ScopesError = "Select at least one scope."
		}
		if form.LabelError == "" && form.ScopesError == "" {
			_, err := p.issueAccountToken(r.Context(), session, form.Label, mask)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				http.Error(w, "Account sign-in required", http.StatusUnauthorized)
			case err != nil:
				readError(w, r, "create account token", err)
			default:
				http.Redirect(w, r, accountTokenPortalPath, http.StatusSeeOther)
			}
			return
		}
	}

	for index, scope := range glitchTipAccountTokenScopes {
		form.Scopes = append(form.Scopes, accountTokenScopeChoice{Name: scope, Selected: mask&(1<<index) != 0})
	}
	status := http.StatusOK
	if form.LabelError != "" || form.ScopesError != "" {
		status = http.StatusUnprocessableEntity
	}
	renderStatus(w, status, "account-tokens", accountTokenPortalPage{
		Form: &form, Integrity: setPortalScriptPolicy(w, accountTokenActionsScript),
	})
}
