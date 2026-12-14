package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const transactionGroupsPath = "/api/0/organizations/{organization}/transaction-groups/"

var transactionScopeSQL = organizationCatalogAccessSQL + `,
matched AS NOT MATERIALIZED (
 SELECT g.*
 FROM visible_organizations o
 JOIN performance_transactiongroup g ON g.organization_id = o.id
 JOIN projects_project p ON p.id = g.project_id AND p.organization_id = o.id AND NOT p.is_deleted
 WHERE (($5::int <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
   AND ($7::bigint IS NULL OR g.id = $7)
   AND ($8::bigint[] IS NULL OR g.project_id = ANY($8::bigint[]))
   AND ($9::timestamptz IS NULL OR g.last_seen >= $9)
   AND ($10::timestamptz IS NULL OR g.last_seen <= $10)
   AND ($11::text = '' OR strpos(lower(g.transaction), lower($11)) > 0)
)`

var transactionDocumentSQL = `jsonb_build_object(
 'id', id, 'project', project_id, 'transaction', transaction, 'op', op, 'method', method,
 'count', count, 'avgDuration', avg_duration, 'p50', p50, 'p95', p95, 'errorCount', error_count,
 'firstSeen', ` + fmt.Sprintf(accountProfileDateSQL, "first_seen") + `,
 'lastSeen', ` + fmt.Sprintf(accountProfileDateSQL, "last_seen") + `,
 'errorRate', COALESCE(round(error_count * 100.0 / NULLIF(count, 0), 2), 0),
 'throughput', CASE WHEN last_seen > first_seen THEN round(count * 60.0 / extract(epoch FROM last_seen - first_seen), 2) END
)`

type transactionQuery struct {
	args   []any
	detail bool
	valid  bool
}

func (p *portal) transactionGroupAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	parameters, err := url.ParseQuery(r.URL.RawQuery)
	var id *int64
	if raw := r.PathValue("group"); raw != "" {
		group := positiveID(raw)
		id = &group
		parameters = url.Values{}
	}
	now := time.Now()
	projects, okProjects := parseProjectIssueIDs(parameters["project"])
	start, okStart := parseIssueDateBound(parameters, "start", now)
	end, okEnd := parseIssueDateBound(parameters, "end", now)
	search, okSearch := catalogText(parameters.Get("query"))
	if !okSearch {
		search = ""
	}
	input := transactionQuery{
		args:   []any{session.accountID, session.passwordVersion[:], token, eventScopes, orgID, slug, id, projects, start, end, search},
		detail: id != nil,
		valid:  err == nil && okProjects && okStart && okEnd && okSearch,
	}
	order := "-avg_duration"
	if parameters.Has("sort") {
		order = parameters.Get("sort")
	}
	descending := strings.HasPrefix(order, "-")
	switch strings.TrimPrefix(order, "-") {
	case "created":
		limit, cursor, ok := catalogQuery(parameters)
		serveTransactionPage(p, w, r, input, "created", "timestamptz", descending, limit, cursor, ok, formatCatalogTime)
	case "count":
		limit, cursor, ok := readCatalogQuery(parameters, parseProjectIssueCount, parseProjectIssueCount)
		serveTransactionPage(p, w, r, input, "count", "bigint", descending, limit, cursor, ok, formatProjectIssueCount)
	default:
		limit, cursor, ok := readCatalogQuery(parameters, parseProjectIssuePriority, parseProjectIssuePriority)
		input.valid = input.valid && (order == "avg_duration" || order == "-avg_duration")
		serveTransactionPage(p, w, r, input, "avg_duration", "double precision", descending, limit, cursor, ok, formatProjectIssuePriority)
	}
}

func serveTransactionPage[T catalogValue](p *portal, w http.ResponseWriter, r *http.Request, input transactionQuery, column, cast string, descending bool, limit int, cursor catalogCursor[T], validCursor bool, format func(T) string) {
	order, seek := "ASC", ">"
	if descending != cursor.Reverse {
		order, seek = "DESC", "<"
	}
	position, offset := cursor.Position, cursor.Offset
	if cursor.Keyset.Position != nil {
		position, offset = cursor.Keyset.Position, 0
	}
	// One ingest batch can create several groups at the exact same instant.
	// Preserve insertion order within that timestamp when applying an offset
	// issued for the first batch, even for newest-first queries.
	idOrder, idSeek := order, seek
	if column == "created" {
		idOrder, idSeek = "ASC", ">"
		if cursor.Reverse {
			idOrder, idSeek = "DESC", "<"
		}
	}
	// The only interpolated identifiers are the fixed sort choices above.
	statement := transactionScopeSQL + fmt.Sprintf(`,
 page AS (
  SELECT id, %[1]s AS position, `+transactionDocumentSQL+` AS document
  FROM matched
  WHERE $12::%[2]s IS NULL OR %[1]s %[3]s $12
    OR ($13::bigint > 0 AND %[1]s = $12 AND id %[6]s $13)
  ORDER BY position %[4]s, id %[7]s OFFSET $14 LIMIT $15
 )
 SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
   (SELECT count(*) FROM (SELECT id FROM matched LIMIT %[5]d) counted),
   COALESCE((SELECT jsonb_agg(page ORDER BY position %[4]s, id %[7]s) FROM page), '[]'::jsonb)
 `, column, cast, seek, order, catalogMaxHits, idSeek, idOrder)
	var authenticated, allowed bool
	var hits int
	var items []catalogItem[T]
	err := p.db.QueryRow(r.Context(), statement, append(input.args, position, cursor.Keyset.ID, offset, limit+1)...).Scan(&authenticated, &allowed, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read transaction groups", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !input.valid || !validCursor:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid transaction filters, sort or pagination.")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, projectEventScopeError)
	case input.detail && len(items) == 0:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	case input.detail:
		_ = json.NewEncoder(w).Encode(items[0].Document)
	default:
		page, previous, next := catalogPage(items, limit, cursor)
		documents := make([]json.RawMessage, len(page))
		for i, item := range page {
			documents[i] = item.Document
		}
		writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, format)
		_ = json.NewEncoder(w).Encode(documents)
	}
}
