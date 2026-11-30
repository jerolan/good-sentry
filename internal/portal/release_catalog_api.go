package portal

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const releaseCatalogMaxHits = 1000

type releaseCatalogItem struct {
	ID       int64
	Created  time.Time
	Document json.RawMessage
}

type releaseCatalogCursor struct {
	Position *time.Time
	Offset   int
	Reverse  bool
	Keyset   releaseCatalogKeyset
}

type releaseCatalogKeyset struct {
	Created *time.Time
	ID      int64
}

func (s *glitchTipV7Store) releaseCatalogAPI(w http.ResponseWriter, r *http.Request, publicURL url.URL) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	organization, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	project := r.PathValue("project")
	limit, cursor, valid := releaseCatalogQuery(r.URL.Query())
	if !valid || strings.ContainsAny(project, "/\x00") {
		organization, slug, project = 0, "", ""
	}
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Created != nil {
		offset = 0
	}
	statement := glitchTipAPICredential + ", visible_release AS NOT MATERIALIZED (" + glitchTipReleaseAPIReachable + ")," +
		fmt.Sprintf(`
	page AS (
		SELECT r.* FROM visible_release r
		WHERE ($9::timestamptz IS NULL AND ($6::timestamptz IS NULL OR r.created %s $6))
			OR ($9 IS NOT NULL AND (r.created, r.id) %s ($9, $10::bigint))
		ORDER BY r.created %s, r.id %s
		OFFSET $7 LIMIT $8
	)
	SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
		(SELECT count(*) FROM (SELECT 1 FROM visible_release LIMIT %d) AS counted),
		COALESCE((
			SELECT jsonb_agg(
				jsonb_build_object('id', r.id, 'created', r.created, 'document', `+glitchTipReleaseAPIJSON+`)
				ORDER BY r.created %s, r.id %s
			)
			FROM page r
			LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
		), '[]'::jsonb)`, seek, seek, order, order, releaseCatalogMaxHits, order, order)
	var authenticated, allowed bool
	var hits int
	var rows []releaseCatalogItem
	err := s.db.QueryRow(r.Context(), statement, token, glitchTipReleaseScope, organization, slug, project,
		cursor.Position, offset, limit+1, cursor.Keyset.Created, cursor.Keyset.ID).Scan(&authenticated, &allowed, &hits, &rows)
	if err != nil {
		slog.ErrorContext(r.Context(), "release catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
		return
	}

	page := rows[:min(len(rows), limit)]
	previous, next := releaseCatalogLinks(page, rows[len(page):], cursor)
	publicURL.Path, publicURL.RawPath, publicURL.RawQuery = r.URL.Path, r.URL.RawPath, r.URL.RawQuery
	w.Header().Set("Link", catalogLink(publicURL, "previous", previous)+", "+catalogLink(publicURL, "next", next))
	w.Header().Set("X-Max-Hits", strconv.Itoa(releaseCatalogMaxHits))
	w.Header().Set("X-Hits", strconv.Itoa(hits))
	if cursor.Reverse {
		slices.Reverse(page)
	}
	result := make([]json.RawMessage, 0, len(page))
	for _, release := range page {
		result = append(result, release.Document)
	}
	_ = json.NewEncoder(w).Encode(result)
}

