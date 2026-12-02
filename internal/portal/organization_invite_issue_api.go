package portal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const glitchTipMemberWriteScopes = 3 << 14
const organizationMemberWriteScopeMessage = "Permission denied. This endpoint requires one of ['member:admin', 'member:write']; "

const inviteIssuerSQL = organizationAPICredentialSQL + `,
inviter AS (
	SELECT viewer.user_id, viewer.organization_id, viewer.role
	FROM credential c
	JOIN organizations_ext_organizationuser viewer ON viewer.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = viewer.organization_id
	WHERE c.allowed AND NOT o.is_deleted
		AND (($5 <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
	FOR SHARE OF viewer, o
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT user_id FROM inviter), 0), COALESCE((SELECT organization_id FROM inviter), 0),
	COALESCE((SELECT role FROM inviter), -1)
`

const insertPendingOrganizationInviteSQL = `
INSERT INTO organizations_ext_organizationuser (organization_id, email, role, created, modified)
VALUES ($1, $2, $3, statement_timestamp(), statement_timestamp())
ON CONFLICT (organization_id, email) DO NOTHING
RETURNING id
`

const assignPendingInviteTeamsSQL = `
INSERT INTO teams_team_members (team_id, organizationuser_id)
SELECT id, $2 FROM teams_team WHERE organization_id = $1 AND slug = ANY($3::text[])
ON CONFLICT (team_id, organizationuser_id) DO NOTHING
`

var issuedOrganizationInviteSQL = `
SELECT ` + organizationMemberDocumentSQL + ` || jsonb_build_object('inviteLink', $2::text), o.name
` + organizationInviteMemberSQL + organizationMemberDocumentJoinsSQL + `
WHERE member.id = $1
`

var organizationRoleNames = [...]string{"Member", "Admin", "Manager", "Owner"}

type organizationInviteInput struct {
	Email      string `json:"email"`
	Role       string `json:"orgRole"`
	SendInvite *bool  `json:"sendInvite"`
	Reinvite   *bool  `json:"reinvite"`
	TeamRoles  []struct {
		Slug string `json:"teamSlug"`
	} `json:"teamRoles"`
}

type issuedOrganizationInvite struct {
	document     json.RawMessage
	recipient    string
	organization string
	link         string
}

type organizationMemberWriteError struct {
	status int
	detail string
}

func (e *organizationMemberWriteError) Error() string { return e.detail }

type organizationInviteLimiter struct {
	mu       sync.Mutex
	inviters map[int64]attemptWindow
	sweepAt  time.Time
}

func (l *organizationInviteLimiter) allow(userID int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inviters == nil {
		l.inviters = make(map[int64]attemptWindow)
	}
	if !now.Before(l.sweepAt) {
		for id, window := range l.inviters {
			if !now.Before(window.expires) {
				delete(l.inviters, id)
			}
		}
		l.sweepAt = now.Add(time.Minute)
	}
	window, exists := l.inviters[userID]
	if !exists && len(l.inviters) >= 4096 {
		return false
	}
	if !now.Before(window.expires) {
		window = attemptWindow{expires: now.Add(5 * time.Minute)}
	}
	if window.count >= 50 {
		return false
	}
	window.count++
	l.inviters[userID] = window
	return true
}

func (p *portal) issueOrganizationInvite(w http.ResponseWriter, r *http.Request) {
	if !p.organizationInviteTransportAllowed(w, r) {
		return
	}
	session, token := p.accountAPICredentials(r)
	if session.accountID <= 0 && token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var input organizationInviteInput
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || json.Unmarshal(body, &input) != nil {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide a valid organization invitation.")
		return
	}
	email, emailIssues := validateAccountEmailInput(input.Email, false)
	if len(emailIssues) != 0 {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, emailIssues[0].Message)
		return
	}
	role := organizationMemberRole(input.Role)
	if role == -1 {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Choose a valid organization role.")
		return
	}
	teams := make([]string, 0, len(input.TeamRoles))
	for _, team := range input.TeamRoles {
		teams = append(teams, team.Slug)
	}
	acceptResend := input.Reinvite == nil || *input.Reinvite
	requestEmailDelivery := input.SendInvite == nil || *input.SendInvite

	var invite *issuedOrganizationInvite
	err = pgx.BeginFunc(r.Context(), p.db, func(tx pgx.Tx) error {
		var err error
		invite, err = p.createPendingOrganizationInvite(r.Context(), tx, session, token, orgID, orgSlug,
			email, role, teams, acceptResend)
		return err
	})
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		writeGlitchTipAPIError(w, failure.status, failure.detail)
	case err != nil:
		readError(w, r, "issue organization invitation", err)
	default:
		if requestEmailDelivery {
			p.deliverOrganizationInvite(r.Context(), invite)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(invite.document)
	}
}

func organizationMemberRole(value string) int {
	for index, name := range organizationRoleNames {
		if value == strings.ToLower(name) {
			return index
		}
	}
	return -1
}

func (p *portal) deliverOrganizationInvite(ctx context.Context, invite *issuedOrganizationInvite) bool {
	if p.accountEmailSMTP == nil {
		return false
	}
	body := "You have been invited to join " + invite.organization + ".\r\n\r\n" + invite.link + "\r\n"
	if err := p.accountEmailSMTP.sendMessage(ctx, invite.recipient, "Organization invitation from GoodSentry", body); err != nil {
		slog.WarnContext(ctx, "organization invitation mail delivery failed")
		return false
	}
	return true
}

