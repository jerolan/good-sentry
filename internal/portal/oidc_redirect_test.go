package portal

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProviderFormBoundary(t *testing.T) {
	const origin = "https://portal.example.org"
	p := portal{publicURL: url.URL{Scheme: "https", Host: "portal.example.org"}}
	w := httptest.NewRecorder()
	p.issueProviderCSRF(w, httptest.NewRequest("GET", origin+"/api/settings/pilot-lab/", nil))
	cookie := w.Result().Cookies()[0]
	if cookie.Name != "csrftoken" || cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("unexpected form cookie attributes")
	}
	for _, tc := range []struct {
		name, from, callback, process string
		ok                            bool
	}{
		{"relative", origin, oidcFinalizePath, "login", true},
		{"absolute", origin, origin + oidcFinalizePath, "login", true},
		{"different origin", "https://other.example.org", oidcFinalizePath, "login", false},
		{"missing origin", "", oidcFinalizePath, "login", false},
		{"foreign return", origin, "https://other.example.org/login/finalize", "login", false},
		{"account operation", origin, oidcFinalizePath, "connect", false},
		{"cookie absent", origin, oidcFinalizePath, "login", false},
		{"wrong token", origin, oidcFinalizePath, "login", false},
		{"ambiguous provider", origin, oidcFinalizePath, "login", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"provider": {"zephyr"}, "callback_url": {tc.callback}, "process": {tc.process}, "csrfmiddlewaretoken": {cookie.Value}}
			if tc.name == "wrong token" {
				form.Set("csrfmiddlewaretoken", "other")
			}
			if tc.name == "ambiguous provider" {
				form.Add("provider", "another")
			}
			r := httptest.NewRequest("POST", origin+oidcRedirectPath, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", tc.from)
			if tc.name != "cookie absent" {
				r.AddCookie(cookie)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if p.validProviderForm(r) != tc.ok {
				t.Fatal("unexpected form validation result")
			}
		})
	}
}
