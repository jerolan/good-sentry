package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

const glitchTipReleaseArtifactRows = glitchTipAPICredential + `,
	artifacts AS NOT MATERIALIZED (
		SELECT b.id, b.created, b.file_id
		FROM sourcecode_debugsymbolbundle b
		JOIN (` + glitchTipReleaseAPIReachable + ` AND r.version = $6) release
			ON release.id = b.release_id AND release.organization_id = b.organization_id
	), page AS (
		SELECT b.* FROM artifacts b
		WHERE ($8::timestamptz IS NULL AND ($7::timestamptz IS NULL OR b.created < $7))
			OR ($8 IS NOT NULL AND (b.created, b.id) < ($8, $9::bigint))
		ORDER BY b.created DESC, b.id DESC
		OFFSET $10 LIMIT $11
	)
	SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
		(SELECT count(*) FROM (SELECT 1 FROM artifacts LIMIT 1000) counted),
		COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'id', b.id, 'position', b.created, 'document', jsonb_build_object(
					'id', b.id::text, 'dateCreated', to_char(b.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
					'sha1', f.checksum, 'headers', f.headers, 'name', f.name, 'size', f.size
				)
			) ORDER BY b.created DESC, b.id DESC)
			FROM page b JOIN files_file f ON f.id = b.file_id
		), '[]'::jsonb)
`

// Only the comparison and ordering of fixed SQL expressions change when going backward.
var glitchTipReleaseArtifactRowsReverse = strings.NewReplacer(" < ", " > ", " DESC", " ASC").Replace(glitchTipReleaseArtifactRows)

func (s *glitchTipV7Store) releaseArtifactCatalogAPI(w http.ResponseWriter, r *http.Request, publicURL url.URL) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	project, version := r.PathValue("project"), r.PathValue("version")
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid || strings.ContainsAny(project, "/\x00") || strings.ContainsRune(version, '/') || !validReleaseMetadata(version) {
		orgID, slug, project, version = 0, "", "", ""
	}
	statement := glitchTipReleaseArtifactRows
	if cursor.Reverse {
		statement = glitchTipReleaseArtifactRowsReverse
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}

	var authenticated, allowed bool
	var hits int
	var rows []datedCatalogItem
	err := s.db.QueryRow(r.Context(), statement, token, glitchTipReleaseScope, orgID, slug, project, version,
		cursor.Position, cursor.Keyset.Position, cursor.Keyset.ID, offset, limit+1,
	).Scan(&authenticated, &allowed, &hits, &rows)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "release artifact catalog database read failed", "error", err)
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of ['project:releases']; your token grants none of them.")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
	default:
		page, previous, next := datedCatalogPage(rows, limit, cursor)
		writeCatalogHeaders(w, r, publicURL, hits, previous, next, formatCatalogTime)
		documents := make([]json.RawMessage, 0, len(page))
		for _, artifact := range page {
			documents = append(documents, artifact.Document)
		}
		_ = json.NewEncoder(w).Encode(documents)
	}
}