func releaseCatalogQuery(query url.Values) (int, releaseCatalogCursor, bool) {
	limit := 50
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return limit, releaseCatalogCursor{}, false
		}
		if n != 0 {
			limit = max(0, min(n, 100))
		}
	}
	if !query.Has("cursor") {
		return limit, releaseCatalogCursor{}, true
	}
	decoded, err := base64.StdEncoding.DecodeString(query.Get("cursor"))
	if err != nil {
		return limit, releaseCatalogCursor{}, false
	}
	fields, err := url.ParseQuery(string(decoded))
	if err != nil {
		return limit, releaseCatalogCursor{}, false
	}
	var cursor releaseCatalogCursor
	if fields.Has("p") {
		value, _ := json.Marshal(fields.Get("p"))
		date, valid := parseReleaseAPIDate(value)
		if !valid {
			return limit, releaseCatalogCursor{}, false
		}
		cursor.Position = &date
	}
	if fields.Has("t") || fields.Has("i") {
		date, err := time.Parse(time.RFC3339Nano, fields.Get("t"))
		id, idErr := strconv.ParseInt(fields.Get("i"), 10, 64)
		if err != nil || idErr != nil || id <= 0 {
			return limit, releaseCatalogCursor{}, false
		}
		cursor.Keyset = releaseCatalogKeyset{Created: &date, ID: id}
	}
	if fields.Has("o") {
		offset, err := strconv.Atoi(fields.Get("o"))
		if err != nil {
			return limit, releaseCatalogCursor{}, false
		}
		cursor.Offset = max(0, min(offset, 100))
	}
	if fields.Has("r") {
		reverse, err := strconv.Atoi(fields.Get("r"))
		if err != nil {
			return limit, releaseCatalogCursor{}, false
		}
		cursor.Reverse = reverse != 0
	}
	return limit, cursor, true
}

func releaseCatalogLinks(page, remaining []releaseCatalogItem, current releaseCatalogCursor) (previous, next *releaseCatalogCursor) {
	var onward, back *releaseCatalogCursor
	if len(remaining) != 0 {
		onward = &releaseCatalogCursor{Reverse: current.Reverse}
		boundary := remaining[0].Created
		if len(page) == 0 {
			onward.Position = &boundary
		} else {
			last := page[len(page)-1]
			onward.Keyset = releaseCatalogKeyset{Created: &last.Created, ID: last.ID}
			// The reference reads the timestamp and offset and ignores the keyset.
			index := len(page) - 1
			for index >= 0 && page[index].Created.Equal(boundary) {
				index--
			}
			onward.Offset = len(page) - 1 - index
			if index >= 0 {
				onward.Position = &page[index].Created
			} else {
				onward.Position = current.Position
				onward.Offset += current.Offset
			}
		}
	}
	if current.Position != nil || current.Offset > 0 || current.Keyset.Created != nil {
		back = &releaseCatalogCursor{Reverse: !current.Reverse, Position: current.Position}
		if len(page) > 0 {
			first := page[0]
			back.Position = &first.Created
			back.Keyset = releaseCatalogKeyset{Created: &first.Created, ID: first.ID}
			if current.Offset > 0 {
				// Changing direction at a tied boundary starts just beyond the
				// displayed ties and skips the copies already on this page.
				index := 1
				for index < len(page) && page[index].Created.Equal(page[0].Created) {
					index++
				}
				back.Offset = index
				switch {
				case index < len(page):
					back.Position = &page[index].Created
				case len(remaining) > 0:
					back.Position = &remaining[0].Created
				default:
					back.Position = nil
				}
			}
		}
	}
	if current.Reverse {
		return onward, back
	}
	return back, onward
}

func catalogLink(publicURL url.URL, relation string, cursor *releaseCatalogCursor) string {
	if cursor == nil {
		return fmt.Sprintf(`<%s>; rel="%s"; results="false"`, publicURL.String(), relation)
	}
	fields := url.Values{}
	if cursor.Position != nil {
		fields.Set("p", cursor.Position.UTC().Format(time.RFC3339Nano))
	}
	if cursor.Reverse {
		fields.Set("r", "1")
	}
	if cursor.Offset > 0 {
		fields.Set("o", strconv.Itoa(cursor.Offset))
	}
	if cursor.Keyset.Created != nil {
		fields.Set("t", cursor.Keyset.Created.UTC().Format(time.RFC3339Nano))
		fields.Set("i", strconv.FormatInt(cursor.Keyset.ID, 10))
	}
	value := base64.StdEncoding.EncodeToString([]byte(fields.Encode()))
	query := publicURL.Query()
	query.Set("cursor", value)
	publicURL.RawQuery = query.Encode()
	return fmt.Sprintf(`<%s>; rel="%s"; results="true"; cursor="%s"`, publicURL.String(), relation, value)
}
