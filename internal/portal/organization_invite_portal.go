package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const organizationInvitePortalPath = "/accept"
const organizationInviteContinuation = "organization-invitation"

const organizationInvitePortalInfoSQL = `
SELECT o.name, COALESCE(member.email, '')
` + organizationInviteMemberSQL + `
WHERE member.id = $1 AND member.user_id IS NULL
`

const organizationInviteCookieAge = 600

type organizationInvitePortalPage struct {
	MemberID    int64
	Name        string
	CanAccept   bool
	SignInLabel string
	SignInURL   string
	SignupURL   string
	Issue       string
}

func organizationInviteResumeURL(memberID int64) string {
	return organizationInvitePortalPath + "?invitation=" + strconv.FormatInt(memberID, 10)
}

func organizationInviteLoginURL(memberID int64) string {
	return "/login?continue=" + organizationInviteContinuation + "&invitation=" + strconv.FormatInt(memberID, 10)
}

func invitationCookieName(memberID int64) string {
	return "goodsentry_invitation_" + strconv.FormatInt(memberID, 10)
}

func (p *portal) invitationCookie(memberID int64, proof string, maxAge int) *http.Cookie {
	cookie := p.browserCookie(proof, maxAge)
	cookie.Name = invitationCookieName(memberID)
	cookie.Path = organizationInvitePortalPath
	return cookie
}

func invitationCookieProof(r *http.Request, memberID int64) string {
	cookie, err := r.Cookie(invitationCookieName(memberID))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (p *portal) organizationInvitePortalAllowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Organization invitations require HTTPS", http.StatusForbidden)
		return false
	}
	return true
}

func (p *portal) readPendingOrganizationInvite(ctx context.Context, memberID int64) (name, email string, err error) {
	err = p.db.QueryRow(ctx, organizationInvitePortalInfoSQL, memberID).Scan(&name, &email)
	return name, email, err
}

func (p *portal) showOrganizationInvite(w http.ResponseWriter, r *http.Request) {
	if !p.organizationInvitePortalAllowed(w, r) {
		return
	}
	rawMember := r.PathValue("member")
	memberID := positiveID(rawMember)
	proof := r.PathValue("token")
	if rawMember == "" {
		memberID = positiveID(r.URL.Query().Get("invitation"))
		proof = invitationCookieProof(r, memberID)
	}
	if !p.validOrganizationInviteToken(memberID, proof, time.Now()) {
		renderUnavailableOrganizationInvite(w)
		return
	}

	page := organizationInvitePortalPage{MemberID: memberID, SignInURL: organizationInviteLoginURL(memberID),
		SignInLabel: "Sign in with existing account"}
	name, email, err := p.readPendingOrganizationInvite(r.Context(), memberID)
	page.Name = name
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		renderUnavailableOrganizationInvite(w)
		return
	case err != nil:
		readError(w, r, "read organization invitation page", err)
		return
	}
	session, _ := p.accountAPICredentials(r)
	if session.accountID > 0 {
		err := p.db.QueryRow(r.Context(), sharedAccountSessionSQL+`
SELECT u.email COLLATE case_insensitive = $3 FROM current_account a JOIN users_user u ON u.id = a.id`,
			session.accountID, session.passwordVersion[:], email).Scan(&page.CanAccept)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			readError(w, r, "read organization invitation session", err)
			return
		case !page.CanAccept:
			page.SignInLabel = "Switch to the invited account"
		}
	}
	if rawMember != "" {
		http.SetCookie(w, p.invitationCookie(memberID, proof, organizationInviteCookieAge))
	}
	if session.accountID <= 0 {
		page.SignupURL = organizationInviteSignupURL(memberID)
		http.SetCookie(w, p.invitationSignupCookie(memberID, proof, organizationInviteCookieAge))
	}
	render(w, "organization-invitation", page)
}

func (p *portal) submitOrganizationInvite(w http.ResponseWriter, r *http.Request) {
	if !p.organizationInvitePortalAllowed(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	if r.ParseForm() != nil {
		renderUnavailableOrganizationInvite(w)
		return
	}
	memberID := positiveID(r.PostForm.Get("invitation"))
	proof := invitationCookieProof(r, memberID)
	if !p.validOrganizationInviteToken(memberID, proof, time.Now()) {
		renderUnavailableOrganizationInvite(w)
		return
	}
	session, _ := p.accountAPICredentials(r)
	if session.accountID <= 0 {
		http.Redirect(w, r, organizationInviteLoginURL(memberID), http.StatusSeeOther)
		return
	}

	document, err := p.applyOrganizationInvite(r.Context(), session, memberID, true)
	switch {
	case errors.Is(err, errOrganizationInviteSession):
		http.Redirect(w, r, organizationInviteLoginURL(memberID), http.StatusSeeOther)
	case errors.Is(err, pgx.ErrNoRows):
		renderUnavailableOrganizationInvite(w)
	case errors.Is(err, errOrganizationInviteRecipient):
		renderStatus(w, http.StatusForbidden, "organization-invitation", organizationInvitePortalPage{
			Issue: "Sign in as the invitation recipient.", SignInURL: organizationInviteLoginURL(memberID),
			SignInLabel: "Switch to the invited account",
		})
	case errors.Is(err, errOrganizationInviteAlreadyMember):
		renderStatus(w, http.StatusConflict, "organization-invitation", organizationInvitePortalPage{
			Issue: "This account already belongs to the organization.",
		})
	case err != nil:
		readError(w, r, "accept organization invitation from the portal", err)
	default:
		var member struct {
			Organization struct {
				Slug string `json:"slug"`
			} `json:"organization"`
		}
		if err := json.Unmarshal(document, &member); err != nil {
			readError(w, r, "read accepted organization invitation", err)
			return
		}
		http.SetCookie(w, p.invitationCookie(memberID, "", -1))
		http.Redirect(w, r, "/?organization="+url.QueryEscape(member.Organization.Slug), http.StatusSeeOther)
	}
}

func renderUnavailableOrganizationInvite(w http.ResponseWriter) {
	renderStatus(w, http.StatusNotFound, "organization-invitation", organizationInvitePortalPage{
		Issue: "This invitation is unavailable. Open the original link or ask for a new invitation.",
	})
}
