package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const releaseArtifactRows = apiCredentialSQL + `,
	artifacts AS NOT MATERIALIZED (
		SELECT b.id, b.created, b.file_id
		FROM sourcecode_debugsymbolbundle b
		JOIN (` + releaseAPIReachable + ` AND r.version = $6) release
			ON release.id = b.release_id AND release.organization_id = b.organization_id
		WHERE ($12::bigint IS NULL OR b.id = $12)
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
var releaseArtifactRowsReverse = strings.NewReplacer(" < ", " > ", " DESC", " ASC").Replace(releaseArtifactRows)

func (s *postgresStore) releaseArtifactCatalogAPI(w http.ResponseWriter, r *http.Request, publicURL url.URL) {
	setAPIHeaders(w)
	token := requestAPIToken(r)
	if token == "" {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	project, version := r.PathValue("project"), r.PathValue("version")
	var artifactID *int64
	missingProject := false
	params := r.URL.Query()
	if rawID := r.PathValue("artifact"); rawID != "" {
		id, err := strconv.ParseInt(rawID, 10, 64)
		if project == "" {
			project = params.Get("project_slug")
			missingProject = !params.Has("project_slug")
		}
		if err != nil || id <= 0 || project == "" {
			id = 0
		}
		artifactID = &id
		params = nil
	}
	limit, cursor, valid := catalogQuery(params)
	if !valid || strings.ContainsAny(project, "/\x00") || strings.ContainsRune(version, '/') || !validReleaseMetadata(version) {
		orgID, slug, project, version = 0, "", "", ""
	}
	statement := releaseArtifactRows
	if cursor.Reverse {
		statement = releaseArtifactRowsReverse
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}

	var authenticated, allowed bool
	var hits int
	var rows []datedCatalogItem
	err := s.db.QueryRow(r.Context(), statement, token, releaseScope, orgID, slug, project, version,
		cursor.Position, cursor.Keyset.Position, cursor.Keyset.ID, offset, limit+1, artifactID,
	).Scan(&authenticated, &allowed, &hits, &rows)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "release artifact catalog database read failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of ['project:releases']; your token grants none of them.")
	case missingProject:
		writeAPIError(w, http.StatusUnprocessableEntity, "Specify project_slug.")
	case artifactID != nil:
		if len(rows) == 0 {
			writeAPIError(w, http.StatusNotFound, "File not found.")
			return
		}
		_ = json.NewEncoder(w).Encode(rows[0].Document)
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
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

// Remove only the association. Files and blobs may be shared by other releases.
const removeReleaseArtifact = releaseAPIVisible + `, removed AS (
	DELETE FROM sourcecode_debugsymbolbundle bundle USING visible_release release
	WHERE bundle.id = $7 AND bundle.release_id = release.id
		AND bundle.organization_id = release.organization_id
	RETURNING bundle.id
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM removed)`

func (s *postgresStore) removeReleaseArtifactAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	token := requestAPIToken(r)
	if token == "" {
		writeAPIError(w, http.StatusForbidden, "Permission denied.")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	project, version := r.PathValue("project"), r.PathValue("version")
	id, err := strconv.ParseInt(r.PathValue("artifact"), 10, 64)
	if err != nil || id <= 0 || strings.ContainsAny(project, "/\x00") || strings.ContainsRune(version, '/') || !validReleaseMetadata(version) {
		writeAPIError(w, http.StatusNotFound, "File not found.")
		return
	}
	var authenticated, allowed, removed bool
	err = s.db.QueryRow(r.Context(), removeReleaseArtifact, token, releaseScope, orgID, slug, project, version, id).Scan(&authenticated, &allowed, &removed)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "remove release file association", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of ['project:releases']; your token grants none of them.")
	case !removed:
		writeAPIError(w, http.StatusNotFound, "File not found.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
