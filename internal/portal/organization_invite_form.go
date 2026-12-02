package portal

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

const organizationInviteFormPath = "/{organization}/settings/members/new"

const organizationInviteFormSQL = organizationMemberAccessSQL + `
SELECT viewer.organization_name, viewer.organization_slug, viewer.role,
	ARRAY(SELECT team.slug FROM teams_team team
		WHERE team.organization_id = viewer.organization_id ORDER BY team.slug)
FROM organization_member_viewer viewer
WHERE viewer.role IN (2, 3)
`

type organizationMemberFormChoice struct {
	Value    string
	Label    string
	Selected bool
}

type organizationInviteForm struct {
	OrganizationName string
	OrganizationSlug string
	Email            string
	Roles            []organizationMemberFormChoice
	Teams            []organizationMemberFormChoice
	Error            string
	Link             string
}

func organizationRoleChoices(highest int, selected string) []organizationMemberFormChoice {
	choices := make([]organizationMemberFormChoice, 0, highest+1)
	for _, name := range organizationRoleNames[:highest+1] {
		value := strings.ToLower(name)
		choices = append(choices, organizationMemberFormChoice{Value: value, Label: name, Selected: value == selected})
	}
	return choices
}

func (p *portal) organizationInviteFormPage(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationMemberBrowserSession(w, r)
	if !allowed {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var page organizationInviteForm
	var inviterRole int
	var availableTeams []string
	err := p.db.QueryRow(r.Context(), organizationInviteFormSQL, session.accountID, session.passwordVersion[:],
		"", glitchTipMemberCatalogScopes, orgID, orgSlug, glitchTipMemberReadScope,
	).Scan(&page.OrganizationName, &page.OrganizationSlug, &inviterRole, &availableTeams)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.NotFound(w, r)
		return
	case err != nil:
		readError(w, r, "read organization invitation form", err)
		return
	}

	selectedRole := "member"
	var selectedTeams []string
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Provide a valid organization invitation.", http.StatusUnprocessableEntity)
			return
		}
		page.Email = r.PostForm.Get("email")
		selectedRole = r.PostForm.Get("role")
		selectedTeams = r.PostForm["team"]
	}
	page.Roles = organizationRoleChoices(inviterRole, selectedRole)
	for _, team := range availableTeams {
		page.Teams = append(page.Teams, organizationMemberFormChoice{Value: team, Label: team, Selected: slices.Contains(selectedTeams, team)})
	}
	if r.Method != http.MethodPost {
		render(w, "organization-invite-form", page)
		return
	}

	email, issues := validateAccountEmailInput(page.Email, false)
	if len(issues) != 0 {
		page.Error = issues[0].Message
		renderStatus(w, http.StatusUnprocessableEntity, "organization-invite-form", page)
		return
	}
	role := organizationMemberRole(selectedRole)
	if role < 0 {
		page.Error = "Choose a valid organization role."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-invite-form", page)
		return
	}
	for _, team := range selectedTeams {
		if !slices.Contains(availableTeams, team) {
			page.Error = "Choose teams from this organization."
			renderStatus(w, http.StatusUnprocessableEntity, "organization-invite-form", page)
			return
		}
	}

	var invite *issuedOrganizationInvite
	err = pgx.BeginFunc(r.Context(), p.db, func(tx pgx.Tx) error {
		var err error
		invite, err = p.createPendingOrganizationInvite(r.Context(), tx, session, "", orgID, orgSlug,
			email, role, selectedTeams, true)
		return err
	})
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		page.Error = failure.detail
		renderStatus(w, failure.status, "organization-invite-form", page)
	case err != nil:
		readError(w, r, "issue organization invitation from the browser", err)
	case p.deliverOrganizationInvite(r.Context(), invite):
		http.Redirect(w, r, "/"+page.OrganizationSlug+"/settings/members", http.StatusSeeOther)
	default:
		page.Link = invite.link
		renderStatus(w, http.StatusCreated, "organization-invite-form", page)
	}
}
