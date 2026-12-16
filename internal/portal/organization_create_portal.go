package portal

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	organizationCreatePortalPath   = "/organizations/new"
	organizationCreateContinuation = "organization-creation"
)

type organizationCreatePortalPage struct {
	CanCreate bool
	Name      string
	Error     string
}

const organizationCreatePortalContextSQL = sharedAccountSessionSQL + `
SELECT u.is_superuser, EXISTS (
	SELECT 1 FROM organizations_ext_organizationuser m
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE m.user_id = u.id AND NOT o.is_deleted
)
FROM current_account a JOIN users_user u ON u.id = a.id`

// The form also serves accounts with no memberships. The write transaction
// checks whether the first organization has already been claimed.
func (p *portal) canShowOrganizationForm(ctx context.Context, session browserSession) (bool, error) {
	var superuser, hasOrganizations bool
	err := p.db.QueryRow(ctx, organizationCreatePortalContextSQL, session.accountID, session.passwordVersion[:]).Scan(&superuser, &hasOrganizations)
	if err != nil {
		return false, err
	}
	return p.allowOrgCreate || superuser || !hasOrganizations, nil
}

func resumeOrganizationCreate(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login?continue="+organizationCreateContinuation, http.StatusSeeOther)
}

func (p *portal) showOrganizationCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		resumeOrganizationCreate(w, r)
		return
	}
	canCreate, err := p.canShowOrganizationForm(r.Context(), session)
	if errors.Is(err, pgx.ErrNoRows) {
		resumeOrganizationCreate(w, r)
		return
	}
	if err != nil {
		readError(w, r, "read organization creation availability", err)
		return
	}
	render(w, "organization-create", organizationCreatePortalPage{
		CanCreate: canCreate,
	})
}

func (p *portal) submitOrganizationCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		resumeOrganizationCreate(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var draft string
	var name *string
	if r.ParseForm() == nil {
		draft = r.PostForm.Get("name")
		if draft != "" && utf8.ValidString(draft) {
			name = &draft
		}
	}
	created, err := p.createOrganization(r.Context(), session, "", name)
	page := organizationCreatePortalPage{CanCreate: true, Name: draft}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		resumeOrganizationCreate(w, r)
	case errors.Is(err, errOrganizationCreateName):
		page.Error = "Enter an organization name of up to 200 characters."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-create", page)
	case errors.Is(err, errOrganizationCreateClosed):
		page.Error = "Organization creation is not open"
		renderStatus(w, http.StatusForbidden, "organization-create", page)
	case err != nil:
		slog.ErrorContext(r.Context(), "organization creation from the portal failed")
		page.Error = "Could not create the organization. Try again."
		renderStatus(w, http.StatusInternalServerError, "organization-create", page)
	default:
		selection := url.Values{"organization": {created.slug}}
		http.Redirect(w, r, "/?"+selection.Encode(), http.StatusSeeOther)
	}
}
