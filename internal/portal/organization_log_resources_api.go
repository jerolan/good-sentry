package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
)

const organizationLogResourcesPath = "/api/0/organizations/{organization}/logs/resources/{$}"

var organizationLogResourcesSQL = organizationLogScopeSQL + `,
resources AS (
	SELECT item.name, item.type, item.last_seen
	FROM logs_logresource item
	JOIN scope ON scope.id = item.organization_id
	WHERE $7::text = '' OR item.type = $7
	ORDER BY item.last_seen DESC
	LIMIT 100
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM scope),
	COALESCE(jsonb_agg(jsonb_build_object('name', resource.name, 'type', resource.type,
		'lastSeen', ` + fmt.Sprintf(accountProfileDateSQL, "resource.last_seen") + `)
		ORDER BY resource.last_seen DESC), '[]'::jsonb)
FROM resources resource
`

func (p *portal) organizationLogResourcesAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, allowed, organizationVisible bool
	var resources json.RawMessage
	err := p.db.QueryRow(r.Context(), organizationLogResourcesSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipEventScopes, orgID, orgSlug, r.URL.Query().Get("resource_type")).Scan(
		&authenticated, &allowed, &organizationVisible, &resources,
	)
	switch {
	case err != nil:
		readError(w, r, "read organization log resources", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Forbidden")
	case !organizationVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_ = json.NewEncoder(w).Encode(resources)
	}
}
