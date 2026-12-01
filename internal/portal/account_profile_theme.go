package portal

import (
	"bytes"
	_ "embed"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountProfileThemePath = accountProfilePortalPath + "/theme"

const accountProfileThemeSQL = `COALESCE(
	CASE WHEN u.options ? 'preferredTheme' THEN u.options ->> 'preferredTheme'
		ELSE u.options ->> 'preferred_theme'
	END, 'system')`

const updateAccountProfileThemeSQL = sharedAccountSessionSQL + `
UPDATE users_user AS u SET options = jsonb_set(
	(CASE WHEN jsonb_typeof(u.options) = 'object' THEN u.options ELSE '{}'::jsonb END) - 'preferredTheme',
	'{preferred_theme}', to_jsonb($3::text))
FROM current_account a WHERE u.id = a.id`

const readAccountProfileThemeSQL = sharedAccountSessionSQL + `
SELECT ` + accountProfileThemeSQL + `
FROM current_account a JOIN users_user u ON u.id = a.id`

//go:embed templates/app-dark.css
var darkPalette []byte

var darkStylesheet = bytes.Join([][]byte{stylesheet, darkPalette}, []byte("\n"))
var systemStylesheet = bytes.Join([][]byte{
	stylesheet, []byte("@media (prefers-color-scheme: dark) {"), darkPalette, []byte("}"),
}, []byte("\n"))

func usableAccountTheme(theme string) string {
	switch theme {
	case "light", "dark":
		return theme
	default:
		return "system"
	}
}

func (p *portal) updateAccountProfileTheme(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid profile form", http.StatusBadRequest)
		return
	}
	theme := r.PostForm.Get("theme")
	if usableAccountTheme(theme) != theme {
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusUnprocessableEntity,
			accountProfilePageData{ThemeError: "Select System, Light or Dark."})
		return
	}
	result, err := p.db.Exec(r.Context(), updateAccountProfileThemeSQL, session.accountID,
		session.passwordVersion[:], theme)
	if err != nil {
		readError(w, r, "save profile theme", err)
		return
	}
	if result.RowsAffected() == 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, accountProfilePortalPath, http.StatusSeeOther)
}

func (p *portal) appStylesheet(w http.ResponseWriter, r *http.Request) {
	contents := stylesheet
	if p.sharedAccounts != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Cookie")
		session, _ := p.sessions.get(sessionToken(r), time.Now())
		if session.accountID > 0 {
			var theme string
			err := p.db.QueryRow(r.Context(), readAccountProfileThemeSQL, session.accountID,
				session.passwordVersion[:]).Scan(&theme)
			if err == nil {
				switch usableAccountTheme(theme) {
				case "dark":
					contents = darkStylesheet
				case "system":
					contents = systemStylesheet
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				slog.ErrorContext(r.Context(), "account theme database read failed")
			}
		}
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	http.ServeContent(w, r, "app.css", time.Time{}, bytes.NewReader(contents))
}
