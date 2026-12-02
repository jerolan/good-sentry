package portal

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const organizationInvitePath = "/api/0/accept/{member}/{token}/{$}"
const organizationInviteMaxAge = 15 * 24 * time.Hour

var errOrganizationInviteSession = errors.New("organization invitation session unavailable")
var errOrganizationInviteRecipient = errors.New("organization invitation recipient does not match")
var errOrganizationInviteAlreadyMember = errors.New("organization invitation account already joined")

const organizationInviteMemberSQL = `
FROM organizations_ext_organizationuser member
JOIN organizations_ext_organization o ON o.id = member.organization_id AND NOT o.is_deleted
`

var organizationInviteDocumentSQL = `
SELECT ` + organizationMemberDocumentSQL + ` || jsonb_build_object('organization', ` + organizationCatalogDocumentSQL + `)
` + organizationInviteMemberSQL + organizationMemberDocumentJoinsSQL + `
WHERE member.id = $1
`

const lockOrganizationInviteSQL = `
SELECT COALESCE(member.email COLLATE case_insensitive = $2, false)
` + organizationInviteMemberSQL + `
WHERE member.id = $1 AND member.user_id IS NULL
FOR UPDATE OF member FOR SHARE OF o
`

type organizationInviteResponse struct {
	AcceptInvite bool            `json:"acceptInvite"`
	OrgUser      json.RawMessage `json:"orgUser"`
}

func (p *portal) organizationInviteTransportAllowed(w http.ResponseWriter, r *http.Request) bool {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Organization invitations require HTTPS")
		return false
	}
	return true
}

func (p *portal) validOrganizationInviteToken(id int64, token string, now time.Time) bool {
	issued, actual, parsed := parseDjangoAccountToken(token)
	current := now.Unix() - djangoAccountTokenEpoch.Unix()
	if id <= 0 || !parsed || p.djangoTokenKey == nil ||
		issued > current || current-issued > int64(organizationInviteMaxAge/time.Second) {
		return false
	}
	expected := p.djangoAccountTokenSignature(strconv.FormatInt(id, 10) + strconv.FormatInt(issued, 10))
	return hmac.Equal(expected[:], []byte(actual))
}

func (p *portal) organizationInviteMember(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id := positiveID(r.PathValue("member"))
	if !p.validOrganizationInviteToken(id, r.PathValue("token"), time.Now()) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Invalid invite token")
		return 0, false
	}
	return id, true
}

func (p *portal) inspectOrganizationInvite(w http.ResponseWriter, r *http.Request) {
	if !p.organizationInviteTransportAllowed(w, r) {
		return
	}
	memberID, valid := p.organizationInviteMember(w, r)
	if !valid {
		return
	}
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), organizationInviteDocumentSQL+" AND member.user_id IS NULL", memberID).Scan(&document)
	writeOrganizationInviteResponse(w, r, false, document, err)
}

func (p *portal) acceptOrganizationInvite(w http.ResponseWriter, r *http.Request) {
	if !p.organizationInviteTransportAllowed(w, r) {
		return
	}
	session, _ := p.accountAPICredentials(r)
	if session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	memberID, valid := p.organizationInviteMember(w, r)
	if !valid {
		return
	}

	fields := readGlitchTipAPIFields(w, r, 16<<10)
	var accept *bool
	if json.Unmarshal(fields["acceptInvite"], &accept) != nil || accept == nil {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "acceptInvite must be a boolean.")
		return
	}
	document, err := p.applyOrganizationInvite(r.Context(), session, memberID, *accept)
	writeOrganizationInviteResponse(w, r, *accept, document, err)
}

func (p *portal) applyOrganizationInvite(ctx context.Context, session browserSession, memberID int64, accept bool) (json.RawMessage, error) {
	var document json.RawMessage
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var email string
		err := tx.QueryRow(ctx, sharedAccountSessionSQL+`
SELECT u.email FROM current_account a JOIN users_user u ON u.id = a.id FOR SHARE OF u`,
			session.accountID, session.passwordVersion[:]).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return errOrganizationInviteSession
		}
		if err != nil {
			return err
		}

		var intendedRecipient bool
		if err := tx.QueryRow(ctx, lockOrganizationInviteSQL, memberID, email).Scan(&intendedRecipient); err != nil {
			return err
		}
		if !intendedRecipient {
			return errOrganizationInviteRecipient
		}
		if accept {
			_, err := tx.Exec(ctx, `
UPDATE organizations_ext_organizationuser
SET user_id = $2, email = NULL, modified = statement_timestamp()
WHERE id = $1`, memberID, session.accountID)
			var constraint *pgconn.PgError
			if errors.As(err, &constraint) && constraint.Code == "23505" {
				return errOrganizationInviteAlreadyMember
			}
			if err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, organizationInviteDocumentSQL, memberID).Scan(&document)
	})
	return document, err
}

func writeOrganizationInviteResponse(w http.ResponseWriter, r *http.Request, accepted bool, document json.RawMessage, err error) {
	switch {
	case errors.Is(err, errOrganizationInviteSession):
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case errors.Is(err, pgx.ErrNoRows):
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case errors.Is(err, errOrganizationInviteRecipient):
		writeGlitchTipAPIError(w, http.StatusForbidden, "Sign in as the invitation recipient.")
	case errors.Is(err, errOrganizationInviteAlreadyMember):
		writeGlitchTipAPIError(w, http.StatusConflict, "The invited account already belongs to this organization.")
	case err != nil:
		readError(w, r, "read organization invitation", err)
	default:
		_ = json.NewEncoder(w).Encode(organizationInviteResponse{AcceptInvite: accepted, OrgUser: document})
	}
}
