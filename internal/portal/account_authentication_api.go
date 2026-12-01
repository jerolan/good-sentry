package portal

import (
	"encoding/json"
	"net/http"
)

type accountFieldError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Param   string `json:"param"`
}

func writeAccountFieldErrors(w http.ResponseWriter, issues ...accountFieldError) {
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusBadRequest, "errors": issues})
}

func writeAccountAuthentication(w http.ResponseWriter, user json.RawMessage, session browserSession) {
	if user == nil {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": user,
			"methods": []map[string]any{
				{"method": "password", "at": session.expires.Add(-browserSessionTTL).Unix()},
			},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}

func writeAccountUnauthenticated(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"data":   map[string]any{"flows": []map[string]string{{"id": "login"}}},
		"meta":   map[string]bool{"is_authenticated": false},
	})
}

const accountAuthenticationUserSQL = `jsonb_build_object(
	'id', u.id::text, 'display', u.email, 'email', u.email, 'has_usable_password', left(u.password, 1) <> '!'
)`
