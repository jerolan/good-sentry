package portal

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

type organizationMemberRow struct {
	ID       string
	Email    string
	RoleName string
	Pending  bool
	IsOwner  bool
}

type organizationMembersPage struct {
	OrganizationName string
	OrganizationSlug string
	CanInvite        bool
	Members          []organizationMemberRow
	Previous         string
	Next             string
}

type organizationMemberDetailPage struct {
	organizationMemberRow
	OrganizationSlug string
	DateCreated      time.Time
	Teams            []string
}

func (p *portal) organizationMemberBrowserSession(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Organization members require HTTPS", http.StatusForbidden)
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
	session, allowed := p.organizationMemberBrowserSession(w, r)
	if !allowed {
		return
	}
	query := r.URL.Query()
	limit, cursor, valid := catalogQuery(query)
	if !valid {
		http.Error(w, "Invalid member page.", http.StatusUnprocessableEntity)
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	data, err := p.readOrganizationMemberCatalog(r.Context(), session, "", orgID, slug, "", limit, cursor)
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
	items, previous, next := organizationMemberPage(data.items, limit, cursor)
	page := organizationMembersPage{
		OrganizationName: data.organizationName,
		OrganizationSlug: data.organizationSlug,
		CanInvite:        data.canInvite,
		Members:          make([]organizationMemberRow, len(items)),
		Previous:         organizationMemberPageLink(query, previous),
		Next:             organizationMemberPageLink(query, next),
	}
	for i, item := range items {
		if err := json.Unmarshal(item.Document, &page.Members[i]); err != nil {
			readError(w, r, "decode organization members", err)
			return
		}
	}
	render(w, "organization-members", page)
}

func (p *portal) showOrganizationMember(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationMemberBrowserSession(w, r)
	if !allowed {
		return
	}
	memberID := positiveID(r.PathValue("member"))
	if memberID == 0 {
		http.NotFound(w, r)
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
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
	render(w, "organization-member", page)
}

func organizationMemberPageLink(query url.Values, cursor *catalogCursor[time.Time]) string {
	if cursor == nil {
		return ""
	}
	values := url.Values{"cursor": {catalogCursorValue(cursor, formatCatalogTime)}}
	if limit := query.Get("limit"); limit != "" {
		values.Set("limit", limit)
	}
	return "?" + values.Encode()
}
