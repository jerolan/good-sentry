package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

const organizationMemberRemovePortalPath = organizationMemberPortalPath + "/remove"

type organizationMemberRemovalPage struct {
	OrganizationName string
	Member           organizationMemberRow
	Action           string
	Roster           string
}

func canRemoveOtherLinkedOrganizationMember(viewerRole int, viewerID string, member organizationMemberRow) bool {
	targetRole := organizationMemberRole(member.Role)
	return viewerRole >= 2 && viewerRole < len(organizationRoleNames) &&
		targetRole >= 0 && targetRole <= viewerRole &&
		member.ID != viewerID && !member.Pending && !member.IsOwner
}

func (p *portal) organizationMemberRemovePortal(w http.ResponseWriter, r *http.Request) {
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
	if r.Method == http.MethodPost {
		roster := "/" + url.PathEscape(organization) + "/settings/members" + query
		p.submitOrganizationMemberRemoval(w, r, session, orgID, slug, memberID, roster)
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
	if !canRemoveOtherLinkedOrganizationMember(data.role, data.viewerMemberID, member) {
		http.Error(w, "You do not have permission to remove this organization member.", http.StatusForbidden)
		return
	}
	roster := "/" + data.organizationSlug + "/settings/members"
	render(w, "organization-member-remove", organizationMemberRemovalPage{
		OrganizationName: data.organizationName,
		Member:           member,
		Action:           roster + "/" + member.ID + "/remove" + query,
		Roster:           roster + query,
	})
}

func (p *portal) submitOrganizationMemberRemoval(w http.ResponseWriter, r *http.Request,
	session browserSession, orgID int, slug string, memberID int64, roster string,
) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["member_id"]) != 1 ||
		r.PostForm.Get("member_id") != strconv.FormatInt(memberID, 10) {
		http.Error(w, "Open the Members confirmation to remove this member.", http.StatusBadRequest)
		return
	}
	err := p.removeLinkedOrganizationMember(r.Context(), session, "", orgID, slug, organizationMemberRemovalTarget{
		memberID: memberID,
	})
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
		http.Redirect(w, r, roster, http.StatusSeeOther)
	}
}
