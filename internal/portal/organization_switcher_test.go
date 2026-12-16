package portal

import (
	"bytes"
	"html"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOrganizationSwitcher(t *testing.T) {
	orgs := []issueOrganization{{Slug: "north", Name: "North"}, {Slug: "south", Name: "South"}}
	for _, count := range []int{0, 1, 2} {
		var body bytes.Buffer
		switcher := newOrganizationSwitcher(orgs[:count], "south", "settings/teams")
		if err := views.ExecuteTemplate(&body, "organization-switcher", switcher); err != nil {
			t.Fatal(err)
		}
		if count < 2 {
			if strings.TrimSpace(body.String()) != "" {
				t.Fatal("unexpected switcher without another membership")
			}
			continue
		}
		page := html.UnescapeString(body.String())
		recorder := httptest.NewRecorder()
		main := setPortalScriptPolicy(recorder, performanceScript, switcher.Integrity)
		policy := recorder.Header().Get("Content-Security-Policy")
		for _, hash := range []string{main, portalScriptIntegrity(organizationNavigationScript)} {
			if !strings.Contains(policy, "'"+hash+"'") {
				t.Fatalf("missing script hash in %s", policy)
			}
		}
		for _, want := range []string{`data-section="settings/teams"`, `value="south" selected`, `integrity="` + switcher.Integrity + `"`} {
			if !strings.Contains(page, want) {
				t.Fatalf("missing %s in %s", want, page)
			}
		}
	}
}
