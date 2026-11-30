package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

var glitchTipAccountTokenScopes = []string{
	"project:read", "project:write", "project:admin", "project:releases",
	"team:read", "team:write", "team:admin",
	"event:read", "event:write", "event:admin",
	"org:read", "org:write", "org:admin",
	"member:read", "member:write", "member:admin",
}

const glitchTipAccountTokenDateSQL = `to_char(t.created AT TIME ZONE 'UTC',
	CASE WHEN t.created = date_trunc('second', t.created)
		THEN 'YYYY-MM-DD"T"HH24:MI:SS"Z"'
		ELSE 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'
	END)`

func (p *portal) accountTokenCatalog(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	accountID := currentAccountID(r.Context())
	if accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	}
	page, previous, next, hits, err := p.readAccountTokenPage(r.Context(), accountID, limit, cursor, true)
	if err != nil {
		slog.ErrorContext(r.Context(), "account token catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}

func (p *portal) readAccountTokenPage(ctx context.Context, accountID int64, limit int,
	cursor catalogCursor[time.Time], includeTokenValues bool,
) ([]datedCatalogItem, *catalogCursor[time.Time], *catalogCursor[time.Time], int, error) {
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}

	query := fmt.Sprintf(`
WITH owned_tokens AS NOT MATERIALIZED (
	SELECT id, created, label, scopes, token FROM api_tokens_apitoken WHERE user_id = $1
),
page AS (
	SELECT * FROM owned_tokens
	WHERE ($5::timestamptz IS NULL AND ($2::timestamptz IS NULL OR created %s $2))
		OR ($5 IS NOT NULL AND (created, id) %s ($5, $6::bigint))
	ORDER BY created %s, id %s
	OFFSET $3 LIMIT $4
)
SELECT (SELECT count(*) FROM (SELECT 1 FROM owned_tokens LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', t.id, 'position', t.created, 'document', jsonb_build_object(
				'id', t.id,
				'created', `+glitchTipAccountTokenDateSQL+`,
				'label', t.label,
				'scopes', ARRAY(
					SELECT name FROM unnest($7::text[]) WITH ORDINALITY AS flags(name, bit)
					WHERE t.scopes & (1::bigint << (bit - 1)::integer) <> 0
					ORDER BY bit
				),
				'token', CASE WHEN $8::boolean THEN t.token END
			)
		) ORDER BY t.created %s, t.id %s)
		FROM page t
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(ctx, query, accountID, cursor.Position, offset, limit+1,
		cursor.Keyset.Position, cursor.Keyset.ID, glitchTipAccountTokenScopes, includeTokenValues).Scan(&hits, &items)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	return page, previous, next, hits, nil
}
