package portal

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountMFAProfilePath = accountProfilePortalPath + "/multi-factor-auth"

//go:embed templates/account-recovery-actions.js
var accountRecoveryActionsScript []byte

//go:embed templates/account-security-key-removal.js
var accountSecurityKeyRemovalScript []byte

//go:embed templates/account-security-key-setup.js
var accountSecurityKeySetupScript []byte

//go:embed templates/account-totp-setup.js
var accountTOTPSetupScript []byte

const accountMFAProfileSQL = sharedAccountSessionSQL + `
SELECT ` + accountAuthenticatorMetadataSQL + `, EXISTS (
	SELECT 1 FROM account_emailaddress e WHERE e.user_id = a.id AND e."primary" AND e.verified
), ` + accountAddressesVerifiedSQL + `
FROM current_account a`

type accountAuthenticatorMetadata struct {
	ID        int64    `json:"id"`
	Type      string   `json:"type"`
	Name      string   `json:"name"`
	LastUsed  *float64 `json:"last_used_at"`
	Total     int      `json:"total_code_count"`
	Remaining int      `json:"unused_code_count"`
}

type accountSecurityKey struct {
	ID       int64
	Name     string
	LastUsed time.Time
}

type accountMFAProfileData struct {
	AppEnabled                bool
	PrimaryEmailVerified      bool
	AddressesVerified         bool
	BackupCodes               *accountAuthenticatorMetadata
	SecurityKeys              []accountSecurityKey
	RecoveryScriptIntegrity   string
	SetupScriptIntegrity      string
	KeySetupScriptIntegrity   string
	KeyRemovalScriptIntegrity string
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
		Scan(&catalog, &page.PrimaryEmailVerified, &page.AddressesVerified)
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
			key := accountSecurityKey{ID: row.ID, Name: row.Name}
			if row.LastUsed != nil {
				key.LastUsed = time.Unix(int64(*row.LastUsed), 0).UTC()
			}
			page.SecurityKeys = append(page.SecurityKeys, key)
		}
	}
	var hashes []string
	if page.AppEnabled {
		page.RecoveryScriptIntegrity = portalScriptIntegrity(accountRecoveryActionsScript)
		hashes = append(hashes, page.RecoveryScriptIntegrity)
		if page.AddressesVerified {
			page.KeySetupScriptIntegrity = portalScriptIntegrity(accountSecurityKeySetupScript)
			hashes = append(hashes, page.KeySetupScriptIntegrity)
		}
	} else if page.PrimaryEmailVerified {
		page.SetupScriptIntegrity = portalScriptIntegrity(accountTOTPSetupScript)
		hashes = append(hashes, page.SetupScriptIntegrity)
	}
	if len(page.SecurityKeys) > 1 || (page.AppEnabled && len(page.SecurityKeys) > 0) {
		page.KeyRemovalScriptIntegrity = portalScriptIntegrity(accountSecurityKeyRemovalScript)
		hashes = append(hashes, page.KeyRemovalScriptIntegrity)
	}
	if len(hashes) > 0 {
		policy := portalContentSecurityPolicy + "; script-src '" + strings.Join(hashes, "' '") + "'; connect-src 'self'"
		if page.SetupScriptIntegrity != "" {
			policy += "; img-src data:"
		}
		w.Header().Set("Content-Security-Policy", policy)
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

func serveAccountSecurityKeySetupScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountSecurityKeySetupScript)
}

func serveAccountSecurityKeyRemovalScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountSecurityKeyRemovalScript)
}
