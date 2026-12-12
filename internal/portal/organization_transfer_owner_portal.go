package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

const organizationTransferOwnerPortalPath = organizationMemberPortalPath + "/transfer-ownership"

func canShowOrganizationOwnershipTransfer(viewerRole int, target organizationMemberDetailPage) bool {
	return viewerRole == 3 && target.User.IsActive && !target.Pending && !target.IsOwner
}

func (p *portal) organizationTransferOwnerPortal(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	targetMemberID := positiveID(r.PathValue("member"))
	if targetMemberID == 0 {
		http.NotFound(w, r)
		return
	}
	organization := r.PathValue("organization")
	orgID, slug := parseOrganizationSelector(organization)
	if r.Method == http.MethodPost {
		if !validOrganizationMemberConfirmation(w, r, targetMemberID) {
			http.Error(w, "Open the member's ownership confirmation before continuing.", http.StatusBadRequest)
			return
		}
		_, err := p.transferOrganizationOwnership(r.Context(), session, "", orgID, slug, targetMemberID, browserOwnershipTransfer)
		var failure *organizationMemberWriteError
		switch {
		case errors.As(err, &failure):
			if failure.status == http.StatusUnauthorized {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			http.Error(w, failure.detail, failure.status)
		case err != nil:
			readError(w, r, "transfer account ownership from the browser", err)
		default:
			http.Redirect(w, r, "/"+url.PathEscape(organization)+"/settings/members/"+strconv.FormatInt(targetMemberID, 10), http.StatusSeeOther)
		}
		return
	}

	data, err := p.readOrganizationMemberDetail(r.Context(), session, "", orgID, slug, targetMemberID)
	switch {
	case err != nil:
		readError(w, r, "read ownership transfer confirmation", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	case data.role != 3:
		http.Error(w, "Only an Owner can transfer ownership from Members.", http.StatusForbidden)
		return
	}
	var target organizationMemberDetailPage
	if err := json.Unmarshal(data.document, &target); err != nil {
		readError(w, r, "decode ownership transfer confirmation", err)
		return
	}
	if !canShowOrganizationOwnershipTransfer(data.role, target) {
		http.NotFound(w, r)
		return
	}
	detail := "/" + data.organizationSlug + "/settings/members/" + target.ID
	render(w, "organization-member-confirmation", organizationMemberConfirmationPage{
		Title:       "Transfer ownership to " + target.Email + "?",
		Effect:      "This updates the organization's account-owner designation.",
		SubmitLabel: "Transfer",
		MemberID:    target.ID,
		Action:      detail + "/transfer-ownership",
		ReturnTo:    detail,
	})
}
