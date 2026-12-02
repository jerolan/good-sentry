package portal

import (
	"errors"
	"log/slog"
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
	Results          []organizationInviteFormResult
}

type organizationInviteFormResult struct {
	Email     string
	Delivered bool
	Link      string
	Error     string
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
	session, allowed := p.organizationBrowserSession(w, r)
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

	addresses, issue := organizationInviteFormAddresses(page.Email)
	if issue != "" {
		page.Error = issue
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

	p.submitOrganizationInviteForm(w, r, page, session, orgID, orgSlug, addresses, role, selectedTeams)
}

func organizationInviteFormAddresses(input string) ([]string, string) {
	values := strings.Split(input, ",")
	addresses := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		address, issues := validateAccountEmailInput(value, false)
		if len(issues) != 0 {
			return nil, issues[0].Message
		}
		if _, duplicate := seen[address]; duplicate {
			continue
		}
		seen[address] = struct{}{}
		addresses = append(addresses, address)
	}
	return addresses, ""
}

func (p *portal) submitOrganizationInviteForm(w http.ResponseWriter, r *http.Request, page organizationInviteForm,
	session browserSession, orgID int, orgSlug string, addresses []string, role int, selectedTeams []string,
) {
	ctx := r.Context()
	results := make([]organizationInviteFormResult, 0, len(addresses))
	retry := make([]string, 0, len(addresses))
	created := 0
	failureStatus := 0
	for _, address := range addresses {
		outcome := organizationInviteFormResult{Email: address}
		var invite *issuedOrganizationInvite
		err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
			var err error
			invite, err = p.createPendingOrganizationInvite(ctx, tx, session, "", orgID, orgSlug,
				address, role, selectedTeams, true)
			return err
		})
		var failure *organizationMemberWriteError
		switch {
		case errors.As(err, &failure):
			if failureStatus == 0 {
				failureStatus = failure.status
			}
			outcome.Error = failure.detail
		case err != nil:
			if len(addresses) == 1 {
				readError(w, r, "issue organization invitation from the browser", err)
				return
			}
			slog.ErrorContext(ctx, "issue organization invitation from the browser", "error", err)
			if failureStatus == 0 {
				failureStatus = http.StatusInternalServerError
			}
			outcome.Error = "Could not issue the invitation."
		default:
			created++
			outcome.Delivered = p.deliverOrganizationInvite(ctx, invite)
			if !outcome.Delivered {
				outcome.Link = invite.link
			}
		}
		if !outcome.Delivered {
			retry = append(retry, address)
		}
		results = append(results, outcome)
	}

	if len(retry) == 0 {
		http.Redirect(w, r, "/"+page.OrganizationSlug+"/settings/members", http.StatusSeeOther)
		return
	}
	status := failureStatus
	if created > 0 {
		status = http.StatusCreated
	}
	if len(addresses) == 1 {
		page.Error, page.Link = results[0].Error, results[0].Link
	} else {
		page.Results = results
		page.Email = strings.Join(retry, ", ")
	}
	renderStatus(w, status, "organization-invite-form", page)
}
