package portal

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountAuthenticatorsPath = "/_allauth/browser/v1/account/authenticators"

// The pinned release has ten generated recovery slots. Historical migrated
// rows track remaining slots by array length. Only metadata leaves this query.
const accountAuthenticatorCommonSQL = `jsonb_build_object(
	'type', m.type,
	'created_at', EXTRACT(EPOCH FROM m.created_at),
	'last_used_at', EXTRACT(EPOCH FROM m.last_used_at)
)`

const accountSecurityKeyMetadataSQL = `jsonb_build_object(
		'id', m.id,
		'name', CASE WHEN jsonb_typeof(m.data->'name') = 'string' THEN m.data->'name' END
	) || CASE WHEN jsonb_typeof(m.data#>'{credential,clientExtensionResults,credProps,rk}') = 'boolean'
		THEN jsonb_build_object('is_passwordless', m.data#>'{credential,clientExtensionResults,credProps,rk}')
		ELSE '{}'::jsonb
	END`

const accountAuthenticatorMetadataSQL = `COALESCE((
	SELECT jsonb_agg(` + accountAuthenticatorCommonSQL + ` || CASE m.type
		WHEN 'recovery_codes' THEN
			CASE WHEN jsonb_typeof(m.data->'migrated_codes') = 'array' THEN
				jsonb_build_object(
					'total_code_count', jsonb_array_length(m.data->'migrated_codes'),
					'unused_code_count', jsonb_array_length(m.data->'migrated_codes')
				)
			ELSE
				jsonb_build_object(
					'total_code_count', 10,
					'unused_code_count', 10 - bit_count(
						mod(CASE WHEN jsonb_typeof(m.data->'used_mask') = 'number'
							THEN (m.data->>'used_mask')::numeric ELSE 0 END, 1024)::bigint::bit(10)
					)
				)
			END
		WHEN 'webauthn' THEN
			` + accountSecurityKeyMetadataSQL + `
		ELSE '{}'::jsonb
	END ORDER BY m.id)
	FROM mfa_authenticator m WHERE m.user_id = a.id AND m.type IN ('totp', 'recovery_codes', 'webauthn')
), '[]'::jsonb)`

const accountAuthenticatorsSQL = sharedAccountSessionSQL + `
SELECT ` + accountAuthenticatorMetadataSQL + ` FROM current_account a`

func (p *portal) accountAuthenticators(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}

	var catalog json.RawMessage
	err := p.db.QueryRow(r.Context(), accountAuthenticatorsSQL, session.accountID, session.passwordVersion[:]).Scan(&catalog)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "read account authenticator metadata failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Could not read authenticators")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusOK, "data": catalog})
}
