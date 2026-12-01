package portal

import (
	_ "embed"
	"net/http"
	"time"
	_ "time/tzdata"
	"unicode/utf8"
)

const accountProfilePortalPath = "/profile"
const accountProfileTimeZonePath = accountProfilePortalPath + "/time-zone"
const defaultAccountTimeZone = "Default (UTC)"

//go:embed templates/account-profile-time-zone.js
var accountProfileTimeZoneScript []byte

const updateAccountProfileNameSQL = sharedAccountSessionSQL + `
UPDATE users_user AS u SET name = $3
FROM current_account a WHERE u.id = a.id`

const updateAccountProfileTimeZoneSQL = sharedAccountSessionSQL + `,
updated AS (
	UPDATE users_user AS u SET options = jsonb_set(
		CASE WHEN jsonb_typeof(u.options) = 'object' THEN u.options ELSE '{}'::jsonb END,
		'{timezone}', to_jsonb($3::text))
	FROM current_account a WHERE u.id = a.id
		AND ($4::boolean OR u.options ->> 'timezone' = $3)
	RETURNING u.id
)
SELECT EXISTS (SELECT 1 FROM current_account), EXISTS (SELECT 1 FROM updated)`

type accountProfilePageData struct {
	Name              string
	NameError         string
	TimeZone          string
	TimeZoneError     string
	StoredTimeZone    string
	Theme             string
	ThemeError        string
	Saved             string
	Integrity         string
	Addresses         []accountEmailAddress
	EmailToRemove     string
	EmailConfirmation string
	NewEmailAddress   string
	EmailAddError     string
	EmailInputInvalid bool
	EmailResendError  string
	PrimaryEmail      string
	CanChangePassword bool
	PasswordErrors    profilePasswordErrors
}

func (p *portal) accountProfilePage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusOK, accountProfilePageData{
			Saved:             r.URL.Query().Get("saved"),
			EmailConfirmation: r.URL.Query().Get("email-confirmation"),
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid profile form", http.StatusBadRequest)
		return
	}
	name := r.PostForm.Get("name")
	if !r.PostForm.Has("name") || !utf8.ValidString(name) || !validGlitchTipAPIText(name, 255) {
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusUnprocessableEntity, accountProfilePageData{
			Name: name, NameError: "Use at most 255 valid characters for the name.",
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

func (p *portal) updateAccountProfileTimeZone(w http.ResponseWriter, r *http.Request) {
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
	zone := r.PostForm.Get("timezone")
	if zone == defaultAccountTimeZone {
		zone = ""
	}
	if !r.PostForm.Has("timezone") || !utf8.ValidString(zone) || !validGlitchTipAPIText(zone, 255) {
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusUnprocessableEntity,
			accountProfilePageData{TimeZone: zone, TimeZoneError: "Select a valid time zone."})
		return
	}
	_, locationErr := time.LoadLocation(zone)
	valid := zone == "" || zone != "Local" && locationErr == nil

	var authenticated, updated bool
	err := p.db.QueryRow(r.Context(), updateAccountProfileTimeZoneSQL, session.accountID,
		session.passwordVersion[:], zone, valid).Scan(&authenticated, &updated)
	switch {
	case err != nil:
		readError(w, r, "save profile time zone", err)
	case !authenticated:
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
	case !updated:
		p.renderAccountProfilePage(w, r, session.accountID, http.StatusUnprocessableEntity,
			accountProfilePageData{TimeZone: zone, TimeZoneError: "Select a valid time zone."})
	default:
		http.Redirect(w, r, accountProfilePortalPath+"?saved=time-zone", http.StatusSeeOther)
	}
}

func (p *portal) renderAccountProfilePage(w http.ResponseWriter, r *http.Request, accountID int64, status int, page accountProfilePageData) {
	var name, zone, theme string
	err := p.db.QueryRow(r.Context(), `
		SELECT name, COALESCE(options ->> 'timezone', ''), `+accountProfileThemeSQL+`, `+accountEmailPortalDocumentSQL+`, left(u.password, 1) <> '!' AND `+accountWithoutMFASQL+`
		FROM users_user u WHERE id = $1`, accountID,
	).Scan(&name, &zone, &theme, &page.Addresses, &page.CanChangePassword)
	if err != nil {
		readError(w, r, "read account profile", err)
		return
	}
	if page.NameError == "" {
		page.Name = name
	}
	if page.TimeZoneError == "" {
		page.TimeZone = zone
	}
	if page.TimeZone == "" {
		page.TimeZone = defaultAccountTimeZone
	}
	page.StoredTimeZone = zone
	page.Theme = usableAccountTheme(theme)
	if len(page.Addresses) > 0 && page.Addresses[0].IsPrimary {
		page.PrimaryEmail = page.Addresses[0].Email
	}
	page.Integrity = setPortalScriptPolicy(w, accountProfileTimeZoneScript)
	renderStatus(w, status, "account-profile", page)
}

func serveAccountProfileTimeZoneScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountProfileTimeZoneScript)
}
