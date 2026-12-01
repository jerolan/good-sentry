package portal

import (
	"net/http"
	"unicode/utf8"
)

const accountProfilePortalPath = "/profile"

const updateAccountProfileNameSQL = sharedAccountSessionSQL + `
UPDATE users_user AS u SET name = $3
FROM current_account a WHERE u.id = a.id`

type accountProfilePageData struct {
	Name  string
	Error string
	Saved bool
}

func (p *portal) accountProfilePage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		var page accountProfilePageData
		err := p.db.QueryRow(r.Context(), `SELECT name FROM users_user WHERE id = $1`,
			session.accountID).Scan(&page.Name)
		if err != nil {
			readError(w, r, "read profile name", err)
			return
		}
		page.Saved = r.URL.Query().Get("saved") == "name"
		render(w, "account-profile", page)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid profile form", http.StatusBadRequest)
		return
	}
	name := r.PostForm.Get("name")
	if !r.PostForm.Has("name") || !utf8.ValidString(name) || !validGlitchTipAPIText(name, 255) {
		renderStatus(w, http.StatusUnprocessableEntity, "account-profile", accountProfilePageData{
			Name: name, Error: "Use at most 255 valid characters for the name.",
		})
		return
	}
	result, err := p.db.Exec(r.Context(), updateAccountProfileNameSQL, session.accountID,
		session.passwordVersion[:], name)
	if err != nil {
		readError(w, r, "save profile name", err)
		return
	}
	if result.RowsAffected() == 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, accountProfilePortalPath+"?saved=name", http.StatusSeeOther)
}
