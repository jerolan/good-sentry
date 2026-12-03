package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func statusPageCatalogSQL(reverse bool) string {
	order, seek := "DESC", "<"
	if reverse {
		order, seek = "ASC", ">"
	}
	return organizationScopedViewerSQL + fmt.Sprintf(`,
visible_pages AS NOT MATERIALIZED (
	SELECT s.*
	FROM organization_scope o
	JOIN uptime_statuspage s ON s.organization_id = o.id
	WHERE o.viewer_allowed
),
page AS (
	SELECT * FROM visible_pages
	WHERE ($11::timestamptz IS NULL AND ($7::timestamptz IS NULL OR created %[1]s $7))
		OR ($11 IS NOT NULL AND (created, id) %[1]s ($11, $12::bigint))
	ORDER BY created %[2]s, id %[2]s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT id FROM organization_scope WHERE viewer_allowed),
	(SELECT slug FROM organization_scope WHERE viewer_allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_pages LIMIT %[3]d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', s.id, 'position', s.created, 'document', jsonb_build_object(
				'name', s.name, 'slug', s.slug, 'isPublic', s.is_public,
				'monitors', COALESCE((
					SELECT jsonb_agg(jsonb_build_object(
						'id', m.id, 'endpointID', m.endpoint_id::text, 'document', `+monitorDocumentSQL+`
					) ORDER BY m.id)
					FROM (
						SELECT m.*, p.name AS project_name
						FROM uptime_statuspage_monitors link
						JOIN uptime_monitor m ON m.id = link.monitor_id AND m.organization_id = s.organization_id
						LEFT JOIN projects_project p ON p.id = m.project_id AND p.organization_id = m.organization_id
						WHERE link.statuspage_id = s.id
					) m
				), '[]'::jsonb)
			)
		) ORDER BY s.created %[2]s, s.id %[2]s)
		FROM page s
	), '[]'::jsonb)
`, seek, order, catalogMaxHits)
}

var monitorCatalogHistorySQL = fmt.Sprintf(`
SELECT requested.id, COALESCE(jsonb_agg(jsonb_build_object(
	'isUp', checks.is_up, 'reason', checks.reason, 'startCheck', %s
) ORDER BY checks.id DESC) FILTER (WHERE checks.id IS NOT NULL), '[]'::jsonb)
FROM unnest($2::bigint[]) AS requested(id)
LEFT JOIN LATERAL (
	SELECT id, is_up, reason
	FROM uptime_monitorcheck
	WHERE organization_id = $1 AND monitor_id = requested.id
	ORDER BY id DESC
	LIMIT $3
) checks ON true
GROUP BY requested.id
`, fmt.Sprintf(accountProfileDateSQL, "uuid_extract_timestamp(checks.id)"))

type statusPageCatalogDocument struct {
	Name     string           `json:"name"`
	Slug     string           `json:"slug"`
	IsPublic bool             `json:"isPublic"`
	Monitors []catalogMonitor `json:"monitors"`
}

type catalogMonitor struct {
	ID         int64                      `json:"id"`
	EndpointID *string                    `json:"endpointID"`
	Document   map[string]json.RawMessage `json:"document"`
}

func (p *portal) statusPageCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := catalogQuery(r.URL.Query())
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

	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped bool
	var organizationID *int
	var organizationSlug *string
	var hits int
	var items []datedCatalogItem
	err = tx.QueryRow(ctx, statusPageCatalogSQL(cursor.Reverse), session.accountID, session.passwordVersion[:], token,
		organizationDetailTokenReadScope, orgID, slug, cursor.Position, organizationDetailScopeByRole[:], offset, limit+1,
		cursor.Keyset.Position, cursor.Keyset.ID).
		Scan(&authenticated, &scoped, &organizationID, &organizationSlug, &hits, &items)
	switch {
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog query.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			monitorDetailReadScopeNames+"; your token grants none of them.")
		return
	}

	page, previous, next := catalogPage(items, limit, cursor)
	documents, err := p.statusCatalogDocuments(ctx, tx, page, organizationID, organizationSlug)
	if err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeMonitorDatabaseError(w, r, err)
		return
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}

func (p *portal) statusCatalogDocuments(ctx context.Context, tx pgx.Tx, page []datedCatalogItem,
	orgID *int, orgSlug *string,
) ([]map[string]any, error) {
	records := make([]statusPageCatalogDocument, len(page))
	ids := make(map[int64]bool)
	for i, item := range page {
		if err := json.Unmarshal(item.Document, &records[i]); err != nil {
			return nil, err
		}
		for _, monitor := range records[i].Monitors {
			ids[monitor.ID] = true
		}
	}
	monitorIDs := make([]int64, 0, len(ids))
	for id := range ids {
		monitorIDs = append(monitorIDs, id)
	}
	histories, err := readCatalogMonitorHistory(ctx, tx, orgID, monitorIDs)
	if err != nil {
		return nil, err
	}

	documents := make([]map[string]any, 0, len(page))
	for _, record := range records {
		monitors := make([]map[string]json.RawMessage, 0, len(record.Monitors))
		for _, monitor := range record.Monitors {
			p.completeMonitorDocument(monitor.Document, histories[monitor.ID], *orgSlug, monitor.EndpointID)
			monitors = append(monitors, monitor.Document)
		}
		documents = append(documents, map[string]any{
			"name": record.Name, "slug": record.Slug, "isPublic": record.IsPublic, "monitors": monitors,
		})
	}
	return documents, nil
}

// readCatalogMonitorHistory loads the bounded collection projection for the
// selected monitors with one organization key for partition pruning.
func readCatalogMonitorHistory(ctx context.Context, tx pgx.Tx, orgID *int, monitorIDs []int64) (map[int64]json.RawMessage, error) {
	histories := make(map[int64]json.RawMessage, len(monitorIDs))
	if len(monitorIDs) == 0 {
		return histories, nil
	}
	rows, err := tx.Query(ctx, monitorCatalogHistorySQL, pgx.QueryExecModeExec, *orgID, monitorIDs, monitorDetailReadLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var history json.RawMessage
		if err := rows.Scan(&id, &history); err != nil {
			return nil, err
		}
		histories[id] = history
	}
	return histories, rows.Err()
}
