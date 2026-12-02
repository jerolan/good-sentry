package portal

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
)

const organizationMemberRemovePortalPath = organizationMemberPortalPath + "/remove"
const organizationMemberLeavePortalPath = organizationMemberPortalPath + "/leave"

type organizationMemberRemovalPage struct {
	Title       string
	Effect      string
	SubmitLabel string
	MemberID    string
	Action      string
	Roster      string
}

func canRemoveOtherLinkedOrganizationMember(viewerRole int, viewerID string, member organizationMemberRow) bool {
	targetRole := organizationMemberRole(member.Role)
	return viewerRole >= 2 && viewerRole < len(organizationRoleNames) &&
		targetRole >= 0 && targetRole <= viewerRole &&
		member.ID != viewerID && !member.Pending && !member.IsOwner
}

func (p *portal) organizationMemberRemovePortal(w http.ResponseWriter, r *http.Request) {
	p.organizationMemberRemovalPortal(w, r, removeOtherOrganizationMember)
}

func (p *portal) organizationMemberLeavePortal(w http.ResponseWriter, r *http.Request) {
	p.organizationMemberRemovalPortal(w, r, removeOwnOrganizationMember)
}

func (p *portal) organizationMemberRemovalPortal(w http.ResponseWriter, r *http.Request, mode organizationMemberRemovalMode) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	memberID := positiveID(r.PathValue("member"))
	if memberID == 0 {
		http.NotFound(w, r)
		return
	}
	organization := r.PathValue("organization")
	orgID, slug := glitchTipAPIOrganization(organization)
	query := organizationTeamsPageQuery(r.URL.Query())
	target := organizationMemberRemovalTarget{memberID: memberID, mode: mode}
	if r.Method == http.MethodPost {
		destination := "/" + url.PathEscape(organization) + "/settings/members" + query
		p.submitOrganizationMemberRemoval(w, r, session, orgID, slug, target, destination)
		return
	}

	data, err := p.readOrganizationMemberDetail(r.Context(), session, "", orgID, slug, memberID)
	switch {
	case err != nil:
		readError(w, r, "read browser organization member removal confirmation", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	}
	var member organizationMemberRow
	if err := json.Unmarshal(data.document, &member); err != nil {
		readError(w, r, "decode browser organization member removal confirmation", err)
		return
	}
	if mode == removeOwnOrganizationMember {
		if !target.matchesActor(positiveID(data.viewerMemberID)) || member.Pending {
			http.NotFound(w, r)
			return
		}
		if member.IsOwner {
			http.Error(w, "User is organization owner. Transfer ownership first.", http.StatusBadRequest)
			return
		}
	} else if !canRemoveOtherLinkedOrganizationMember(data.role, data.viewerMemberID, member) {
		http.Error(w, "You do not have permission to remove this organization member.", http.StatusForbidden)
		return
	}

	roster := "/" + data.organizationSlug + "/settings/members"
	page := organizationMemberRemovalPage{
		Title:       "Remove " + member.Email + "?",
		Effect:      member.Email + " will lose access to " + data.organizationName + " and its projects.",
		SubmitLabel: "Remove",
		MemberID:    member.ID,
		Action:      roster + "/" + member.ID + "/remove" + query,
		Roster:      roster + query,
	}
	if mode == removeOwnOrganizationMember {
		page.Title = "Leave " + data.organizationName + "?"
		page.Effect = "You'll lose access to its projects and stop getting its alerts."
		page.SubmitLabel = "Leave"
		page.Action = roster + "/" + member.ID + "/leave" + query
	}
	render(w, "organization-member-remove", page)
}

func (p *portal) submitOrganizationMemberRemoval(w http.ResponseWriter, r *http.Request,
	session browserSession, orgID int, slug string, target organizationMemberRemovalTarget, destination string,
) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["member_id"]) != 1 ||
		r.PostForm.Get("member_id") != strconv.FormatInt(target.memberID, 10) {
		http.Error(w, "Open the Members confirmation before continuing.", http.StatusBadRequest)
		return
	}
	err := p.removeLinkedOrganizationMember(r.Context(), session, "", orgID, slug, target)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		if failure.status == http.StatusUnauthorized {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, failure.detail, failure.status)
	case err != nil:
		readError(w, r, "remove organization member from the browser", err)
	default:
		if target.mode == removeOwnOrganizationMember {
			destination = p.remainingOrganizationMembers(r)
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
	}
}

func (p *portal) remainingOrganizationMembers(r *http.Request) string {
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		slog.WarnContext(r.Context(), "read remaining organizations after leaving", "error", err)
	}
	if len(organizations) == 0 {
		return "/"
	}
	return "/" + url.PathEscape(organizations[0].Slug) + "/settings/members"
}
