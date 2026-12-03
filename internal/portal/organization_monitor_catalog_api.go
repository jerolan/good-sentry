package portal

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func organizationMonitorCatalogSQL(ascending, reverse bool) string {
	order, seek, idOrder, idSeek := "DESC", "<", "ASC", ">"
	if ascending != reverse {
		order, seek = "ASC", ">"
	}
	if reverse {
		idOrder, idSeek = "DESC", "<"
	}
	return organizationScopedViewerSQL + fmt.Sprintf(`,
visible_monitors AS NOT MATERIALIZED (
	SELECT m.*, p.name AS project_name
	FROM organization_scope o
	JOIN uptime_monitor m ON m.organization_id = o.id
	LEFT JOIN projects_project p ON p.id = m.project_id AND p.organization_id = o.id
	WHERE o.viewer_allowed
),
page AS (
	SELECT * FROM visible_monitors
	WHERE ($11::timestamptz IS NULL AND ($7::timestamptz IS NULL OR created %[1]s $7))
		OR ($11 IS NOT NULL AND (created %[1]s $11 OR (created = $11 AND id %[4]s $12::bigint)))
	ORDER BY created %[2]s, id %[3]s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT id FROM organization_scope WHERE viewer_allowed),
	(SELECT slug FROM organization_scope WHERE viewer_allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_monitors LIMIT %[5]d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', m.id, 'position', m.created,
			'document', jsonb_build_object(
				'id', m.id, 'endpointID', m.endpoint_id::text, 'document', `+monitorDocumentSQL+`
			)
		) ORDER BY m.created %[2]s, m.id %[3]s)
		FROM page m
	), '[]'::jsonb)
`, seek, order, idOrder, idSeek, catalogMaxHits)
}

func (p *portal) organizationMonitorCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	query := r.URL.Query()
	sort := query.Get("sort")
	knownSort := sort == "created" || sort == "-created" || !query.Has("sort")
	limit, cursor, valid := catalogQuery(query)
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}

	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped bool
	var organizationID *int
	var organizationSlug *string
	var hits int
	var items []datedCatalogItem
	err = tx.QueryRow(ctx, organizationMonitorCatalogSQL(sort == "created", cursor.Reverse),
		session.accountID, session.passwordVersion[:], token, organizationDetailTokenReadScope,
		orgID, orgSlug, cursor.Position, organizationDetailScopeByRole[:], offset, limit+1,
		cursor.Keyset.Position, cursor.Keyset.ID).
		Scan(&authenticated, &scoped, &organizationID, &organizationSlug, &hits, &items)
	switch {
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid || !knownSort:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid monitor catalog query.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			monitorDetailReadScopeNames+"; your token grants none of them.")
		return
	}

	page, previous, next := catalogPage(items, limit, cursor)
	monitors := make([]catalogMonitor, len(page))
	ids := make([]int32, len(page))
	for i, item := range page {
		if err := json.Unmarshal(item.Document, &monitors[i]); err != nil {
			writeMonitorDatabaseError(w, r, err)
			return
		}
		ids[i] = monitors[i].ID
	}
	history, err := readCatalogMonitorHistory(ctx, tx, organizationID, ids)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}

	documents := make([]map[string]json.RawMessage, 0, len(monitors))
	for _, monitor := range monitors {
		p.completeMonitorDocument(monitor.Document, history[monitor.ID], *organizationSlug, monitor.EndpointID)
		documents = append(documents, monitor.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}
