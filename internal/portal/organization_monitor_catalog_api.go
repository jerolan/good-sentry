package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type monitorCatalogSort struct {
	positionSQL  string
	positionType string
	ascending    bool
}

func parseMonitorCatalogSort(raw string) (monitorCatalogSort, bool) {
	field, descending := strings.CutPrefix(raw, "-")
	order := monitorCatalogSort{positionSQL: "m.created", positionType: "timestamptz", ascending: !descending}
	if field == "created" {
		return order, true
	}

	var label string
	switch field {
	case "name":
		label = "m.name"
	case "project":
		label = "COALESCE(p.name, '')"
	case "status":
		label = "CASE WHEN m.cached_is_up = false THEN '0' WHEN m.cached_is_up = true THEN '2' ELSE '1' END"
	default:
		return order, false
	}
	return monitorCatalogSort{
		// Text cursors include the stable ID suffix consumed by the pinned API.
		positionSQL:  label + " || '|' || lpad(m.id::text, 19, '0')",
		positionType: "text",
		ascending:    !descending,
	}, true
}

type monitorCatalogRequest[T catalogValue] struct {
	sort   monitorCatalogSort
	limit  int
	cursor catalogCursor[T]
	valid  bool
	format func(T) string
}

func organizationMonitorCatalogSQL(sort monitorCatalogSort, reverse bool) string {
	order, seek, idOrder, idSeek := "DESC", "<", "ASC", ">"
	if sort.ascending != reverse {
		order, seek = "ASC", ">"
	}
	if reverse {
		idOrder, idSeek = "DESC", "<"
	}
	return organizationScopedViewerSQL + fmt.Sprintf(`,
visible_monitors AS NOT MATERIALIZED (
	SELECT m.*, p.name AS project_name, %[6]s AS sort_position
	FROM organization_scope o
	JOIN uptime_monitor m ON m.organization_id = o.id
	LEFT JOIN projects_project p ON p.id = m.project_id AND p.organization_id = o.id
	WHERE o.viewer_allowed
),
page AS (
	SELECT * FROM visible_monitors
	WHERE ($11::%[7]s IS NULL AND ($7::%[7]s IS NULL OR sort_position %[1]s $7))
		OR ($11 IS NOT NULL AND (sort_position %[1]s $11 OR (sort_position = $11 AND id %[4]s $12::bigint)))
	ORDER BY sort_position %[2]s, id %[3]s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT id FROM organization_scope WHERE viewer_allowed),
	(SELECT slug FROM organization_scope WHERE viewer_allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_monitors LIMIT %[5]d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', m.id, 'position', m.sort_position,
			'document', jsonb_build_object(
				'id', m.id, 'endpointID', m.endpoint_id::text, 'document', `+monitorDocumentSQL+`
			)
		) ORDER BY m.sort_position %[2]s, m.id %[3]s)
		FROM page m
	), '[]'::jsonb)
`, seek, order, idOrder, idSeek, catalogMaxHits, sort.positionSQL, sort.positionType)
}

func (p *portal) organizationMonitorCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	query := r.URL.Query()
	sortValue := query.Get("sort")
	if !query.Has("sort") {
		sortValue = "-created"
	}
	sort, knownSort := parseMonitorCatalogSort(sortValue)
	if sort.positionType == "text" {
		limit, cursor, valid := readCatalogQuery(query, catalogText, catalogText)
		serveMonitorCatalog(p, w, r, session, token, monitorCatalogRequest[string]{
			sort: sort, limit: limit, cursor: cursor, valid: valid && knownSort, format: func(text string) string { return text },
		})
		return
	}
	limit, cursor, valid := catalogQuery(query)
	serveMonitorCatalog(p, w, r, session, token, monitorCatalogRequest[time.Time]{
		sort: sort, limit: limit, cursor: cursor, valid: valid && knownSort, format: formatCatalogTime,
	})
}

func serveMonitorCatalog[T catalogValue](p *portal, w http.ResponseWriter, r *http.Request,
	session browserSession, token string, requested monitorCatalogRequest[T],
) {
	cursor := requested.cursor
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
	var items []catalogItem[T]
	err = tx.QueryRow(ctx, organizationMonitorCatalogSQL(requested.sort, cursor.Reverse),
		session.accountID, session.passwordVersion[:], token, organizationDetailTokenReadScope,
		orgID, orgSlug, cursor.Position, organizationDetailScopeByRole[:], offset, requested.limit+1,
		cursor.Keyset.Position, cursor.Keyset.ID).
		Scan(&authenticated, &scoped, &organizationID, &organizationSlug, &hits, &items)
	switch {
	case err != nil:
		writeMonitorDatabaseError(w, r, err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !requested.valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid monitor catalog query.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			monitorDetailReadScopeNames+"; your token grants none of them.")
		return
	}

	page, previous, next := catalogPage(items, requested.limit, cursor)
	monitors := make([]catalogMonitor, len(page))
	ids := make([]int64, len(page))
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
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, requested.format)
	_ = json.NewEncoder(w).Encode(documents)
}
