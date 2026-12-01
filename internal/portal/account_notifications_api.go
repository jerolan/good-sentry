package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const accountNotificationDefaultPath = "/api/0/users/{user}/notifications/{$}"

const readAccountNotificationDefaultSQL = sharedAccountAPIAuthSQL + `
SELECT u.subscribe_by_default FROM authenticated a JOIN users_user u ON u.id = a.id`

const updateAccountNotificationDefaultSQL = sharedAccountAPIAuthSQL + `
UPDATE users_user u SET subscribe_by_default = $4
FROM authenticated a WHERE u.id = a.id
RETURNING u.subscribe_by_default`

type accountNotificationDefault struct {
	SubscribeByDefault bool `json:"subscribeByDefault"`
}

type notificationInputError struct {
	status   int
	Type     string   `json:"type"`
	Location []string `json:"loc"`
	Message  string   `json:"msg"`
}

func (p *portal) accountNotificationDefaultAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	_, validTarget := accountProfileTarget(r.PathValue("user"))
	var change *bool
	var issue *notificationInputError
	if r.Method == http.MethodPut {
		var preference bool
		preference, issue = readAccountNotificationDefault(w, r)
		if validTarget && issue == nil {
			change = &preference
		}
	}
	document, err := p.accountNotificationDefault(r.Context(), session, bearer, change)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case err != nil:
		slog.ErrorContext(r.Context(), "account notification default database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case issue != nil && issue.status == http.StatusBadRequest:
		writeGlitchTipAPIError(w, issue.status, issue.Message)
	case issue != nil:
		w.WriteHeader(issue.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"detail": []notificationInputError{*issue}})
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}

func (p *portal) accountNotificationDefault(ctx context.Context, session browserSession, bearer string, change *bool) (accountNotificationDefault, error) {
	query := readAccountNotificationDefaultSQL
	args := []any{session.accountID, session.passwordVersion[:], bearer}
	if change != nil {
		query = updateAccountNotificationDefaultSQL
		args = append(args, *change)
	}
	var document accountNotificationDefault
	err := p.db.QueryRow(ctx, query, args...).Scan(&document.SubscribeByDefault)
	return document, err
}

func readAccountNotificationDefault(w http.ResponseWriter, r *http.Request) (bool, *notificationInputError) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || len(body) > 0 && !json.Valid(body) {
		return false, &notificationInputError{status: http.StatusBadRequest, Message: "Cannot parse request body"}
	}
	if len(body) == 0 {
		return false, &notificationInputError{
			status: http.StatusUnprocessableEntity, Type: "missing", Location: []string{"body", "payload"}, Message: "Field required",
		}
	}
	data := bytes.TrimSpace(body)
	if data[0] != '{' {
		// The pinned model uses its default when a valid JSON body supplies no fields.
		return true, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false, &notificationInputError{status: http.StatusBadRequest, Message: "Cannot parse request body"}
	}
	raw, present := fields["subscribeByDefault"]
	if !present {
		raw, present = fields["subscribe_by_default"]
	}
	if !present {
		return true, nil
	}

	value := string(raw)
	kind := "bool_type"
	message := "Input should be a valid boolean"
	switch raw[0] {
	case '"':
		if json.Unmarshal(raw, &value) == nil {
			if result, valid := parseGlitchTipBoolean(value); valid {
				return result, nil
			}
		}
		kind, message = "bool_parsing", "Input should be a valid boolean, unable to interpret input"
	case 't', 'f':
		return value == "true", nil
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		if number, err := strconv.ParseFloat(value, 64); err == nil && (number == 0 || number == 1) {
			return number == 1, nil
		}
		kind, message = "bool_parsing", "Input should be a valid boolean, unable to interpret input"
	}
	return false, &notificationInputError{
		status: http.StatusUnprocessableEntity, Type: kind,
		Location: []string{"body", "payload", "subscribeByDefault"}, Message: message,
	}
}
