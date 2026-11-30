package portal

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const accountTokenPortalPath = "/profile/auth-tokens"
const accountTokenPortalFormPath = accountTokenPortalPath + "/new"
const accountTokenPortalRevokePath = accountTokenPortalPath + "/{token}/revoke"

//go:embed templates/account-token-actions.js
var accountTokenActionsScript []byte

type accountTokenPortalPage struct {
	Tokens     []accountTokenDocument
	Selected   *accountTokenDocument
	Revocation *accountTokenDocument
	Form       *accountTokenForm
	Previous   string
	Next       string
	Integrity  string
}

func (p *portal) accountTokensPage(w http.ResponseWriter, r *http.Request) {
	accountID := currentAccountID(r.Context())
	if accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid || limit == 0 {
		http.Error(w, "Invalid token list pagination", http.StatusUnprocessableEntity)
		return
	}
	items, previous, next, _, err := p.readAccountTokenPage(r.Context(), accountID, limit, cursor, false)
	if err != nil {
		readError(w, r, "list account tokens", err)
		return
	}
	page := accountTokenPortalPage{
		Tokens:   make([]accountTokenDocument, 0, len(items)),
		Previous: accountTokenPortalLink(previous, limit),
		Next:     accountTokenPortalLink(next, limit),
	}
	for _, item := range items {
		var token accountTokenDocument
		if err := json.Unmarshal(item.Document, &token); err != nil {
			readError(w, r, "read token metadata", err)
			return
		}
		page.Tokens = append(page.Tokens, token)
	}
	render(w, "account-tokens", page)
}

func (p *portal) accountTokenValuePage(w http.ResponseWriter, r *http.Request) {
	accountID := currentAccountID(r.Context())
	if accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	id := positiveID(r.PathValue("token"))
	if id == 0 {
		http.NotFound(w, r)
		return
	}
	token := accountTokenDocument{ID: id}
	err := p.db.QueryRow(r.Context(), `
		SELECT label, token FROM api_tokens_apitoken WHERE user_id = $1 AND id = $2`,
		accountID, id,
	).Scan(&token.Label, &token.Token)
	if err != nil {
		readError(w, r, "read selected account token", err)
		return
	}
	integrity := setAccountTokenScriptPolicy(w)
	render(w, "account-tokens", accountTokenPortalPage{Selected: &token, Integrity: integrity})
}

func (p *portal) accountTokenRevokePage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	id := positiveID(r.PathValue("token"))
	if id == 0 {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		active, removed, err := p.removeAccountToken(r.Context(), session, id)
		switch {
		case err != nil:
			readError(w, r, "revoke account token", err)
		case !active:
			http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		case !removed:
			http.NotFound(w, r)
		default:
			http.Redirect(w, r, accountTokenPortalPath, http.StatusSeeOther)
		}
		return
	}
	token := accountTokenDocument{ID: id}
	err := p.db.QueryRow(r.Context(), `
		SELECT label FROM api_tokens_apitoken WHERE user_id = $1 AND id = $2`,
		session.accountID, id,
	).Scan(&token.Label)
	if err != nil {
		readError(w, r, "read account token for revocation", err)
		return
	}
	render(w, "account-tokens", accountTokenPortalPage{Revocation: &token})
}

func accountTokenPortalLink(cursor *catalogCursor[time.Time], limit int) string {
	if cursor == nil {
		return ""
	}
	query := url.Values{
		"cursor": {catalogCursorValue(cursor, formatCatalogTime)},
		"limit":  {strconv.Itoa(limit)},
	}
	return accountTokenPortalPath + "?" + query.Encode()
}

func setAccountTokenScriptPolicy(w http.ResponseWriter) string {
	digest := sha256.Sum256(accountTokenActionsScript)
	integrity := "sha256-" + base64.StdEncoding.EncodeToString(digest[:])
	w.Header().Set("Content-Security-Policy", portalContentSecurityPolicy+"; script-src '"+integrity+"'")
	return integrity
}

func serveAccountTokenActionsScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(accountTokenActionsScript)
}
