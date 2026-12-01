package portal

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountMFAProfilePath = accountProfilePortalPath + "/multi-factor-auth"

//go:embed templates/account-recovery-actions.js
var accountRecoveryActionsScript []byte

//go:embed templates/account-totp-setup.js
var accountTOTPSetupScript []byte

const accountMFAProfileSQL = sharedAccountSessionSQL + `
SELECT ` + accountAuthenticatorMetadataSQL + `, EXISTS (
	SELECT 1 FROM account_emailaddress e WHERE e.user_id = a.id AND e."primary" AND e.verified
)
FROM current_account a`

type accountAuthenticatorMetadata struct {
	Type      string   `json:"type"`
	Name      string   `json:"name"`
	LastUsed  *float64 `json:"last_used_at"`
	Total     int      `json:"total_code_count"`
	Remaining int      `json:"unused_code_count"`
}

type accountSecurityKey struct {
	Name     string
	LastUsed time.Time
}

type accountMFAProfileData struct {
	AppEnabled              bool
	PrimaryEmailVerified    bool
	BackupCodes             *accountAuthenticatorMetadata
	SecurityKeys            []accountSecurityKey
	RecoveryScriptIntegrity string
	SetupScriptIntegrity    string
}

func (p *portal) accountMFAProfile(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}

	var page accountMFAProfileData
	var catalog json.RawMessage
	err := p.db.QueryRow(r.Context(), accountMFAProfileSQL, session.accountID, session.passwordVersion[:]).
		Scan(&catalog, &page.PrimaryEmailVerified)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read account MFA settings", err)
		return
	}
	var rows []accountAuthenticatorMetadata
	if err := json.Unmarshal(catalog, &rows); err != nil {
		readError(w, r, "read account MFA metadata", err)
		return
	}

	for _, row := range rows {
		switch row.Type {
		case "totp":
			page.AppEnabled = true
		case "recovery_codes":
			page.BackupCodes = &row
		case "webauthn":
			key := accountSecurityKey{Name: row.Name}
			if row.LastUsed != nil {
				key.LastUsed = time.Unix(int64(*row.LastUsed), 0).UTC()
			}
			page.SecurityKeys = append(page.SecurityKeys, key)
		}
	}
	const csp = "Content-Security-Policy"
	if page.AppEnabled {
		page.RecoveryScriptIntegrity = setPortalScriptPolicy(w, accountRecoveryActionsScript)
		w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	} else if page.PrimaryEmailVerified {
		page.SetupScriptIntegrity = setPortalScriptPolicy(w, accountTOTPSetupScript)
		w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'; img-src data:")
	}
	render(w, "account-mfa-profile", page)
}

func serveAccountRecoveryActionsScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountRecoveryActionsScript)
}

func serveAccountTOTPSetupScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountTOTPSetupScript)
}
