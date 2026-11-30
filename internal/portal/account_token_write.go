package portal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const accountTokenWriteSessionSQL = `
WITH current_account AS (
	SELECT u.id FROM users_user u
	WHERE u.id = $1 AND u.is_active AND sha256(convert_to(u.password, 'UTF8')) = $2
		AND NOT EXISTS (SELECT 1 FROM mfa_authenticator m WHERE m.user_id = u.id)
)`

const accountTokenCreateSQL = accountTokenWriteSessionSQL + `,
inserted AS (
	INSERT INTO api_tokens_apitoken (user_id, token, label, scopes, created)
	SELECT id, $3, $4, $5, clock_timestamp()
	FROM current_account
	RETURNING id, created
)
SELECT t.id, ` + glitchTipAccountTokenDateSQL + ` FROM inserted t`

const accountTokenRevokeSQL = accountTokenWriteSessionSQL + `,
removed AS (
	DELETE FROM api_tokens_apitoken AS t
	USING current_account AS a
	WHERE t.user_id = a.id AND t.id = $3
	RETURNING t.id
)
SELECT EXISTS (SELECT 1 FROM current_account), EXISTS (SELECT 1 FROM removed)`

type accountTokenDocument struct {
	ID      int64    `json:"id"`
	Label   string   `json:"label"`
	Created string   `json:"created"`
	Scopes  []string `json:"scopes"`
	Token   string   `json:"token"`
}

func (p *portal) createAccountToken(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeGlitchTipAPIError(w, http.StatusUnsupportedMediaType, "Expected application/json.")
		return
	}

	var label string
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	if fields == nil {
		writeAccountTokenValidation(w, "msg", "Expected a JSON object.")
		return
	}
	if value, ok := fields["label"]; ok && (json.Unmarshal(value, &label) != nil ||
		!validGlitchTipAPIText(label, 255)) {
		writeAccountTokenValidation(w, "msg", "Label must contain at most 255 valid characters.")
		return
	}
	mask, valid := readAccountTokenScopes(fields["scopes"])
	if !valid {
		writeAccountTokenValidation(w, "scopes", "Invalid scope")
		return
	}

	record, err := p.issueAccountToken(r.Context(), session, label, mask)
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "account token creation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(record)
}

func (p *portal) issueAccountToken(ctx context.Context, session browserSession, label string, mask int64) (accountTokenDocument, error) {
	var secret [32]byte
	rand.Read(secret[:])
	record := accountTokenDocument{Label: label, Token: hex.EncodeToString(secret[:])}
	record.Scopes = make([]string, 0)
	for index, name := range glitchTipAccountTokenScopes {
		if mask&(1<<index) != 0 {
			record.Scopes = append(record.Scopes, name)
		}
	}
	err := p.db.QueryRow(ctx, accountTokenCreateSQL, session.accountID,
		session.passwordVersion[:], record.Token, record.Label, mask).Scan(&record.ID, &record.Created)
	return record, err
}

func (p *portal) revokeAccountToken(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	tokenID, err := strconv.ParseInt(r.PathValue("token"), 10, 64)
	if err != nil {
		writeAccountTokenValidation(w, "msg", "Expected an integer token ID.")
		return
	}
	authenticated, removed, err := p.removeAccountToken(r.Context(), session, tokenID)
	if err != nil {
		slog.ErrorContext(r.Context(), "account token revocation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !removed:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (p *portal) removeAccountToken(ctx context.Context, session browserSession, tokenID int64) (authenticated, removed bool, err error) {
	err = p.db.QueryRow(ctx, accountTokenRevokeSQL, session.accountID,
		session.passwordVersion[:], tokenID).Scan(&authenticated, &removed)
	return authenticated, removed, err
}

func readAccountTokenScopes(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	if raw[0] != '[' {
		mask := int64(-1)
		err := json.Unmarshal(raw, &mask)
		return mask, err == nil && mask >= 0 && mask < 1<<len(glitchTipAccountTokenScopes)
	}
	var scopes []string
	if json.Unmarshal(raw, &scopes) != nil {
		return 0, false
	}
	return accountTokenScopeMask(scopes)
}

func accountTokenScopeMask(scopes []string) (int64, bool) {
	var mask int64
	for _, scope := range scopes {
		index := slices.Index(glitchTipAccountTokenScopes, scope)
		if index < 0 {
			return 0, false
		}
		mask |= 1 << index
	}
	return mask, true
}

func writeAccountTokenValidation(w http.ResponseWriter, field, detail string) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string][]map[string]string{"detail": {{field: detail}}})
}
