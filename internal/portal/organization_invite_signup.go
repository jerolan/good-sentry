package portal

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type accountSignupInvitation struct {
	memberID int64
	email    string
	proof    string
}

func organizationInviteSignupURL(memberID int64) string {
	return accountSignupPortalPath + "?invitation=" + strconv.FormatInt(memberID, 10)
}

func (p *portal) invitationSignupCookie(memberID int64, proof string, maxAge int) *http.Cookie {
	cookie := p.invitationCookie(memberID, proof, maxAge)
	cookie.Path = accountSignupPortalPath
	return cookie
}

func (p *portal) readAccountSignupInvitation(r *http.Request) (accountSignupInvitation, error) {
	memberID := positiveID(r.URL.Query().Get("invitation"))
	if memberID == 0 {
		return accountSignupInvitation{}, nil
	}
	proof := invitationCookieProof(r, memberID)
	if !p.validOrganizationInviteToken(memberID, proof, time.Now()) {
		return accountSignupInvitation{}, nil
	}
	_, email, err := p.readPendingOrganizationInvite(r.Context(), memberID)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountSignupInvitation{}, nil
	}
	if err != nil {
		return accountSignupInvitation{}, err
	}
	return accountSignupInvitation{memberID: memberID, email: email, proof: proof}, nil
}
