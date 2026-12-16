package portal

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Public login options are a separate projection from the manager catalog.
// Do not fetch secrets or perform issuer discovery on anonymous page loads.
type loginOption struct {
	Name     string   `json:"name"`
	ClientID string   `json:"client_id"`
	Provider string   `json:"provider"`
	Brand    string   `json:"brand"`
	Scopes   []string `json:"scopes"`
}

func (p *portal) organizationLoginOptions(ctx context.Context, slug string) ([]loginOption, error) {
	const query = `SELECT a.name, a.client_id, COALESCE(NULLIF(a.provider_id,''),a.provider),
 COALESCE(NULLIF(a.settings->>'brand',''),a.provider)
 FROM organizations_ext_organization o
 JOIN organizations_ext_organizationsocialapp l ON l.organization_id=o.id
 JOIN socialaccount_socialapp a ON a.id=l.social_app_id
 WHERE o.slug=$1 AND NOT o.is_deleted AND a.provider='openid_connect'
 ORDER BY a.name,a.id`
	rows, err := p.db.Query(ctx, query, slug)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (loginOption, error) {
		option := loginOption{Scopes: []string{"openid", "profile", "email"}}
		err := row.Scan(&option.Name, &option.ClientID, &option.Provider, &option.Brand)
		return option, err
	})
}

func (p *portal) organizationLoginSettings(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	options, err := p.organizationLoginOptions(r.Context(), r.PathValue("loginOrg"))
	if err != nil {
		readError(w, r, "read organization login options", err)
		return
	}
	if len(options) > 0 {
		p.issueProviderCSRF(w, r)
	}
	_ = json.NewEncoder(w).Encode(struct {
		SocialApps []loginOption `json:"socialApps"`
	}{options})
}
