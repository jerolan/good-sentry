package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
)

const glitchTipOrganizationReadScopes = 7 << 10

const organizationAPICredentialSQL = sharedAccountSessionSQL + `,
api_token AS (
	SELECT t.user_id, t.scopes, (t.scopes & $4::bigint) <> 0 AS allowed
	FROM api_tokens_apitoken t JOIN users_user u ON u.id = t.user_id
	WHERE t.token = $3 AND u.is_active
),
credential AS (
	SELECT user_id, scopes, allowed FROM api_token
	UNION ALL
	SELECT id, $4::bigint, true FROM current_account WHERE NOT EXISTS (SELECT 1 FROM api_token)
)`

const organizationCatalogAccessSQL = organizationAPICredentialSQL + `,
visible_organizations AS NOT MATERIALIZED (
	SELECT o.*
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE c.allowed AND NOT o.is_deleted
)
`

const organizationCatalogDocumentSQL = `jsonb_build_object(` + glitchTipOrganizationFieldsSQL + `,
	'dateCreated', to_char(o.created AT TIME ZONE 'UTC',
		CASE WHEN o.created = date_trunc('second', o.created)
			THEN 'YYYY-MM-DD"T"HH24:MI:SS"Z"'
			ELSE 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'
		END)
)`

func (p *portal) organizationCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	requested := r.URL.Query()
	limit, cursor, valid := readCatalogQuery(requested, catalogText, catalogText)
	if requested.Has("owner") {
		_, ownerValid := parseGlitchTipBoolean(requested.Get("owner"))
		valid = valid && ownerValid
	}

	order, seek := "ASC", ">"
	if cursor.Reverse {
		order, seek = "DESC", "<"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := organizationCatalogAccessSQL + fmt.Sprintf(`,
page AS (
	SELECT o.* FROM visible_organizations o
	WHERE ($8::text IS NULL AND ($5::text IS NULL OR o.name %s $5))
		OR ($8 IS NOT NULL AND (o.name, o.id) %s ($8, $9::bigint))
	ORDER BY o.name %s, o.id %s
	OFFSET $6 LIMIT $7
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_organizations LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', o.id, 'position', o.name, 'document', `+organizationCatalogDocumentSQL+`
		) ORDER BY o.name %s, o.id %s)
		FROM page o
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token,
		glitchTipOrganizationReadScopes, cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID).
		Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "organization catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog query.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied")
		return
	}

	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(name string) string { return name })
	_ = json.NewEncoder(w).Encode(documents)
}
