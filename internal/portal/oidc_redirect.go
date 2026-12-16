package portal

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const oidcRedirectPath = "/_allauth/browser/v1/auth/provider/redirect"
const oidcFinalizePath = "/login/finalize"

// A same-origin browser client reads this non-session cookie and sends it
// with its form. Keep an existing token across tabs and application changes.
func (p *portal) issueProviderCSRF(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie("csrftoken"); err == nil {
		return
	}
	cookie := p.browserCookie(hex.EncodeToString(randomBytes(16)), 0)
	cookie.Name = "csrftoken"
	cookie.HttpOnly = false
	http.SetCookie(w, cookie)
}

func (p *portal) validProviderForm(r *http.Request) bool {
	origin := p.publicURL.Scheme + "://" + p.publicURL.Host
	if r.Header.Get("Origin") != origin {
		return false
	}
	csrf, err := r.Cookie("csrftoken")
	if err != nil || len(csrf.Value) != 32 || subtle.ConstantTimeCompare([]byte(csrf.Value), []byte(r.PostForm.Get("csrfmiddlewaretoken"))) != 1 {
		return false
	}
	for _, key := range []string{"provider", "callback_url", "process", "csrfmiddlewaretoken"} {
		if len(r.PostForm[key]) != 1 {
			return false
		}
	}
	callback := r.PostForm.Get("callback_url")
	return r.PostForm.Get("process") == "login" && (callback == oidcFinalizePath || callback == origin+oidcFinalizePath)
}

// The browser API supplies a provider identifier without the organization.
// Do not choose arbitrarily if the identifier matches more than one binding.
func (p *portal) providerOrganization(ctx context.Context, provider string) (string, error) {
	rows, err := p.db.Query(ctx, `SELECT o.slug FROM socialaccount_socialapp a
 JOIN organizations_ext_organizationsocialapp l ON l.social_app_id=a.id
 JOIN organizations_ext_organization o ON o.id=l.organization_id
 WHERE a.provider_id=$1 AND a.provider='openid_connect' AND o.is_active AND NOT o.is_deleted LIMIT 2`, provider)
	if err != nil {
		return "", err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
}
