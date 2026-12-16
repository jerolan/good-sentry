package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Only managers and owners can inspect organization-managed sign-in providers.
// Never fetch a client's secret, key, or unfiltered settings.
const organizationProviderDocumentSQL = `jsonb_build_object(
   'id', a.id, 'name', a.name, 'clientID', a.client_id,
   'provider', a.provider, 'providerID', a.provider_id,
   'brand', COALESCE(NULLIF(a.settings->>'brand',''), a.provider),
   'serverUrl', a.settings->>'server_url',
   'loginUrl', $7::text || '/login/' || o.slug,
   'callbackUrl', CASE WHEN a.provider = 'openid_connect'
    THEN $7::text || '/accounts/oidc/' || a.provider_id || '/login/callback/'
    WHEN a.provider IN ('digitalocean','gitea','github','gitlab','google','microsoft','nextcloud','okta')
    THEN $7::text || '/accounts/' || a.provider || '/login/callback/' END
  )`

const organizationProvidersSQL = organizationScopedViewerSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
 COALESCE((SELECT viewer_role FROM organization_scope), -1),
 EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
 COALESCE((
  SELECT jsonb_agg(` + organizationProviderDocumentSQL + ` ORDER BY a.name, a.id)
  FROM organization_scope o
  JOIN organizations_ext_organizationsocialapp link ON link.organization_id = o.id
  JOIN socialaccount_socialapp a ON a.id = link.social_app_id
  WHERE o.viewer_allowed
 ), '[]'::jsonb)`

func (p *portal) organizationProviders(ctx context.Context, session browserSession, token string, id int, slug string) (scopedOrganizationResult, error) {
	var result scopedOrganizationResult
	err := p.db.QueryRow(ctx, organizationProvidersSQL, session.accountID, session.passwordVersion[:], token,
		organizationReadScopes, id, slug, strings.TrimRight(p.publicURL.String(), "/"),
		[]int64{0, 0, organizationReadScopes, organizationReadScopes}).Scan(
		&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.document)
	return result, err
}

func (p *portal) organizationProvidersAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	id, slug := parseOrganizationSelector(r.PathValue("organization"))
	result, err := p.organizationProviders(r.Context(), session, token, id, slug)
	switch {
	case err != nil:
		readError(w, r, "read organization sign-in providers", err)
	case !result.authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !result.scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+organizationDetailReadScopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeAPIError(w, http.StatusForbidden, "forbidden")
	default:
		_ = json.NewEncoder(w).Encode(result.document)
	}
}