func (p *portal) createPendingOrganizationInvite(ctx context.Context, tx pgx.Tx, session browserSession,
	token string, orgID int, orgSlug, email string, role int, teams []string, reinvite bool,
) (*issuedOrganizationInvite, error) {
	var authenticated, permitted bool
	var inviterID, organizationID int64
	var inviterRole int
	err := tx.QueryRow(ctx, inviteIssuerSQL, session.accountID, session.passwordVersion[:], token,
		glitchTipMemberWriteScopes, orgID, orgSlug).Scan(&authenticated, &permitted, &inviterID, &organizationID, &inviterRole)
	switch {
	case err != nil:
		return nil, err
	case !authenticated:
		return nil, &organizationMemberWriteError{http.StatusUnauthorized, "Unauthorized"}
	case !permitted:
		return nil, &organizationMemberWriteError{http.StatusForbidden,
			organizationMemberWriteScopeMessage + "your token grants none of them."}
	case organizationID == 0:
		return nil, &organizationMemberWriteError{http.StatusNotFound, "Organization not found."}
	case inviterRole < 0 || inviterRole >= len(organizationRoleNames):
		return nil, &organizationMemberWriteError{http.StatusForbidden, "Permission denied."}
	case inviterRole < 2:
		return nil, &organizationMemberWriteError{http.StatusForbidden,
			organizationMemberWriteScopeMessage + "your role in this organization (" + organizationRoleNames[inviterRole] + ") holds none of them."}
	case role > inviterRole:
		return nil, organizationMemberRoleCeiling(inviterRole, role)
	case p.djangoTokenKey == nil:
		return nil, &organizationMemberWriteError{http.StatusServiceUnavailable, "Invitation signing is unavailable."}
	}
	if p.accountEmailSMTP != nil && p.verifyInviter {
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM account_emailaddress WHERE user_id = $1 AND verified)`, inviterID).Scan(&verified); err != nil {
			return nil, err
		}
		if !verified {
			return nil, &organizationMemberWriteError{http.StatusForbidden, "User must have a verified email address"}
		}
	}

	if p.allowSignup {
		if err := lockSignupEmail(ctx, tx, email); err != nil {
			return nil, err
		}
	}
	// Accepting a pending invite holds the recipient account until the membership is attached.
	var recipientID int64
	var accountEmail string
	var active bool
	err = tx.QueryRow(ctx, `
SELECT id, email, is_active FROM users_user WHERE email COLLATE case_insensitive = $1 FOR NO KEY UPDATE`,
		email).Scan(&recipientID, &accountEmail, &active)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !p.allowSignup {
			return nil, &organizationMemberWriteError{http.StatusForbidden, "Only existing users may be invited"}
		}
	case err != nil:
		return nil, err
	case !active:
		return nil, &organizationMemberWriteError{http.StatusForbidden, "Only existing users may be invited"}
	default:
		email = accountEmail
		var joined bool
		if err := tx.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM organizations_ext_organizationuser WHERE organization_id = $1 AND user_id = $2)`,
			organizationID, recipientID).Scan(&joined); err != nil {
			return nil, err
		}
		if joined {
			return nil, &organizationMemberWriteError{http.StatusConflict, "The user " + email + " is already a member"}
		}
	}
	if !p.inviteAttempts.allow(inviterID, time.Now()) {
		return nil, &organizationMemberWriteError{http.StatusTooManyRequests, "Try inviting again shortly."}
	}
	memberID, err := pendingOrganizationInvite(ctx, tx, organizationID, email, role, inviterRole, reinvite)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, assignPendingInviteTeamsSQL, organizationID, memberID, teams); err != nil {
		return nil, err
	}
	invite := issuedOrganizationInvite{recipient: email, link: p.organizationInviteURL(memberID, time.Now())}
	err = tx.QueryRow(ctx, issuedOrganizationInviteSQL, memberID, invite.link).Scan(&invite.document, &invite.organization)
	return &invite, err
}

func pendingOrganizationInvite(ctx context.Context, tx pgx.Tx, organizationID int64, email string,
	role, inviterRole int, reinvite bool,
) (int64, error) {
	var memberID int64
	err := tx.QueryRow(ctx, insertPendingOrganizationInviteSQL, organizationID, email, role).Scan(&memberID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return memberID, err
	}
	if !reinvite {
		return 0, &organizationMemberWriteError{http.StatusConflict, "The user " + email + " is already invited"}
	}
	var existingRole int
	err = tx.QueryRow(ctx, `
SELECT id, role FROM organizations_ext_organizationuser
WHERE organization_id = $1 AND email = $2 AND user_id IS NULL FOR UPDATE`,
		organizationID, email).Scan(&memberID, &existingRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, &organizationMemberWriteError{http.StatusConflict, "The pending invitation changed. Try again."}
	}
	if err != nil {
		return 0, err
	}
	if existingRole < 0 || existingRole >= len(organizationRoleNames) {
		return 0, &organizationMemberWriteError{http.StatusConflict, "The pending invitation has an unknown role."}
	}
	if existingRole > inviterRole {
		return 0, organizationMemberRoleCeiling(inviterRole, existingRole)
	}
	return memberID, nil
}

func organizationMemberRoleCeiling(inviter, requested int) error {
	return &organizationMemberWriteError{http.StatusForbidden, "Permission denied. Your role (" +
		organizationRoleNames[inviter] + ") can't grant or manage the " + organizationRoleNames[requested] + " role."}
}

func (p *portal) organizationInviteURL(memberID int64, now time.Time) string {
	issued := now.Unix() - djangoAccountTokenEpoch.Unix()
	id := strconv.FormatInt(memberID, 10)
	signature := p.djangoAccountTokenSignature(id + strconv.FormatInt(issued, 10))
	link := p.publicURL
	link.Path = organizationInvitePortalPath + "/" + id + "/" + strconv.FormatInt(issued, 36) + "-" + string(signature[:]) + "/"
	link.RawPath = ""
	return link.String()
}
