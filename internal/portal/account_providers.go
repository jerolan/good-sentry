package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Select the public provider fields for this session only. Neither the
// application secret nor the full identity claims belong in the response.
const accountProvidersSQL = sharedAccountSessionSQL + `
SELECT COALESCE((
 SELECT jsonb_agg(jsonb_build_object(
   'uid', s.uid,
   'display', COALESCE(NULLIF(s.extra_data #>> '{userinfo,preferred_username}', ''),
                       NULLIF(s.extra_data #>> '{userinfo,email}', ''),
                       NULLIF(s.extra_data #>> '{id_token,email}', ''), s.uid),
   'provider', jsonb_build_object(
     'id', a.provider_id, 'name', a.name, 'client_id', a.client_id,
     'flows', jsonb_build_array('provider_redirect','provider_token'),
     'openid_configuration_url', regexp_replace(rtrim(a.settings->>'server_url','/'),
        '/[.]well-known/openid-configuration$', '') || '/.well-known/openid-configuration'
   )) ORDER BY s.id)
 FROM socialaccount_socialaccount s
 JOIN socialaccount_socialapp a ON a.provider_id=s.provider AND a.provider='openid_connect'
 WHERE s.user_id=actor.id
), '[]'::jsonb) FROM current_account actor`

func (p *portal) accountProviders(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var data json.RawMessage
	err := p.db.QueryRow(r.Context(), accountProvidersSQL, session.accountID, session.passwordVersion[:]).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read connected providers", err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusOK, "data": data})
}
