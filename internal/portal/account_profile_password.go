package portal

import "net/http"

const accountProfilePasswordPath = accountProfilePortalPath + "/password"

type profilePasswordErrors struct {
	Current      []string
	Replacement  []string
	Confirmation []string
	Form         string
}

func (p *portal) changeAccountProfilePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	result := p.applyAccountPasswordChange(w, r, func() accountPasswordChangeInput {
		return readAccountProfilePassword(w, r)
	})
	switch result.status {
	case http.StatusOK:
		if result.user == nil {
			http.Redirect(w, r, "/login?password=changed", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, accountProfilePortalPath+"?saved=password#profile-password-heading", http.StatusSeeOther)
	case http.StatusBadRequest:
		var fields profilePasswordErrors
		for _, issue := range result.issues {
			switch issue.Param {
			case "current_password":
				fields.Current = append(fields.Current, issue.Message)
			case "new_password":
				fields.Replacement = append(fields.Replacement, issue.Message)
			case "new_password2":
				fields.Confirmation = append(fields.Confirmation, issue.Message)
			default:
				fields.Form = issue.Message
			}
		}
		p.renderAccountProfilePage(w, r, result.session.accountID, result.status, accountProfilePageData{PasswordErrors: fields})
	case http.StatusTooManyRequests:
		p.renderAccountProfilePage(w, r, result.session.accountID, result.status, accountProfilePageData{
			PasswordErrors: profilePasswordErrors{Form: "Try changing your password again shortly."},
		})
	case http.StatusUnauthorized:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
	case http.StatusForbidden:
		http.Error(w, "Password change requires HTTPS", http.StatusForbidden)
	default:
		http.Error(w, "Could not change password", http.StatusInternalServerError)
	}
}

func readAccountProfilePassword(w http.ResponseWriter, r *http.Request) accountPasswordChangeInput {
	r.Body = http.MaxBytesReader(w, r.Body, 9*maxBrowserPasswordBytes+128)
	if err := r.ParseForm(); err != nil {
		return accountPasswordChangeInput{formError: &accountFieldError{Message: "Enter your password details again."}}
	}
	replacement := r.PostForm.Get("new_password")
	confirmation := r.PostForm.Get("new_password2")
	if confirmation == "" {
		return accountPasswordChangeInput{formError: &accountFieldError{
			Code: "required", Message: "Confirm your new password.", Param: "new_password2",
		}}
	}
	if confirmation != replacement {
		return accountPasswordChangeInput{formError: &accountFieldError{
			Code: "password_mismatch", Message: "Your passwords don't match.", Param: "new_password2",
		}}
	}
	return accountPasswordChangeInput{current: r.PostForm.Get("current_password"), replacement: replacement}
}
