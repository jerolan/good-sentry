package portal

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
)

const issueHashListPath = "/api/0/organizations/{organization}/issues/{issue}/hashes/{$}"
const issueHashReadScope = 1 << 7

const issueHashOrganizationScopeSQL = organizationAPICredentialSQL + `,
visible_organization AS NOT MATERIALIZED (
	SELECT organization.id
	FROM credential c
	JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
	JOIN organizations_ext_organization organization ON organization.id = member.organization_id
	WHERE c.allowed AND member.role IN (0, 1, 2, 3) AND NOT organization.is_deleted
		AND (($5::int <> 0 AND organization.id = $5)
			OR ($5 = 0 AND $6 <> '' AND organization.slug = $6))
)`

const issueHashListScopeSQL = issueHashOrganizationScopeSQL + `,
visible_hashes AS NOT MATERIALIZED (
	SELECT hash_record.value, hash_record.project_id, organization.id AS organization_id
	FROM visible_organization organization
	JOIN projects_project project ON project.organization_id = organization.id AND NOT project.is_deleted
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issuehash hash_record ON hash_record.issue_id = issue.id AND hash_record.project_id = project.id
	WHERE issue.id = $7
)
`

type issueHashDocument struct {
	ID          string `json:"id"`
	LatestEvent any    `json:"latestEvent"`
}

type issueHashRow struct {
	ID          string           `json:"id"`
	LatestEvent *projectEventRow `json:"latestEvent"`
}

func (p *portal) issueHashListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), parseUUIDCatalogPosition, parseUUIDCatalogPosition)
	cursor.Keyset = catalogKeyset[string]{}
	var position pgtype.UUID
	if cursor.Position != nil {
		_ = position.Scan(*cursor.Position)
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	query := issueHashListSQL(cursor.Reverse)

	var authenticated, scoped, visible bool
	var hits int
	var items []catalogItem[string]
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token,
		issueHashReadScope, orgID, orgSlug, positiveID(r.PathValue("issue")), position, cursor.Offset, limit+1,
	).Scan(&authenticated, &scoped, &visible, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read issue grouping hashes", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid issue hash cursor or limit.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden,
			"Permission denied. This endpoint requires one of ['event:read']; your token grants none of them.")
		return
	case !visible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		return
	}

	page, previous, next := uuidCatalogPage(items, limit, cursor)
	documents := make([]issueHashDocument, 0, len(page))
	for _, item := range page {
		var row issueHashRow
		if err := json.Unmarshal(item.Document, &row); err != nil {
			readError(w, r, "decode issue grouping hashes", err)
			return
		}
		document := issueHashDocument{ID: row.ID}
		if row.LatestEvent != nil {
			document.LatestEvent = row.LatestEvent.document()
		}
		documents = append(documents, document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(value string) string { return value })
	_ = json.NewEncoder(w).Encode(documents)
}

func issueHashListSQL(reverse bool) string {
	order, seek := "ASC", ">"
	if reverse {
		order, seek = "DESC", "<"
	}
	return issueHashListScopeSQL + fmt.Sprintf(`,
page AS (
	SELECT * FROM visible_hashes
	WHERE $8::uuid IS NULL OR value %s $8::uuid
	ORDER BY value %s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_organization),
	(SELECT count(*) FROM (SELECT value FROM visible_hashes LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'position', page.value::text,
			'document', jsonb_build_object(
				'id', replace(page.value::text, '-', ''),
				'latestEvent', (
					SELECT jsonb_build_object(`+projectEventDocumentFieldsSQL+`)
					FROM (
						SELECT occurrence.*, page.project_id
						FROM issue_events_issueevent occurrence
						JOIN issue_events_issue issue ON issue.id = occurrence.issue_id AND issue.project_id = page.project_id
						WHERE occurrence.organization_id = page.organization_id
							AND occurrence.hashes @> ARRAY[replace(page.value::text, '-', '')]::text[]
						ORDER BY occurrence.id DESC LIMIT 1
					) event
				)
			)
		) ORDER BY page.value %s)
		FROM page
	), '[]'::jsonb)
`, seek, order, catalogMaxHits, order)
}
