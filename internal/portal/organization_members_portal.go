package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

const organizationMemberPortalPath = "/{organization}/settings/members/{member}"

type organizationMemberRow struct {
	ID               string
	Email            string
	Role             string
	RoleName         string
	Pending          bool
	IsOwner          bool
	RemovePath       string `json:"-"`
	RemoveInvitePath string `json:"-"`
	LeavePath        string `json:"-"`
	LeaveBlocked     bool   `json:"-"`
}

type organizationMembersPage struct {
	Switcher         organizationSwitcher `json:"-"`
	OrganizationName string
	OrganizationSlug string
	CanInvite        bool
	HasActions       bool
	Members          []organizationMemberRow
	Previous         string
	Next             string
}

type organizationMemberDetailPage struct {
	organizationMemberRow
	OrganizationSlug string
	DateCreated      time.Time
	Teams            []string
	RoleChoices      []organizationMemberFormChoice
	User             struct{ IsActive bool }
	TransferPath     string
	Error            string
}

func (p *portal) organizationBrowserSession(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Organization settings require HTTPS", http.StatusForbidden)
		return browserSession{}, false
	}
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return browserSession{}, false
	}
	return session, true
}

func (p *portal) showOrganizationMembers(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	query := r.URL.Query()
	limit, cursor, valid := catalogQuery(query)
	if !valid {
		http.Error(w, "Invalid member page.", http.StatusUnprocessableEntity)
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	data, err := p.readOrganizationMemberCatalog(r.Context(), session, "", orgID, slug, "", limit, cursor, false)
	switch {
	case err != nil:
		readError(w, r, "read organization members", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case data.organizationSlug == "":
		http.NotFound(w, r)
		return
	}
	items, previous, next := datedCatalogPage(data.items, limit, cursor)
	switcher, ok := p.settingsSwitcher(w, r, data.organizationSlug, "settings/members")
	if !ok {
		return
	}
	page := organizationMembersPage{
		Switcher:         switcher,
		OrganizationName: data.organizationName,
		OrganizationSlug: data.organizationSlug,
		CanInvite:        data.viewerRole >= 2,
		Members:          make([]organizationMemberRow, len(items)),
		Previous:         datedCatalogPageLink(query, previous),
		Next:             datedCatalogPageLink(query, next),
	}
	roster := "/" + data.organizationSlug + "/settings/members"
	pageQuery := organizationTeamsPageQuery(query)
	for i, item := range items {
		if err := json.Unmarshal(item.Document, &page.Members[i]); err != nil {
			readError(w, r, "decode organization members", err)
			return
		}
		member := &page.Members[i]
		switch {
		case canRemoveOtherLinkedOrganizationMember(data.viewerRole, data.viewerMemberID, *member):
			member.RemovePath = roster + "/" + member.ID + "/remove" + pageQuery
		case canRevokePendingOrganizationInvitation(data.viewerRole, *member):
			member.RemoveInvitePath = roster + "/" + member.ID + "/revoke-invite" + pageQuery
		case member.ID == data.viewerMemberID && !member.Pending && member.IsOwner:
			member.LeaveBlocked = true
		case member.ID == data.viewerMemberID && !member.Pending:
			member.LeavePath = roster + "/" + member.ID + "/leave" + pageQuery
		}
		page.HasActions = page.HasActions || member.RemovePath != "" || member.RemoveInvitePath != "" || member.LeavePath != "" || member.LeaveBlocked
	}
	render(w, "organization-members", page)
}

func (p *portal) showOrganizationMember(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	memberID := positiveID(r.PathValue("member"))
	if memberID == 0 {
		http.NotFound(w, r)
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	data, err := p.readOrganizationMemberDetail(r.Context(), session, "", orgID, slug, memberID)
	switch {
	case err != nil:
		readError(w, r, "read organization member", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	}
	var page organizationMemberDetailPage
	if err := json.Unmarshal(data.document, &page); err != nil {
		readError(w, r, "decode organization member", err)
		return
	}
	page.OrganizationSlug = data.organizationSlug
	if canShowOrganizationOwnershipTransfer(data.role, page) {
		page.TransferPath = "/" + data.organizationSlug + "/settings/members/" + page.ID + "/transfer-ownership"
	}
	targetRole := organizationMemberRole(page.Role)
	if data.role >= 2 && data.role < len(organizationRoleNames) && targetRole >= 0 && targetRole <= data.role {
		page.RoleChoices = organizationRoleChoices(data.role, page.Role)
	}
	if r.Method == http.MethodPost {
		p.submitOrganizationMemberRole(w, r, session, orgID, slug, memberID, page)
		return
	}
	render(w, "organization-member", page)
}

func (p *portal) submitOrganizationMemberRole(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, slug string, memberID int64, page organizationMemberDetailPage,
) {
	if len(page.RoleChoices) == 0 {
		http.Error(w, "You do not have permission to change this role.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	role := -1
	if r.ParseForm() == nil {
		role = organizationMemberRole(r.PostForm.Get("role"))
	}
	if role < 0 {
		page.Error = "Choose a valid organization role."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-member", page)
		return
	}
	_, err := p.updateOrganizationMemberRole(r.Context(), session, "", orgID, slug, memberID, role)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		if failure.status == http.StatusUnprocessableEntity {
			page.Error = failure.detail
			renderStatus(w, failure.status, "organization-member", page)
			return
		}
		http.Error(w, failure.detail, failure.status)
	case err != nil:
		readError(w, r, "change organization member role from the browser", err)
	default:
		http.Redirect(w, r, "/"+page.OrganizationSlug+"/settings/members/"+page.ID, http.StatusSeeOther)
	}
}

func datedCatalogPageLink(query url.Values, cursor *catalogCursor[time.Time]) string {
	if cursor == nil {
		return ""
	}
	values := url.Values{"cursor": {catalogCursorValue(cursor, formatCatalogTime)}}
	if limit := query.Get("limit"); limit != "" {
		values.Set("limit", limit)
	}
	return "?" + values.Encode()
}
