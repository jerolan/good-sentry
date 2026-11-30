package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountProfileDateSQL = `to_char(%[1]s AT TIME ZONE 'UTC',
	CASE WHEN %[1]s = date_trunc('second', %[1]s)
		THEN 'YYYY-MM-DD"T"HH24:MI:SS"Z"'
		ELSE 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'
	END)`

var glitchTipAccountProfileSQL = sharedAccountSessionSQL + fmt.Sprintf(`,
authenticated AS (
	SELECT COALESCE(
		(SELECT t.user_id FROM api_tokens_apitoken t JOIN users_user owner ON owner.id = t.user_id
			WHERE t.token = $3 AND owner.is_active),
		(SELECT id FROM current_account)
	) AS id
)
SELECT jsonb_build_object(
	'id', u.id::text,
	'name', u.name,
	'email', u.email,
	'username', u.email,
	'isActive', u.is_active,
	'isSuperuser', u.is_superuser,
	'hasPasswordAuth', left(u.password, 1) <> '!',
	'lastLogin', %s,
	'dateJoined', %s,
	'chatwootIdentifierHash', NULL,
	'options', jsonb_build_object(
		'timezone', u.options -> 'timezone',
		'stacktraceOrder', COALESCE(u.options -> 'stacktraceOrder', u.options -> 'stacktrace_order'),
		'language', u.options -> 'language',
		'clock24Hours', COALESCE(u.options -> 'clock24Hours', u.options -> 'clock24_hours'),
		'preferredTheme', COALESCE(u.options -> 'preferredTheme', u.options -> 'preferred_theme')
	),
	'identities', COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', s.id,
			'provider', s.provider,
			'uid', s.uid,
			'email', COALESCE(NULLIF(s.extra_data ->> 'email', ''), NULLIF(s.extra_data ->> 'userPrincipalName', ''),
				NULLIF(s.extra_data ->> 'mail', '')),
			'username', s.extra_data ->> 'username',
			'lastLogin', %s,
			'dateJoined', %s
		) ORDER BY s.id)
		FROM socialaccount_socialaccount s WHERE s.user_id = u.id
	), '[]'::jsonb)
)
FROM authenticated a JOIN users_user u ON u.id = a.id`,
	fmt.Sprintf(accountProfileDateSQL, "u.last_login"), fmt.Sprintf(accountProfileDateSQL, "u.created"),
	fmt.Sprintf(accountProfileDateSQL, "s.last_login"), fmt.Sprintf(accountProfileDateSQL, "s.date_joined"))

func (p *portal) accountProfileAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	bearer := glitchTipAPIToken(r)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), glitchTipAccountProfileSQL, session.accountID,
		session.passwordVersion[:], bearer).Scan(&document)
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "account profile database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	// GlitchTip accepts the "me" alias and numeric selectors, and reads the authenticating account in either form.
	if requested := r.PathValue("user"); requested != "me" {
		if _, err := strconv.ParseInt(requested, 10, 64); err != nil {
			writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
			return
		}
	}
	_ = json.NewEncoder(w).Encode(document)
}
