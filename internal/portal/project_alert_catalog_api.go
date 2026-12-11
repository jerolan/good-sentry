package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

const projectAlertCatalogPath = "/api/0/projects/{organization}/{project}/alerts/{$}"

const projectAlertRuleFieldsSQL = `'id', a.id, 'name', a.name, 'timespanMinutes', a.timespan_minutes,
	'quantity', a.quantity, 'uptime', a.uptime, 'environments', a.environments`

const projectAlertRecipientFieldsSQL = `'id', recipient.id, 'recipientType', recipient.recipient_type,
	'url', recipient.url, 'config', recipient.config, 'tagsToAdd', recipient.tags_to_add`

func (p *portal) projectAlertCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	limit, cursor, valid := catalogQuery(r.URL.Query())
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := projectEventAccessSQL + fmt.Sprintf(`,
visible_rules AS NOT MATERIALIZED (
	SELECT a.*
	FROM alerts_projectalert a JOIN visible_project p ON p.id = a.project_id
),
page AS (
	SELECT a.* FROM visible_rules a
	WHERE ($11::timestamptz IS NULL AND ($8::timestamptz IS NULL OR a.created %s $8))
		OR ($11 IS NOT NULL AND (a.created, a.id) %s ($11, $12::bigint))
	ORDER BY a.created %s, a.id %s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_rules LIMIT %d) counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', a.id, 'position', a.created, 'document', jsonb_build_object(
				`+projectAlertRuleFieldsSQL+`,
				'alertRecipients', COALESCE((
					SELECT jsonb_agg(jsonb_build_object(
						`+projectAlertRecipientFieldsSQL+`
					) ORDER BY recipient.id)
					FROM alerts_alertrecipient recipient WHERE recipient.alert_id = a.id
				), '[]'::jsonb)
			)
		) ORDER BY a.created %s, a.id %s)
		FROM page a
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)
	var authenticated, scoped bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token,
		glitchTipProjectReadScopes, orgID, orgSlug, projectSlug, cursor.Position, offset, limit+1,
		cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "project alert catalog database read failed")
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
	page, previous, next := datedCatalogPage(items, limit, cursor)
	result := make([]json.RawMessage, 0, len(page))
	for _, row := range page {
		result = append(result, row.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(result)
}
