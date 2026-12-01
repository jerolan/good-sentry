package portal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const primaryEmailAccountSQL = sharedAccountAPIAuthSQL + `,
locked_account AS (
	SELECT u.id FROM users_user u JOIN authenticated a ON a.id = u.id
	WHERE $4::boolean AND ($5::bigint IS NULL OR u.id = $5)
	FOR NO KEY UPDATE OF u
)
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	COALESCE((SELECT id FROM locked_account), 0)`

func (p *portal) setPrimaryAccountEmailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	target, validTarget := accountProfileTarget(r.PathValue("user"))
	email, validEmail := readAccountEmail(readGlitchTipAPIFields(w, r, 16<<10))
	authenticated, promoted, err := p.promotePrimaryEmail(r.Context(), session, bearer, target, validTarget && validEmail, email)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account primary email update failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case !validEmail:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a valid email address.")
	case !promoted:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_ = json.NewEncoder(w).Encode(accountEmailAddress{Email: email, IsPrimary: true, IsVerified: true})
	}
}

func (p *portal) promotePrimaryEmail(ctx context.Context, session browserSession, bearer string, target *int64, valid bool, email string) (bool, bool, error) {
	var authenticated, promoted bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		// Serialize promotions for this account before checking and locking the address.
		var accountID int64
		err := tx.QueryRow(ctx, primaryEmailAccountSQL, session.accountID, session.passwordVersion[:],
			bearer, valid, target).Scan(&authenticated, &accountID)
		if err != nil || accountID == 0 {
			return err
		}

		var addressID int64
		var alreadyPrimary bool
		err = tx.QueryRow(ctx, `
			SELECT id, "primary" FROM account_emailaddress
			WHERE user_id = $1 AND email = $2 AND verified
			FOR UPDATE`, accountID, email).Scan(&addressID, &alreadyPrimary)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !alreadyPrimary {
			if _, err := tx.Exec(ctx, `
				UPDATE account_emailaddress SET "primary" = false
				WHERE user_id = $1 AND "primary"`, accountID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE account_emailaddress SET "primary" = true
				WHERE id = $1 AND user_id = $2`, addressID, accountID); err != nil {
				return err
			}
		}
		promoted = true
		return nil
	})
	return authenticated, promoted, err
}
